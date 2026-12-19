import { useCallback, useEffect, useState } from "react";
import { ScrollView, Text, View } from "react-native";
import type { components } from "@parkqr/api";
import { api, errorMessage } from "../api";
import { relativeTime } from "../format";
import { useTheme } from "../theme";
import { Block, ErrorText, Loading, PageHeader, SecondaryButton } from "../ui";

type NotificationLogItem = components["schemas"]["NotificationLogItem"];

export function NotificationsScreen({ onBack }: { onBack: () => void }) {
  const { styles } = useTheme();
  const [items, setItems] = useState<NotificationLogItem[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    const { data, error: err } = await api.GET("/api/v1/notifications");
    setLoading(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setError("");
    setItems(data.items);
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <PageHeader title="通知记录" onBack={onBack} backLabel="设置" />
      {error ? <ErrorText>{error}</ErrorText> : null}

      <Block>
        <Text style={styles.caption}>
          这里是服务端最近发送的呼叫通知：expo 表示已提交 Expo Push，log 表示设备未注册推送时仅写入日志。通知成功送达不等于已经看到或回应，回应状态以请求页为准。
        </Text>
        {loading ? <Loading /> : null}
        {items && items.length === 0 ? (
          <Text style={styles.body}>还没有通知记录。</Text>
        ) : null}
        {items?.map((item) => (
          <View key={item.id} style={{ gap: 4 }}>
            <Text style={styles.body}>{item.title}</Text>
            <Text style={styles.caption}>
              {item.channel} · {item.status} · {relativeTime(item.created_at)}
            </Text>
          </View>
        ))}
      </Block>

      <SecondaryButton label="刷新" onPress={() => void load()} busy={loading} />
    </ScrollView>
  );
}
