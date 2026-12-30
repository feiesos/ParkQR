import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Image, Linking, Pressable, ScrollView, Text, View } from "react-native";
import * as ImagePicker from "expo-image-picker";
import type { components } from "@parkqr/api";
import { api, assetUrl, authHeaders, errorMessage } from "../api";
import { formatDuration } from "../format";
import { calculateFee, describeRule, formatMoney, getDefaultFeeRule, ruleToSnapshot } from "../fees";
import {
  amapUrl,
  coordinateLines,
  currentLocation,
  getActiveLocal,
  getLocalSession,
  type LocalSession,
  mapUrl,
  newSessionId,
  syncSession,
  syncPendingSessions,
  upsertLocalSession,
} from "../parking";
import { cancelFeeReminders, scheduleFeeReminders } from "../notifications";
import { useTheme } from "../theme";
import {
  Block,
  Chip,
  ErrorText,
  Field,
  Loading,
  PrimaryButton,
  SecondaryButton,
  Sheet,
} from "../ui";

type Vehicle = components["schemas"]["Vehicle"];

export function ParkScreen() {
  const { styles } = useTheme();
  const [vehicles, setVehicles] = useState<Vehicle[]>([]);
  const [vehicleId, setVehicleId] = useState("");
  const [session, setSession] = useState<LocalSession | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [floorDraft, setFloorDraft] = useState("");
  const [sheet, setSheet] = useState<"note" | "photos" | null>(null);
  const [tick, setTick] = useState(Date.now());
  // Sync callbacks resolve later and must not resurrect a session that the
  // user already ended, so compare against the latest value in a ref.
  const sessionRef = useRef<LocalSession | null>(null);

  const selected = vehicles.find((item) => item.id === vehicleId) ?? vehicles[0];

  const load = useCallback(async () => {
    setLoading(true);
    const { data, error: err } = await api.GET("/api/v1/vehicles");
    if (err || !data) {
      setError(errorMessage(err));
      setLoading(false);
      return;
    }
    setVehicles(data.items);
    const nextID = vehicleId || data.items[0]?.id || "";
    setVehicleId(nextID);
    const active = await getActiveLocal(nextID);
    setSession(active);
    sessionRef.current = active;
    setFloorDraft(active?.floor_note ?? "");
    setLoading(false);
    void syncPendingSessions();
  }, [vehicleId]);

  useEffect(() => {
    void load();
    // Load once; vehicle switches reload the local session below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const timer = setInterval(() => setTick(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  useEffect(() => {
    sessionRef.current = session;
  }, [session]);

  async function switchVehicle(id: string) {
    setVehicleId(id);
    setError("");
    setNotice("");
    const active = await getActiveLocal(id);
    sessionRef.current = active;
    setSession(active);
    setFloorDraft(active?.floor_note ?? "");
  }

  function applySynced(synced: LocalSession) {
    const current = sessionRef.current;
    if (!current || current.id !== synced.id) return;
    if (synced.status === "ended") {
      // Another device ended this session; drop the active card.
      sessionRef.current = null;
      setSession(null);
      setFloorDraft("");
      setNotice("这次停车已在其他设备结束");
      void cancelFeeReminders(synced.id);
      return;
    }
    sessionRef.current = synced;
    setSession(synced);
  }

  async function startParking() {
    if (!selected) return;
    setBusy(true);
    setError("");
    setNotice("");
    const now = Math.floor(Date.now() / 1000);
    const rule = await getDefaultFeeRule();
    const base: LocalSession = {
      id: newSessionId(),
      vehicle_id: selected.id,
      status: "active",
      started_at: now,
      floor_note: "",
      fee: rule ? ruleToSnapshot(rule) : undefined,
      photos: [],
      synced: false,
    };
    // Save the timestamp before asking for a fix: on Android the location
    // request can take a while, and the record should exist regardless.
    await upsertLocalSession(base);
    sessionRef.current = base;
    setSession(base);
    setFloorDraft("");
    setNotice("已记录时间，正在获取位置…");
    void scheduleFeeReminders(base);

    try {
      const coords = await currentLocation();
      // The user may have ended the session while we were waiting for a fix.
      const latest = await getLocalSession(base.id);
      if (!latest) return;
      const located: LocalSession = { ...latest, ...coords };
      await upsertLocalSession(located);
      if (located.status === "active") {
        sessionRef.current = located;
        setSession(located);
        setNotice("停车位置已记录");
      } else {
        // The user ended the session while we were waiting for the fix; the
        // location still belongs to that record.
        setNotice("定位完成，位置已写入这次停车记录");
      }
      void syncSession(located)
        .then(applySynced)
        .catch(() => setNotice("已保存在本机，联网后会自动同步"));
    } catch (err) {
      setNotice(
        `${err instanceof Error ? err.message : "定位失败"}。已先保存停车时间`,
      );
      const latest = await getLocalSession(base.id);
      if (latest) {
        void syncSession(latest)
          .then(applySynced)
          .catch(() => undefined);
      }
    } finally {
      setBusy(false);
    }
  }

  async function saveFloor(note: string) {
    if (!session) return;
    const latest = (await getLocalSession(session.id)) ?? session;
    const updated: LocalSession = { ...latest, floor_note: note };
    await upsertLocalSession(updated);
    sessionRef.current = updated;
    setSession(updated);
    setSheet(null);
    setNotice("楼层备注已保存");
    void syncSession(updated)
      .then(applySynced)
      .catch(() => setNotice("已保存在本机，联网后会自动同步"));
  }

  async function updateLocation() {
    if (!session) return;
    setBusy(true);
    setError("");
    try {
      const coords = await currentLocation();
      const latest = await getLocalSession(session.id);
      if (!latest || latest.status !== "active") {
        setNotice("这次停车已经结束，位置没有写入");
        return;
      }
      const updated: LocalSession = { ...latest, ...coords };
      await upsertLocalSession(updated);
      sessionRef.current = updated;
      setSession(updated);
      setNotice("位置已更新");
      void syncSession(updated)
        .then(applySynced)
        .catch(() => setNotice("位置已保存在本机，联网后同步"));
    } catch (err) {
      setError(err instanceof Error ? err.message : "定位失败");
    } finally {
      setBusy(false);
    }
  }

  async function addPhoto(source: "camera" | "library") {
    if (!session) return;
    setError("");
    try {
      if (source === "camera") {
        const permission = await ImagePicker.requestCameraPermissionsAsync();
        if (!permission.granted) {
          setError("没有相机权限，可以在系统设置里开启");
          return;
        }
      }
      const result =
        source === "camera"
          ? await ImagePicker.launchCameraAsync({ quality: 0.7 })
          : await ImagePicker.launchImageLibraryAsync({
              mediaTypes: ["images"],
              quality: 0.7,
            });
      if (result.canceled || !result.assets[0]) return;
      const asset = result.assets[0];
      // The user may have ended the session while the camera was open.
      const latest = (await getLocalSession(session.id)) ?? session;
      const updated: LocalSession = {
        ...latest,
        photos: [
          ...latest.photos,
          {
            local_uri: asset.uri,
            mime_type: asset.mimeType ?? "image/jpeg",
            synced: false,
          },
        ],
      };
      await upsertLocalSession(updated);
      sessionRef.current = updated;
      setSession(updated);
      setNotice("照片已保存，正在同步");
      void syncSession(updated)
        .then(applySynced)
        .catch(() => setNotice("照片只保存在本机，联网后再同步"));
    } catch (err) {
      setError(err instanceof Error ? err.message : "添加照片失败");
    }
  }

  function finishParking() {
    if (!session) return;
    Alert.alert("结束这次停车？", "结束后仍可在「记录」里查看楼层、照片、位置和费用。", [
      { text: "取消", style: "cancel" },
      {
        text: "结束",
        onPress: () => {
          void (async () => {
            const latest = (await getLocalSession(session.id)) ?? session;
            const updated: LocalSession = {
              ...latest,
              status: "ended",
              ended_at: Math.floor(Date.now() / 1000),
            };
            await upsertLocalSession(updated);
            sessionRef.current = null;
            setSession(null);
            setFloorDraft("");
            setNotice("停车已结束，记录已保存");
            void cancelFeeReminders(updated.id);
            void syncSession(updated).catch(() => undefined);
          })();
        },
      },
    ]);
  }

  function openMap(lat: number, lng: number) {
    void Linking.openURL(amapUrl(lat, lng)).catch(() => Linking.openURL(mapUrl(lat, lng)));
  }

  if (loading) {
    return (
      <View style={styles.screen}>
        <Loading />
      </View>
    );
  }

  if (vehicles.length === 0) {
    return (
      <ScrollView contentContainerStyle={styles.scroll}>
        <Text style={styles.h1}>停车</Text>
        <Block>
          <Text style={styles.body}>还没有车辆。先在「设置 → 车辆与二维码」里添加一辆车。</Text>
        </Block>
      </ScrollView>
    );
  }

  const elapsed = session ? Math.max(0, Math.floor(tick / 1000) - session.started_at) : 0;
  const fee = session?.fee;
  const feeNow = fee ? calculateFee(fee, elapsed) : 0;
  const freeLeft = fee ? fee.free_minutes * 60 - elapsed : 0;

  return (
    <>
      <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
        <Text style={styles.h1}>停车</Text>

        {vehicles.length > 1 ? (
          <View style={styles.chips}>
            {vehicles.map((item) => (
              <Chip
                key={item.id}
                label={item.plate}
                active={item.id === (selected?.id ?? "")}
                onPress={() => void switchVehicle(item.id)}
              />
            ))}
          </View>
        ) : null}

        {error ? <ErrorText>{error}</ErrorText> : null}
        {notice ? <Text style={styles.caption}>{notice}</Text> : null}

        {session ? (
          <>
            <View style={styles.hero}>
              <View style={styles.heroBadge}>
                <Text style={styles.heroBadgeText}>正在停车</Text>
              </View>
              <Text style={styles.heroPlate}>{selected?.plate ?? "我的车"}</Text>
              <Text style={styles.heroTimer}>{formatDuration(elapsed)}</Text>
              {/* Fee snapshot line: free countdown first, then the estimate. */}
              {fee ? (
                <Text style={styles.heroLabel}>
                  {freeLeft > 0
                    ? `${describeRule(fee)} · 免费还剩 ${formatDuration(freeLeft)}`
                    : `已计费 · 预估 ${formatMoney(feeNow)}（${describeRule(fee)}）`}
                </Text>
              ) : (
                <Text style={styles.heroLabel}>没有设置计费规则，只记录停车信息</Text>
              )}
            </View>

            {/* Compact status capsules: tap to add or review each detail. */}
            <View style={styles.statusRow}>
              <Pressable
                style={styles.statusPill}
                onPress={() => {
                  if (session.latitude != null && session.longitude != null) {
                    openMap(session.latitude, session.longitude);
                  } else {
                    void updateLocation();
                  }
                }}
              >
                <Text style={styles.statusPillText}>
                  {session.latitude != null && session.longitude != null
                    ? "位置已记录"
                    : "未记录位置"}
                </Text>
              </Pressable>
              <Pressable style={styles.statusPill} onPress={() => setSheet("photos")}>
                <Text style={styles.statusPillText}>
                  {session.photos.length > 0
                    ? `${session.photos.length} 张照片`
                    : "添加照片"}
                </Text>
              </Pressable>
              <Pressable
                style={styles.statusPill}
                onPress={() => {
                  setFloorDraft(session.floor_note);
                  setSheet("note");
                }}
              >
                <Text style={styles.statusPillText}>
                  {session.floor_note ? "编辑备注" : "添加备注"}
                </Text>
              </Pressable>
            </View>

            {session.floor_note ? (
              <Text style={styles.body}>{session.floor_note}</Text>
            ) : (
              <Text style={styles.caption}>地下车库信号弱时，楼层备注比定位更可靠。</Text>
            )}

            {session.latitude != null && session.longitude != null ? (
              <>
                <Text style={styles.caption}>
                  {
                    coordinateLines(
                      session.latitude,
                      session.longitude,
                      session.accuracy,
                    )[0]
                  }
                </Text>
                <Text style={styles.caption}>
                  {
                    coordinateLines(
                      session.latitude,
                      session.longitude,
                      session.accuracy,
                    )[1]
                  }
                </Text>
              </>
            ) : null}

            <View style={styles.row}>
              <SecondaryButton
                label={busy ? "正在定位…" : "更新位置"}
                onPress={() => void updateLocation()}
                busy={busy}
                style={{ flex: 1 }}
              />
              <SecondaryButton
                label="编辑备注"
                onPress={() => {
                  setFloorDraft(session.floor_note);
                  setSheet("note");
                }}
                style={{ flex: 1 }}
              />
            </View>

            <PrimaryButton label="结束停车" onPress={finishParking} />
          </>
        ) : (
          <>
            <Block>
              <Text style={styles.caption}>准备停车</Text>
              <Text style={styles.heroSmall}>{selected?.plate ?? "我的车"}</Text>
              <Text style={styles.body}>
                记下当前时间、位置、楼层和照片。记录先写在本机，联网后自动同步给家人。
              </Text>
              {selected?.leave_message ? (
                <Text style={styles.caption}>离车留言：{selected.leave_message}</Text>
              ) : null}
            </Block>

            <Block>
              <Text style={styles.h2}>计费规则</Text>
              <DefaultRuleSummary />
            </Block>

            <PrimaryButton
              label={busy ? "正在记录…" : "记下停车位置"}
              onPress={() => void startParking()}
              busy={busy}
            />
            <Text style={styles.caption}>
              地下车库定位可能不准，建议同时填写楼层备注并拍照。费率规则可在「设置 → 计费与提醒」里修改。
            </Text>
          </>
        )}
      </ScrollView>

      <Sheet
        visible={sheet === "note"}
        title="楼层与备注"
        onClose={() => setSheet(null)}
        footer={<PrimaryButton label="保存备注" onPress={() => void saveFloor(floorDraft.trim())} />}
      >
        <Field
          label="例如：B2 层，靠近 3 号电梯"
          value={floorDraft}
          onChangeText={setFloorDraft}
          placeholder="地下车库信号不好，备注比定位更可靠"
          maxLength={120}
          multiline
        />
        <Text style={styles.caption}>备注会跟随这次停车记录同步给同一辆车的成员。</Text>
      </Sheet>

      <Sheet
        visible={sheet === "photos"}
        title="停车照片"
        onClose={() => setSheet(null)}
        footer={
          <View style={styles.row}>
            <SecondaryButton
              label="拍照"
              style={{ flex: 1 }}
              onPress={() => void addPhoto("camera")}
            />
            <SecondaryButton
              label="从相册选"
              style={{ flex: 1 }}
              onPress={() => void addPhoto("library")}
            />
          </View>
        }
      >
        {session && session.photos.length > 0 ? (
          <ScrollView horizontal showsHorizontalScrollIndicator={false}>
            <View style={{ flexDirection: "row", gap: 8 }}>
              {session.photos.map((photo, index) => {
                const uri =
                  photo.local_uri ?? (photo.id ? assetUrl(`/api/v1/parking/photos/${photo.id}`) : "");
                if (!uri) return null;
                return (
                  <Image
                    key={photo.id ?? `local-${index}`}
                    source={{ uri, headers: photo.local_uri ? undefined : authHeaders() }}
                    style={{ width: 140, height: 140, borderRadius: 16 }}
                  />
                );
              })}
            </View>
          </ScrollView>
        ) : (
          <Text style={styles.caption}>还没有照片。拍下车位编号或周围环境，找车时更直观。</Text>
        )}
        <Text style={styles.caption}>照片会去除 EXIF 后同步到你的账号，仅同一辆车的成员可见。</Text>
      </Sheet>
    </>
  );
}

/** Shows the rule that a new session would snapshot, without loading the editor. */
function DefaultRuleSummary() {
  const { styles } = useTheme();
  const [text, setText] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    void getDefaultFeeRule().then((rule) => {
      if (!active) return;
      setText(rule ? `${rule.name} · ${describeRule(rule)}` : "");
    });
    return () => {
      active = false;
    };
  }, []);

  if (text === null) return <Text style={styles.caption}>正在读取费率规则…</Text>;
  if (!text) {
    return (
      <Text style={styles.caption}>
        还没有费率规则。可以先去「设置 → 计费与提醒」添加，或在没有规则的情况下只记录停车。
      </Text>
    );
  }
  return <Text style={styles.body}>{text}</Text>;
}
