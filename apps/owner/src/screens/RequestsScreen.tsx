import { useCallback, useEffect, useRef, useState } from "react";
import {
  ActivityIndicator,
  Linking,
  Pressable,
  ScrollView,
  Text,
  View,
} from "react-native";
import type { components } from "@parkqr/api";
import { api, errorMessage } from "../api";
import { relativeTime } from "../format";
import { amapUrl, coordinateLines, currentLocation, mapUrl } from "../parking";
import { useTheme } from "../theme";
import {
  Block,
  Chip,
  ErrorText,
  Field,
  PageHeader,
  PrimaryButton,
  SecondaryButton,
} from "../ui";

type OwnerRequest = components["schemas"]["OwnerRequest"];
type LocationShare = components["schemas"]["LocationShare"];
type Filter = "pending" | "replied" | "closed" | "all";

const filters: { key: Filter; label: string }[] = [
  { key: "pending", label: "待回应" },
  { key: "replied", label: "已回应" },
  { key: "closed", label: "已关闭" },
  { key: "all", label: "全部" },
];

const statusLabels: Record<string, string> = {
  pending: "待回应",
  replied: "已回应",
  closed: "已关闭",
};

function openCoords(location: LocationShare) {
  void Linking.openURL(amapUrl(location.latitude, location.longitude)).catch(() =>
    Linking.openURL(mapUrl(location.latitude, location.longitude)),
  );
}

export function RequestsScreen({
  openRequestId,
  onOpenRequestConsumed,
}: {
  openRequestId?: string | null;
  onOpenRequestConsumed?: () => void;
} = {}) {
  const { styles } = useTheme();
  const [filter, setFilter] = useState<Filter>("pending");
  const [items, setItems] = useState<OwnerRequest[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(openRequestId ?? null);
  const mounted = useRef(true);

  useEffect(() => {
    if (!openRequestId) return;
    setSelectedId(openRequestId);
    onOpenRequestConsumed?.();
  }, [openRequestId, onOpenRequestConsumed]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const loadList = useCallback(
    async (showSpinner: boolean) => {
      if (showSpinner) setLoading(true);
      const { data, error: err } = await api.GET("/api/v1/requests", {
        params: { query: filter === "all" ? {} : { status: filter } },
      });
      if (!mounted.current) return;
      if (err || !data) {
        setError(errorMessage(err));
      } else {
        setError("");
        setItems(data.items);
      }
      if (showSpinner) setLoading(false);
    },
    [filter],
  );

  useEffect(() => {
    void loadList(true);
    const timer = setInterval(() => {
      void loadList(false);
    }, 5000);
    return () => clearInterval(timer);
  }, [loadList]);

  if (selectedId) {
    return (
      <RequestDetail
        requestId={selectedId}
        onBack={() => {
          setSelectedId(null);
          void loadList(false);
        }}
      />
    );
  }

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <Text style={styles.h1}>挪车请求</Text>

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

      {loading ? (
        <ActivityIndicator />
      ) : items.length === 0 ? (
        <Block>
          <Text style={styles.body}>这个分类下暂时没有请求。</Text>
          <Text style={styles.caption}>
            有人在车旁扫码呼叫时，这里会自动出现；每 5 秒自动更新。
          </Text>
        </Block>
      ) : (
        items.map((item) => (
          <Pressable key={item.id} onPress={() => setSelectedId(item.id)}>
            <View style={styles.listRow}>
              <View style={styles.row}>
                <Text style={styles.h2}>{item.plate}</Text>
                <Text style={styles.caption}>{statusLabels[item.status] ?? item.status}</Text>
              </View>
              <Text style={styles.caption}>
                {relativeTime(item.created_at)} · {item.reason}
              </Text>
              {item.message ? (
                <Text style={styles.body} numberOfLines={2}>
                  “{item.message}”
                </Text>
              ) : null}
              {item.nudge_count > 0 ? (
                <Text style={styles.caption}>路人已催促 {item.nudge_count} 次</Text>
              ) : null}
            </View>
          </Pressable>
        ))
      )}
    </ScrollView>
  );
}

function RequestDetail({
  requestId,
  onBack,
}: {
  requestId: string;
  onBack: () => void;
}) {
  const { styles, colors } = useTheme();
  const [detail, setDetail] = useState<OwnerRequest | null>(null);
  const [error, setError] = useState("");
  const [replyText, setReplyText] = useState("");
  const [sending, setSending] = useState(false);
  const [closing, setClosing] = useState(false);
  const [locBusy, setLocBusy] = useState(false);
  const [locNotice, setLocNotice] = useState("");
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const loadDetail = useCallback(async () => {
    const { data, error: err } = await api.GET("/api/v1/requests/{requestId}", {
      params: { path: { requestId } },
    });
    if (!mounted.current) return;
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setDetail(data);
  }, [requestId]);

  useEffect(() => {
    void loadDetail();
    const timer = setInterval(() => void loadDetail(), 5000);
    return () => clearInterval(timer);
  }, [loadDetail]);

  async function shareMyLocation() {
    if (!detail) return;
    setLocBusy(true);
    setError("");
    setLocNotice("");
    try {
      const coords = await currentLocation();
      const { data, error: err } = await api.POST(
        "/api/v1/requests/{requestId}/location",
        {
          params: { path: { requestId: detail.id } },
          body: {
            latitude: coords.latitude,
            longitude: coords.longitude,
            accuracy: coords.accuracy,
            note: "",
            ttl_seconds: 900,
          },
        },
      );
      if (err || !data) {
        setError(errorMessage(err));
        return;
      }
      setDetail(data);
      setLocNotice("位置已共享，15 分钟后自动失效");
    } catch (err) {
      setError(err instanceof Error ? err.message : "定位失败");
    } finally {
      setLocBusy(false);
    }
  }

  async function stopSharingLocation() {
    if (!detail) return;
    setLocBusy(true);
    setError("");
    const { data, error: err } = await api.DELETE(
      "/api/v1/requests/{requestId}/location",
      { params: { path: { requestId: detail.id } } },
    );
    setLocBusy(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setDetail(data);
    setLocNotice("已停止共享位置");
  }

  async function askVisitorLocation() {
    if (!detail) return;
    setLocBusy(true);
    setError("");
    const { data, error: err } = await api.POST(
      "/api/v1/requests/{requestId}/location-request",
      { params: { path: { requestId: detail.id } } },
    );
    setLocBusy(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setDetail(data);
    setLocNotice("已请求路人分享位置，页面会自动更新");
  }

  async function sendReply() {
    if (!detail || !replyText.trim()) return;
    setSending(true);
    setError("");
    const { data, error: err } = await api.POST(
      "/api/v1/requests/{requestId}/reply",
      { params: { path: { requestId: detail.id } }, body: { message: replyText.trim() } },
    );
    setSending(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setDetail(data);
    setReplyText("");
  }

  async function closeRequest() {
    if (!detail) return;
    setClosing(true);
    setError("");
    const { data, error: err } = await api.POST(
      "/api/v1/requests/{requestId}/close",
      { params: { path: { requestId: detail.id } } },
    );
    setClosing(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setDetail(data);
  }

  if (!detail) {
    return (
      <View style={[styles.scroll, { flex: 1 }]}>
        <PageHeader title="请求详情" onBack={onBack} backLabel="请求" />
        {error ? <ErrorText>{error}</ErrorText> : null}
        <ActivityIndicator />
      </View>
    );
  }

  const ownerShare = detail.locations.find((loc) => loc.party === "owner");
  const visitorShare = detail.locations.find((loc) => loc.party === "visitor");
  const closed = detail.status === "closed";

  return (
    <View style={{ flex: 1 }}>
      <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
        <PageHeader
          title={detail.plate}
          onBack={onBack}
          backLabel="请求"
          right={
            <View style={styles.tinyBadge}>
              <Text style={styles.tinyBadgeText}>
                {statusLabels[detail.status] ?? detail.status}
              </Text>
            </View>
          }
        />

        {error ? <ErrorText>{error}</ErrorText> : null}

        <Block>
          <Text style={styles.body}>{detail.reason}</Text>
          <Text style={styles.caption}>
            {relativeTime(detail.created_at)}
            {detail.nudge_count > 0 ? ` · 路人已催促 ${detail.nudge_count} 次` : ""}
          </Text>
          {detail.message ? <Text style={styles.body}>“{detail.message}”</Text> : null}
        </Block>

        <View style={{ gap: 8 }}>
          <Text style={styles.h2}>对话</Text>
          {detail.messages.length === 0 ? (
            <Text style={styles.caption}>还没有回复消息。</Text>
          ) : (
            detail.messages.map((message) => (
              <View
                key={message.id}
                style={[
                  styles.block,
                  {
                    padding: 16,
                    backgroundColor:
                      message.sender === "owner" ? colors.black : undefined,
                  },
                ]}
              >
                <Text
                  style={[
                    styles.caption,
                    message.sender === "owner" ? { color: colors.white } : null,
                  ]}
                >
                  {message.sender === "owner" ? "我" : "系统"}
                </Text>
                <Text
                  style={[
                    styles.body,
                    message.sender === "owner" ? { color: colors.white } : null,
                  ]}
                >
                  {message.content}
                </Text>
              </View>
            ))
          )}
        </View>

        <View style={{ gap: 12 }}>
          <Text style={styles.h2}>位置共享</Text>
          {locNotice ? <Text style={styles.caption}>{locNotice}</Text> : null}

          {ownerShare ? (
            <Block style={{ padding: 16 }}>
              <Text style={styles.body}>你共享的位置</Text>
              <Text style={styles.caption}>
                {coordinateLines(ownerShare.latitude, ownerShare.longitude, ownerShare.accuracy)[0]}{" "}
                · {relativeTime(ownerShare.updated_at)}
              </Text>
              <Text style={styles.caption}>
                {coordinateLines(ownerShare.latitude, ownerShare.longitude, ownerShare.accuracy)[1]}
              </Text>
              <Text style={styles.link} onPress={() => openCoords(ownerShare)}>
                在地图中查看
              </Text>
              <SecondaryButton
                label="停止共享位置"
                onPress={() => void stopSharingLocation()}
                busy={locBusy}
              />
            </Block>
          ) : !closed ? (
            <>
              {detail.visitor_requested_at ? (
                <Text style={styles.caption}>路人请求你分享位置。</Text>
              ) : null}
              <SecondaryButton
                label="分享我的位置"
                onPress={() => void shareMyLocation()}
                busy={locBusy}
              />
            </>
          ) : null}

          {visitorShare ? (
            <Block style={{ padding: 16 }}>
              <Text style={styles.body}>路人共享的位置</Text>
              <Text style={styles.caption}>
                {coordinateLines(visitorShare.latitude, visitorShare.longitude, visitorShare.accuracy)[0]}{" "}
                · {relativeTime(visitorShare.updated_at)}
              </Text>
              <Text style={styles.caption}>
                {coordinateLines(visitorShare.latitude, visitorShare.longitude, visitorShare.accuracy)[1]}
              </Text>
              {visitorShare.note ? (
                <Text style={styles.caption}>“{visitorShare.note}”</Text>
              ) : null}
              <Text style={styles.link} onPress={() => openCoords(visitorShare)}>
                在地图中查看
              </Text>
            </Block>
          ) : !closed ? (
            <SecondaryButton
              label={detail.owner_requested_at ? "再次请求路人分享位置" : "请求路人分享位置"}
              onPress={() => void askVisitorLocation()}
              busy={locBusy}
            />
          ) : null}

          <Text style={styles.caption}>
            位置只在本次请求内可见，默认 15 分钟过期；关闭请求后立即失效。
          </Text>
        </View>

        {closed ? (
          <Text style={styles.caption}>请求已关闭，不能再回复。</Text>
        ) : (
          <SecondaryButton label="关闭请求" onPress={() => void closeRequest()} busy={closing} />
        )}
        <View style={{ height: 8 }} />
      </ScrollView>

      {!closed ? (
        <View style={{ paddingHorizontal: 24, paddingTop: 12, paddingBottom: 16, gap: 12 }}>
          <Field
            label="回应路人"
            value={replyText}
            onChangeText={setReplyText}
            placeholder="例如：马上下来，请稍等 3 分钟"
            maxLength={300}
            multiline
          />
          <PrimaryButton
            label={detail.status === "replied" ? "再发一条" : "发送回应"}
            onPress={() => void sendReply()}
            busy={sending}
            disabled={!replyText.trim()}
          />
        </View>
      ) : null}
    </View>
  );
}
