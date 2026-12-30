import AsyncStorage from "@react-native-async-storage/async-storage";
import { amapMarkerUrl, coordinateLines } from "@parkqr/geo";
import * as Location from "expo-location";
import type { components } from "@parkqr/api";
import { api, uploadParkingPhoto } from "./api";
import type { FeeSnapshot } from "./fees";

export type RemoteSession = components["schemas"]["ParkingSession"];

export type LocalPhoto = {
  id?: string;
  local_uri?: string;
  mime_type?: string;
  synced: boolean;
};

export type LocalSession = {
  id: string;
  vehicle_id: string;
  status: "active" | "ended";
  started_at: number;
  ended_at?: number;
  floor_note: string;
  latitude?: number;
  longitude?: number;
  accuracy?: number;
  /** Snapshot of the phone-side fee rule taken when parking started. */
  fee?: FeeSnapshot;
  photos: LocalPhoto[];
  synced: boolean;
};

export type PhotoView = {
  key: string;
  localUri?: string;
  remoteId?: string;
};

export type SessionView = {
  id: string;
  vehicle_id: string;
  plate: string;
  masked_plate: string;
  user_nickname: string;
  status: "active" | "ended";
  started_at: number;
  ended_at?: number;
  floor_note: string;
  latitude?: number;
  longitude?: number;
  accuracy?: number;
  fee?: FeeSnapshot;
  photos: PhotoView[];
};

const KEY = "parkqr.parking.sessions.v2";

export function newSessionId(): string {
  const rand = Math.random().toString(36).slice(2, 10);
  return `sess_${Date.now().toString(36)}_${rand}`;
}

export async function listLocalSessions(): Promise<LocalSession[]> {
  const raw = await AsyncStorage.getItem(KEY);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as LocalSession[];
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

async function writeAll(sessions: LocalSession[]): Promise<void> {
  await AsyncStorage.setItem(KEY, JSON.stringify(sessions));
}

export async function upsertLocalSession(session: LocalSession): Promise<LocalSession> {
  const all = await listLocalSessions();
  const index = all.findIndex((item) => item.id === session.id);
  if (index >= 0) {
    all[index] = session;
  } else {
    all.unshift(session);
  }
  await writeAll(all);
  return session;
}

export async function getLocalSession(id: string): Promise<LocalSession | null> {
  const all = await listLocalSessions();
  return all.find((item) => item.id === id) ?? null;
}

export async function getActiveLocal(vehicleId?: string): Promise<LocalSession | null> {
  const all = await listLocalSessions();
  return (
    all
      .filter((item) => item.status === "active" && (!vehicleId || item.vehicle_id === vehicleId))
      .sort((a, b) => b.started_at - a.started_at)[0] ?? null
  );
}

/** Merges server history with local-first records; local data wins on conflict. */
export function mergeSessions(local: LocalSession[], remote: RemoteSession[]): SessionView[] {
  const byId = new Map<string, SessionView>();
  for (const item of remote) {
    byId.set(item.id, {
      id: item.id,
      vehicle_id: item.vehicle_id,
      plate: item.plate,
      masked_plate: item.masked_plate,
      user_nickname: item.user_nickname,
      status: item.status,
      started_at: item.started_at,
      ended_at: item.ended_at,
      floor_note: item.floor_note,
      latitude: item.latitude,
      longitude: item.longitude,
      accuracy: item.accuracy,
      fee: item.fee,
      photos: item.photos.map((photo) => ({ key: photo.id, remoteId: photo.id })),
    });
  }

  for (const item of local) {
    const photos: PhotoView[] = item.photos.map((photo, index) => ({
      key: photo.id ?? `${item.id}-local-${index}`,
      localUri: photo.local_uri,
      remoteId: photo.id,
    }));
    const existing = byId.get(item.id);
    if (existing) {
      const ids = new Set(photos.map((photo) => photo.remoteId).filter(Boolean));
      for (const photo of existing.photos) {
        if (photo.remoteId && !ids.has(photo.remoteId)) photos.push(photo);
      }
    }
    byId.set(item.id, {
      id: item.id,
      vehicle_id: item.vehicle_id,
      plate: existing?.plate ?? "",
      masked_plate: existing?.masked_plate ?? "",
      user_nickname: existing?.user_nickname ?? "我",
      status: item.status,
      started_at: item.started_at,
      ended_at: item.ended_at,
      floor_note: item.floor_note,
      latitude: item.latitude,
      longitude: item.longitude,
      accuracy: item.accuracy,
      fee: item.fee ?? existing?.fee,
      photos,
    });
  }

  return Array.from(byId.values()).sort((a, b) => b.started_at - a.started_at);
}

/** Pushes one local session and its photos. Failures are safe to retry. */
export async function syncSession(session: LocalSession): Promise<LocalSession> {
  const body: components["schemas"]["CreateParkingSessionRequest"] = {
    id: session.id,
    vehicle_id: session.vehicle_id,
    started_at: session.started_at,
    floor_note: session.floor_note,
  };
  if (session.ended_at) body.ended_at = session.ended_at;
  if (session.latitude != null && session.longitude != null) {
    body.latitude = session.latitude;
    body.longitude = session.longitude;
    if (session.accuracy != null) body.accuracy = session.accuracy;
  }
  if (session.fee) body.fee = session.fee;

  const { data, error } = await api.POST("/api/v1/parking/sessions", { body });
  if (error || !data) {
    throw new Error(error && "message" in error ? String(error.message) : "停车记录同步失败");
  }

  const updated: LocalSession = { ...session, synced: true };
  // If another device ended this session, the server wins so the record does
  // not stay "active" on this phone forever.
  if (data.status === "ended" && session.status === "active") {
    updated.status = "ended";
    updated.ended_at = data.ended_at ?? session.ended_at;
  }
  for (let i = 0; i < updated.photos.length; i++) {
    const photo = updated.photos[i];
    if (photo.synced || !photo.local_uri) continue;
    try {
      const uploaded = await uploadParkingPhoto(session.id, photo.local_uri, photo.mime_type);
      updated.photos[i] = { ...photo, id: uploaded.id, synced: true };
    } catch {
      // Keep the local photo and retry on the next sync.
    }
  }
  return upsertLocalSession(updated);
}

/** Best-effort background sync for every pending local record. */
let syncing = false;

export async function syncPendingSessions(): Promise<void> {
  // Two screens may trigger this at the same time; one pass is enough.
  if (syncing) return;
  syncing = true;
  try {
    const all = await listLocalSessions();
    for (const session of all) {
      const needsSession = !session.synced;
      const needsPhoto = session.photos.some((photo) => !photo.synced && photo.local_uri);
      if (!needsSession && !needsPhoto) continue;
      try {
        await syncSession(session);
      } catch {
        // Offline or server temporarily unavailable; the next run retries.
      }
    }
  } finally {
    syncing = false;
  }
}

type Coordinates = { latitude: number; longitude: number; accuracy?: number };

/** A fix good enough to save without a strong accuracy warning. */
const GOOD_ACCURACY_M = 35;
/** Reject coarse network/approximate fixes (they can be hundreds of metres off). */
const ACCEPTABLE_ACCURACY_M = 120;

export { coordinateLines };

function fixAccuracy(fix: Coordinates | null): number {
  return fix?.accuracy ?? Number.POSITIVE_INFINITY;
}

function isAcceptableFix(fix: Coordinates | null): boolean {
  return fix != null && (fix.accuracy == null || fix.accuracy <= ACCEPTABLE_ACCURACY_M);
}

function toCoordinates(position: Location.LocationObject): Coordinates {
  return {
    latitude: position.coords.latitude,
    longitude: position.coords.longitude,
    accuracy: position.coords.accuracy ?? undefined,
  };
}

function withTimeout<T>(promise: Promise<T>, ms: number, message: string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(message)), ms);
    promise.then(
      (value) => {
        clearTimeout(timer);
        resolve(value);
      },
      (err) => {
        clearTimeout(timer);
        reject(err);
      },
    );
  });
}

/**
 * Android's single-fix request can wait forever when the fused provider has no
 * network fix (location master switch off, no Play services, indoors). A short
 * watch often still produces a position, so use it as a fallback instead of
 * leaving the UI stuck on "正在获取位置".
 */
function watchForFix(ms: number): Promise<Coordinates | null> {
  return new Promise((resolve) => {
    let best: Coordinates | null = null;
    let subscription: Location.LocationSubscription | null = null;
    let finished = false;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const finish = (value: Coordinates | null) => {
      if (finished) return;
      finished = true;
      if (timer) clearTimeout(timer);
      subscription?.remove();
      resolve(value);
    };

    timer = setTimeout(() => finish(best), ms);
    Location.watchPositionAsync(
      {
        accuracy: Location.Accuracy.High,
        mayShowUserSettingsDialog: false,
        timeInterval: 1000,
        distanceInterval: 0,
      },
      (position) => {
        const next = toCoordinates(position);
        if (!isAcceptableFix(next)) return;
        if (!best || fixAccuracy(next) < fixAccuracy(best)) best = next;
        if ((next.accuracy ?? 0) <= GOOD_ACCURACY_M) finish(next);
      },
      () => finish(best),
    )
      .then((sub) => {
        subscription = sub;
        if (finished) sub.remove();
      })
      .catch(() => finish(best));
  });
}

/**
 * GPS alone cannot answer a fix request indoors, which is the usual reason the
 * request just sits there. Returns "" when we cannot tell, so callers can keep
 * the generic guidance.
 */
async function providerHint(): Promise<string> {
  try {
    const status = await Location.getProviderStatusAsync();
    if (status.gpsAvailable && !status.networkAvailable) {
      return "现在只开启了 GPS 定位，室内可能一直等不到信号；可以在系统设置里打开 Wi‑Fi 扫描或网络定位。";
    }
  } catch {
    // Provider status is unavailable on some platforms.
  }
  return "";
}

export async function currentLocation(): Promise<Coordinates> {
  // App permission can be granted while the system-wide location switch is
  // off; Android then never answers the fix request.
  let servicesEnabled = true;
  try {
    servicesEnabled = await Location.hasServicesEnabledAsync();
  } catch {
    // Platform without the check (e.g. web); let the browser decide.
  }
  if (!servicesEnabled) {
    throw new Error(
      "手机的定位服务没有开启。请打开系统定位（下拉快捷开关或「设置 → 位置信息」）后再试",
    );
  }

  const permission = await Location.requestForegroundPermissionsAsync();
  if (permission.status !== "granted") {
    throw new Error(
      permission.canAskAgain === false
        ? "定位权限被关闭了，请到系统设置 → 应用 → ParkQR → 权限里允许定位"
        : "需要定位权限才能记录停车位置，请点击允许",
    );
  }

  try {
    const position = await withTimeout(
      Location.getCurrentPositionAsync({
        accuracy: Location.Accuracy.High,
        // Skipping the settings dialog is what keeps this from hanging: the
        // SDK's dialog path never settles when the network provider is off.
        mayShowUserSettingsDialog: false,
      }),
      12000,
      "定位超时",
    );
    const coords = toCoordinates(position);
    if (isAcceptableFix(coords)) return coords;
    console.warn("[location] single fix ignored (low accuracy)", coords.accuracy);
  } catch (err) {
    // Keep the native reason in the JS log; the UI gets friendly text.
    console.warn("[location] single fix failed", err);
  }

  const watched = await watchForFix(8000);
  if (watched) return watched;

  // A recent cached fix is better than nothing when the user just got out of
  // the car, but reject stale or coarse fixes that would point to a different
  // block. Underground garages often only have a network fix hundreds of
  // metres away, so it is better to ask the user to retry than to save it.
  try {
    const last = await Location.getLastKnownPositionAsync({
      maxAge: 60_000,
      requiredAccuracy: ACCEPTABLE_ACCURACY_M,
    });
    const coords = last ? toCoordinates(last) : null;
    if (coords && isAcceptableFix(coords)) return coords;
  } catch (err) {
    console.warn("[location] last known fix failed", err);
  }

  throw new Error(
    `暂时定位不到足够准确的位置。${await providerHint()}地下车库信号弱时可以先保存楼层备注和照片，回到地面后再点「更新位置」`,
  );
}

/** Opens the platform map at a WGS84 coordinate. */
export function mapUrl(latitude: number, longitude: number): string {
  const label = encodeURIComponent("ParkQR 停车位置");
  return `geo:${latitude},${longitude}?q=${latitude},${longitude}(${label})`;
}

export function amapUrl(latitude: number, longitude: number): string {
  return amapMarkerUrl(latitude, longitude, "ParkQR停车位置");
}
