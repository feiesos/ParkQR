import { useCallback, useEffect, useState } from "react";
import { ScrollView, Text, View } from "react-native";
import type { components } from "@parkqr/api";
import { api, errorMessage } from "../api";
import { formatDateTime } from "../format";
import { useTheme } from "../theme";
import { Block, ErrorText, Loading, PageHeader, PrimaryButton } from "../ui";

type BackupStatus = components["schemas"]["BackupStatus"];
type BackupInfo = components["schemas"]["BackupInfo"];

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function intervalLabel(seconds: number): string {
  if (seconds <= 0) return "自动备份已关闭";
  if (seconds % 3600 === 0) return `每 ${seconds / 3600} 小时自动备份`;
  return `每 ${Math.round(seconds / 60)} 分钟自动备份`;
}

export function BackupScreen({ onBack }: { onBack: () => void }) {
  const { styles } = useTheme();
  const [status, setStatus] = useState<BackupStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    const { data, error: err } = await api.GET("/api/v1/backups");
    if (err || !data) {
      setError(errorMessage(err));
    } else {
      setError("");
      setStatus(data);
    }
    setLoading(false);
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function createBackup() {
    setBusy(true);
    setError("");
    setNotice("");
    const { data, error: err } = await api.POST("/api/v1/backups");
    setBusy(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setNotice(`已创建 ${data.name}`);
    await load();
  }

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <PageHeader title="数据与备份" onBack={onBack} backLabel="设置" />
      {error ? <ErrorText>{error}</ErrorText> : null}
      {notice ? <Text style={styles.caption}>{notice}</Text> : null}
      {loading ? <Loading /> : null}

      {status ? (
        <>
          <Block>
            <Text style={styles.h2}>{intervalLabel(status.interval_seconds)}</Text>
            <Text style={styles.caption}>
              保留最近 {status.keep} 份快照，旧的会自动清理。备份文件保存在服务端的数据目录里。
            </Text>
            {status.latest ? (
              <Text style={styles.body}>
                最近一次：{formatDateTime(status.latest.created_at)} ·{" "}
                {formatSize(status.latest.size_bytes)}
              </Text>
            ) : (
              <Text style={styles.caption}>还没有备份文件。</Text>
            )}
            <PrimaryButton
              label={busy ? "正在备份…" : "立即创建备份"}
              onPress={() => void createBackup()}
              busy={busy}
            />
          </Block>

          <Block>
            <Text style={styles.h2}>备份文件</Text>
            {status.items.length === 0 ? (
              <Text style={styles.caption}>点上面的按钮创建第一份备份。</Text>
            ) : (
              status.items.map((item: BackupInfo) => (
                <View key={item.name} style={styles.row}>
                  <Text style={styles.mono}>{item.name}</Text>
                  <Text style={styles.caption}>{formatSize(item.size_bytes)}</Text>
                </View>
              ))
            )}
          </Block>

          <Text style={styles.caption}>
            备份是服务端 SQLite 的一致性快照（VACUUM INTO）。停车轨迹只存在手机上，不包含在服务端备份里。
          </Text>
        </>
      ) : null}
    </ScrollView>
  );
}
