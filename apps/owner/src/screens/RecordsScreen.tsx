import { useCallback, useEffect, useState } from "react";
import { Image, Linking, Pressable, ScrollView, Text, View } from "react-native";
import type { components } from "@parkqr/api";
import { api, assetUrl, authHeaders } from "../api";
import { formatDateTime, formatDuration } from "../format";
import { calculateFee, describeRule, formatMoney } from "../fees";
import {
  amapUrl,
  coordinateLines,
  listLocalSessions,
  type LocalSession,
  mapUrl,
  mergeSessions,
  type RemoteSession,
  type SessionView,
  syncPendingSessions,
} from "../parking";
import { useTheme } from "../theme";
import { Block, Chip, ErrorText, Loading, PageHeader, SecondaryButton } from "../ui";

type Vehicle = components["schemas"]["Vehicle"];
type Filter = "all" | "active" | "ended";

const filters: { key: Filter; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "active", label: "进行中" },
  { key: "ended", label: "已结束" },
];

function openMap(lat: number, lng: number) {
  void Linking.openURL(amapUrl(lat, lng)).catch(() => Linking.openURL(mapUrl(lat, lng)));
}

export function RecordsScreen() {
  const { styles } = useTheme();
  const [sessions, setSessions] = useState<SessionView[]>([]);
  const [filter, setFilter] = useState<Filter>("all");
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(Date.now());
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const load = useCallback(async (showSpinner: boolean) => {
    if (showSpinner) setLoading(true);
    else setRefreshing(true);
    await syncPendingSessions();
    const [local, remote, vehicles] = await Promise.all([
      listLocalSessions(),
      api.GET("/api/v1/parking/sessions", { params: { query: { limit: 100 } } }),
      api.GET("/api/v1/vehicles"),
    ]);
    const localList: LocalSession[] = local;
    const remoteList: RemoteSession[] = remote.data?.items ?? [];
    const vehicleList: Vehicle[] = vehicles.data?.items ?? [];
    const plates = new Map(vehicleList.map((item) => [item.id, item.plate]));
    const merged = mergeSessions(localList, remoteList).map((item) => ({
      ...item,
      plate: item.plate || plates.get(item.vehicle_id) || "本机记录",
    }));
    setSessions(merged);
    if (remote.error || vehicles.error) {
      setError("服务端暂时不可用，下面只显示本机记录");
    } else {
      setError("");
    }
    setLoading(false);
    setRefreshing(false);
  }, []);

  useEffect(() => {
    void load(true);
  }, [load]);

  useEffect(() => {
    const timer = setInterval(() => setTick(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  const now = Math.floor(tick / 1000);
  const selected = sessions.find((item) => item.id === selectedId) ?? null;

  if (loading) {
    return (
      <View style={styles.screen}>
        <Loading />
      </View>
    );
  }

  if (selected) {
    return <RecordDetail item={selected} now={now} onBack={() => setSelectedId(null)} />;
  }

  const visible = sessions.filter((item) => filter === "all" || item.status === filter);

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <Text style={styles.h1}>停车记录</Text>

      <View style={styles.chips}>
        {filters.map((item) => (
          <Chip
            key={item.key}
            label={item.label}
            active={filter === item.key}
            onPress={() => setFilter(item.key)}
          />
        ))}
      </View>

      {error ? <ErrorText>{error}</ErrorText> : null}

      {visible.length === 0 ? (
        <Block>
          <Text style={styles.body}>这里还没有停车记录。</Text>
          <Text style={styles.caption}>在「停车」页记下位置后，记录会出现在这里。</Text>
        </Block>
      ) : (
        visible.map((item) => {
          const duration = Math.max(0, (item.ended_at ?? now) - item.started_at);
          const fee = item.fee ? calculateFee(item.fee, duration) : null;
          return (
            <Pressable key={item.id} onPress={() => setSelectedId(item.id)}>
              <View style={styles.listRow}>
                <View style={styles.row}>
                  <Text style={styles.h2}>{item.plate || "本机记录"}</Text>
                  <Text style={styles.caption}>
                    {item.status === "active" ? "进行中" : "已结束"}
                  </Text>
                </View>
                <Text style={styles.caption}>
                  {formatDateTime(item.started_at)} · 停了 {formatDuration(duration)}
                  {item.user_nickname ? ` · ${item.user_nickname}` : ""}
                </Text>
                <View style={styles.row}>
                  <Text style={item.floor_note ? styles.body : styles.caption} numberOfLines={1}>
                    {item.floor_note || "没有楼层备注"}
                  </Text>
                  {fee != null ? <Text style={styles.money}>{formatMoney(fee)}</Text> : null}
                </View>
              </View>
            </Pressable>
          );
        })
      )}

      <SecondaryButton
        label={refreshing ? "正在刷新…" : "刷新记录"}
        onPress={() => void load(false)}
        busy={refreshing}
      />
      <Text style={styles.caption}>
        记录先保存在本机，联网后同步给同一辆车的成员。不要用它代替停车场官方缴费记录。
      </Text>
    </ScrollView>
  );
}

function RecordDetail({
  item,
  now,
  onBack,
}: {
  item: SessionView;
  now: number;
  onBack: () => void;
}) {
  const { styles } = useTheme();
  const duration = Math.max(0, (item.ended_at ?? now) - item.started_at);
  const fee = item.fee ? calculateFee(item.fee, duration) : null;

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <PageHeader title={item.plate || "本机记录"} onBack={onBack} backLabel="记录" />

      <View style={styles.hero}>
        <View style={styles.heroBadge}>
          <Text style={styles.heroBadgeText}>
            {item.status === "active" ? "进行中" : "已结束"}
          </Text>
        </View>
        <Text style={styles.heroTimer}>{formatDuration(duration)}</Text>
        <Text style={styles.heroLabel}>
          {formatDateTime(item.started_at)}
          {item.ended_at ? ` → ${formatDateTime(item.ended_at)}` : ""}
          {item.user_nickname ? ` · ${item.user_nickname}` : ""}
        </Text>
        {fee != null ? (
          <Text style={styles.heroPlate}>预估 {formatMoney(fee)}</Text>
        ) : null}
      </View>

      {fee != null && item.fee ? (
        <Block>
          <Text style={styles.h2}>费用估算</Text>
          <Text style={styles.body}>{item.fee.name}</Text>
          <Text style={styles.caption}>{describeRule(item.fee)}</Text>
          {item.fee.note ? <Text style={styles.caption}>{item.fee.note}</Text> : null}
          <Text style={styles.caption}>
            按开始停车时的规则快照计算，修改或删除规则不会影响这条记录。最终以停车场收费为准。
          </Text>
        </Block>
      ) : (
        <Block>
          <Text style={styles.h2}>费用</Text>
          <Text style={styles.caption}>这次停车没有记录费率规则。</Text>
        </Block>
      )}

      <Block>
        <Text style={styles.h2}>楼层与位置</Text>
        <Text style={item.floor_note ? styles.body : styles.caption}>
          {item.floor_note || "没有楼层备注"}
        </Text>
        {item.latitude != null && item.longitude != null ? (
          <>
            <Text style={styles.caption}>
              {coordinateLines(item.latitude, item.longitude, item.accuracy)[0]}
            </Text>
            <Text style={styles.caption}>
              {coordinateLines(item.latitude, item.longitude, item.accuracy)[1]}
            </Text>
            <Text
              style={styles.link}
              onPress={() => openMap(item.latitude!, item.longitude!)}
            >
              在地图中查看位置
            </Text>
          </>
        ) : (
          <Text style={styles.caption}>没有记录位置。</Text>
        )}
      </Block>

      <Block>
        <Text style={styles.h2}>照片</Text>
        {item.photos.length === 0 ? (
          <Text style={styles.caption}>没有照片。</Text>
        ) : (
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
            {item.photos.map((photo) => {
              const uri =
                photo.localUri ??
                (photo.remoteId ? assetUrl(`/api/v1/parking/photos/${photo.remoteId}`) : "");
              if (!uri) return null;
              return (
                <Image
                  key={photo.key}
                  source={{ uri, headers: photo.localUri ? undefined : authHeaders() }}
                  style={{ width: 104, height: 104, borderRadius: 16 }}
                />
              );
            })}
          </View>
        )}
      </Block>
    </ScrollView>
  );
}
