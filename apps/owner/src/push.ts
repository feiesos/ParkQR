// Remote call notifications through Expo Push (expo-notifications).
//
// The owner app obtains an ExpoPushToken, registers it with the Go server and
// the server sends call alerts through Expo's push service. Delivery is handled
// by FCM (Android) / APNs (iOS), so alerts still arrive when the app is in the
// background or has been swiped away from recents.
import AsyncStorage from "@react-native-async-storage/async-storage";
import Constants from "expo-constants";
import * as Notifications from "expo-notifications";
import { Platform } from "react-native";
import { api, errorMessage } from "./api";
import {
  configureNotifications,
  ensureNotificationChannels,
  ensureNotificationPermission,
  getNotificationPermissionState,
} from "./notifications";

const TOKEN_KEY = "parkqr.push.token.v1";
const DISABLED_KEY = "parkqr.push.disabled.v1";
const SYNC_MIN_INTERVAL_MS = 10 * 60 * 1000;

export type PushPlatform = "android" | "ios";
export type PushPermission = "granted" | "denied" | "undetermined" | "unsupported";

export type PushStatus = {
  supported: boolean;
  permission: PushPermission;
  canAskAgain: boolean;
  disabled: boolean;
  registered: boolean;
  token: string | null;
  hasProjectId: boolean;
};

export type PushActionResult = {
  ok: boolean;
  message: string;
  status: PushStatus;
};

let lastSyncAt = 0;
let syncInFlight: Promise<PushStatus> | null = null;

function remotePushSupported(): boolean {
  return Platform.OS === "android" || Platform.OS === "ios";
}

function currentPlatform(): PushPlatform | null {
  if (Platform.OS === "android") return "android";
  if (Platform.OS === "ios") return "ios";
  return null;
}

/**
 * EAS project id is required by getExpoPushTokenAsync. It can come from
 * EXPO_PUBLIC_EAS_PROJECT_ID or app.json extra.eas.projectId; EAS builds inject
 * Constants.easConfig.projectId automatically.
 */
export function resolveExpoProjectId(): string | null {
  const env = process.env.EXPO_PUBLIC_EAS_PROJECT_ID?.trim();
  if (env) return env;
  const extra = Constants.expoConfig?.extra as
    | { eas?: { projectId?: string } }
    | undefined;
  const fromExtra = extra?.eas?.projectId?.trim();
  if (fromExtra) return fromExtra;
  const fromEas = Constants.easConfig?.projectId?.trim();
  return fromEas || null;
}

async function readDisabled(): Promise<boolean> {
  return (await AsyncStorage.getItem(DISABLED_KEY)) === "1";
}

async function readStoredToken(): Promise<string | null> {
  return AsyncStorage.getItem(TOKEN_KEY);
}

export async function getPushStatus(): Promise<PushStatus> {
  if (!remotePushSupported()) {
    return {
      supported: false,
      permission: "unsupported",
      canAskAgain: false,
      disabled: false,
      registered: false,
      token: null,
      hasProjectId: false,
    };
  }
  const permission = await getNotificationPermissionState();
  const [disabled, token] = await Promise.all([readDisabled(), readStoredToken()]);
  const projectId = resolveExpoProjectId();
  return {
    supported: true,
    permission: permission.status,
    canAskAgain: permission.canAskAgain,
    disabled,
    registered: !disabled && !!token && permission.granted,
    token,
    hasProjectId: !!projectId,
  };
}

async function uploadToken(token: string, platform: PushPlatform): Promise<void> {
  const { data, error } = await api.PUT("/api/v1/me/push-token", {
    body: { token, platform },
  });
  if (error || !data) throw new Error(errorMessage(error));
}

async function removeTokenFromServer(token: string): Promise<boolean> {
  try {
    const { error } = await api.DELETE("/api/v1/me/push-token", {
      body: { token },
    });
    return !error;
  } catch {
    return false;
  }
}

async function fetchExpoToken(): Promise<string> {
  const projectId = resolveExpoProjectId();
  if (!projectId) {
    throw new Error(
      "未配置 EAS Project ID。请在 apps/owner/app.json 的 extra.eas.projectId 填写，或设置 EXPO_PUBLIC_EAS_PROJECT_ID。",
    );
  }
  configureNotifications();
  await ensureNotificationChannels();
  const result = await Notifications.getExpoPushTokenAsync({ projectId });
  return result.data;
}

function tokenErrorMessage(err: unknown): string {
  const detail = err instanceof Error && err.message ? err.message : String(err);
  return `获取推送令牌失败：${detail}。Android 远程推送需要开发构建（Expo Go 不支持），并需在 EAS 配置 FCM V1 凭据。`;
}

/**
 * Explicitly enables remote call push notifications: asks for permission when
 * requestPermission is true, fetches the Expo token and registers it.
 */
export async function enablePushNotifications(
  options: { requestPermission?: boolean; forcePrompt?: boolean } = {},
): Promise<PushActionResult> {
  if (!remotePushSupported()) {
    return { ok: false, message: "当前平台不支持推送通知", status: await getPushStatus() };
  }
  configureNotifications();
  await ensureNotificationChannels();

  if (options.requestPermission) {
    const granted = await ensureNotificationPermission(!!options.forcePrompt);
    if (!granted) {
      const status = await getPushStatus();
      return {
        ok: false,
        message:
          status.canAskAgain === false
            ? "系统通知权限已关闭，请到系统设置中允许 ParkQR 发送通知。"
            : "没有获得通知权限，无法开启推送。",
        status,
      };
    }
  } else {
    const permission = await getNotificationPermissionState();
    if (!permission.granted) {
      return {
        ok: false,
        message: "尚未授予通知权限",
        status: await getPushStatus(),
      };
    }
  }

  const platform = currentPlatform();
  if (!platform) {
    return { ok: false, message: "当前平台不支持推送通知", status: await getPushStatus() };
  }

  let token: string;
  try {
    token = await fetchExpoToken();
  } catch (err) {
    return { ok: false, message: tokenErrorMessage(err), status: await getPushStatus() };
  }

  try {
    await uploadToken(token, platform);
  } catch (err) {
    return {
      ok: false,
      message: `注册推送令牌失败：${err instanceof Error ? err.message : "网络错误"}`,
      status: await getPushStatus(),
    };
  }

  await AsyncStorage.multiSet([
    [TOKEN_KEY, token],
    [DISABLED_KEY, "0"],
  ]);
  lastSyncAt = Date.now();
  return {
    ok: true,
    message: "已开启挪车推送，应用在后台或被划掉后也能收到",
    status: await getPushStatus(),
  };
}

/** Turns off remote call push and best-effort removes the token on the server. */
export async function disablePushNotifications(): Promise<PushActionResult> {
  if (!remotePushSupported()) {
    return { ok: false, message: "当前平台不支持推送通知", status: await getPushStatus() };
  }
  const token = await readStoredToken();
  let cleared = true;
  if (token) {
    cleared = await removeTokenFromServer(token);
    if (cleared) await AsyncStorage.removeItem(TOKEN_KEY);
  }
  await AsyncStorage.setItem(DISABLED_KEY, "1");
  lastSyncAt = Date.now();
  return {
    ok: true,
    message: cleared ? "已关闭推送通知" : "已在本机关闭推送，联网后会从服务端移除",
    status: await getPushStatus(),
  };
}

/**
 * Silent sync on launch / foreground / token refresh: registers only when the
 * user already granted permission and did not turn push off. Never prompts.
 * If push was disabled but a token is still stored locally, retries removing it
 * from the server.
 */
export async function syncPushRegistration(force = false): Promise<PushStatus> {
  if (!remotePushSupported()) return getPushStatus();
  if (syncInFlight) return syncInFlight;

  syncInFlight = (async () => {
    try {
      configureNotifications();
      if (await readDisabled()) {
        const token = await readStoredToken();
        if (token && (await removeTokenFromServer(token))) {
          await AsyncStorage.removeItem(TOKEN_KEY);
        }
        return getPushStatus();
      }

      if (!force && Date.now() - lastSyncAt < SYNC_MIN_INTERVAL_MS) {
        return getPushStatus();
      }

      const permission = await getNotificationPermissionState();
      if (!permission.granted) return getPushStatus();
      if (!resolveExpoProjectId()) return getPushStatus();
      const platform = currentPlatform();
      if (!platform) return getPushStatus();

      let token: string;
      try {
        token = await fetchExpoToken();
      } catch {
        return getPushStatus();
      }

      try {
        await uploadToken(token, platform);
        await AsyncStorage.setItem(TOKEN_KEY, token);
        lastSyncAt = Date.now();
      } catch {
        // Offline or server unavailable: retry on the next foreground.
      }
      return getPushStatus();
    } finally {
      syncInFlight = null;
    }
  })();
  return syncInFlight;
}

/** Called after signup: asks for permission once unless the user turned push off. */
export async function promptEnablePushIfNeeded(): Promise<PushActionResult | null> {
  if (!remotePushSupported()) return null;
  if (await readDisabled()) return null;
  return enablePushNotifications({ requestPermission: true });
}

const CONTACT_PUSH_KINDS = new Set(["initial", "retry", "nudge", "escalate"]);

export function isContactPushData(data: unknown): boolean {
  if (!data || typeof data !== "object") return false;
  const kind = (data as { kind?: unknown }).kind;
  return typeof kind === "string" && CONTACT_PUSH_KINDS.has(kind);
}

/**
 * FCM/APNs may roll the underlying device token while the app is running.
 * Re-fetch the Expo token and update the server when that happens.
 */
export function addNativePushTokenListener(onChange: () => void): { remove: () => void } {
  if (!remotePushSupported()) return { remove: () => undefined };
  const sub = Notifications.addPushTokenListener(() => onChange());
  return { remove: () => sub.remove() };
}

/**
 * Listens for notification taps, including the cold-start case where tapping a
 * notification while the app was swiped away launches the app.
 */
export function addNotificationOpenListener(
  onOpen: (data: Record<string, unknown>) => void,
): { remove: () => void } {
  if (!remotePushSupported()) return { remove: () => undefined };
  configureNotifications();

  const emit = (data: unknown) => {
    if (!data || typeof data !== "object") return;
    onOpen(data as Record<string, unknown>);
  };

  const sub = Notifications.addNotificationResponseReceivedListener((response) => {
    emit(response.notification.request.content.data);
  });

  try {
    const last = Notifications.getLastNotificationResponse();
    if (last) {
      emit(last.notification.request.content.data);
      Notifications.clearLastNotificationResponse();
    }
  } catch {
    // Older native runtimes may not expose the synchronous getter; the
    // listener above still covers taps that happen while the app is running.
  }

  return { remove: () => sub.remove() };
}
