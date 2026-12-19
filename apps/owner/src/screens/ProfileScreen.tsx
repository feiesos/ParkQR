import { useCallback, useEffect, useState } from "react";
import { AppState, ScrollView, Text, View } from "react-native";
import * as Clipboard from "expo-clipboard";
import type { components } from "@parkqr/api";
import { api, apiBaseUrl, errorMessage } from "../api";
import { openNotificationSettings } from "../notifications";
import {
  disablePushNotifications,
  enablePushNotifications,
  getPushStatus,
  type PushStatus,
} from "../push";
import { useTheme } from "../theme";
import {
  Block,
  ErrorText,
  Field,
  Loading,
  PageHeader,
  PrimaryButton,
  SecondaryButton,
} from "../ui";

type User = components["schemas"]["User"];

export function ProfileScreen({
  me,
  recovery,
  onMeChange,
  onBack,
}: {
  me: User;
  recovery: string;
  onMeChange: (user: User) => void;
  onBack: () => void;
}) {
  const { styles } = useTheme();
  const [nickname, setNickname] = useState(me.nickname);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [pushStatus, setPushStatus] = useState<PushStatus | null>(null);
  const [pushBusy, setPushBusy] = useState(false);
  const [pushError, setPushError] = useState("");
  const [pushNotice, setPushNotice] = useState("");

  useEffect(() => {
    setNickname(me.nickname);
  }, [me]);

  const refreshPush = useCallback(async () => {
    try {
      setPushStatus(await getPushStatus());
    } catch {
      // Keep the last known status if the native module is unavailable.
    }
  }, []);

  useEffect(() => {
    void refreshPush();
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "active") void refreshPush();
    });
    return () => sub.remove();
  }, [refreshPush]);

  async function save() {
    if (!nickname.trim()) {
      setError("昵称不能为空");
      return;
    }
    setSaving(true);
    setError("");
    setNotice("");
    const { data, error: err } = await api.PATCH("/api/v1/me", {
      body: { nickname: nickname.trim() },
    });
    setSaving(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    onMeChange(data);
    setNotice("已保存");
  }

  async function enablePush() {
    setPushBusy(true);
    setPushError("");
    setPushNotice("");
    try {
      const result = await enablePushNotifications({
        requestPermission: true,
        forcePrompt: true,
      });
      setPushStatus(result.status);
      if (result.ok) setPushNotice(result.message);
      else setPushError(result.message);
    } catch (err) {
      setPushError(err instanceof Error ? err.message : "开启推送通知失败");
    } finally {
      setPushBusy(false);
    }
  }

  async function disablePush() {
    setPushBusy(true);
    setPushError("");
    setPushNotice("");
    try {
      const result = await disablePushNotifications();
      setPushStatus(result.status);
      if (result.ok) setPushNotice(result.message);
      else setPushError(result.message);
    } catch (err) {
      setPushError(err instanceof Error ? err.message : "关闭推送通知失败");
    } finally {
      setPushBusy(false);
    }
  }

  async function copyRecovery() {
    if (!recovery) return;
    await Clipboard.setStringAsync(recovery);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  }

  const systemBlocked =
    pushStatus?.supported === true &&
    pushStatus.permission === "denied" &&
    !pushStatus.canAskAgain;

  return (
    <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
      <PageHeader title="账号与通知" onBack={onBack} backLabel="设置" />
      {error ? <ErrorText>{error}</ErrorText> : null}
      {notice ? <Text style={styles.caption}>{notice}</Text> : null}

      <Block>
        <Field label="昵称" value={nickname} onChangeText={setNickname} maxLength={40} />
        <PrimaryButton label="保存设置" onPress={() => void save()} busy={saving} />
      </Block>

      <Block>
        <Text style={styles.h2}>挪车推送通知</Text>
        {pushStatus === null ? (
          <Loading />
        ) : !pushStatus.supported ? (
          <Text style={styles.caption}>当前平台不支持远程推送通知。</Text>
        ) : pushStatus.registered ? (
          <>
            <Text style={styles.body}>
              已开启。应用退到后台或被系统划掉后，仍能收到挪车呼叫；点击通知会直接打开对应请求。
            </Text>
            <SecondaryButton
              label="关闭推送通知"
              onPress={() => void disablePush()}
              busy={pushBusy}
            />
          </>
        ) : (
          <>
            <Text style={styles.caption}>
              {pushStatus.disabled
                ? "推送已关闭。关闭期间只有在打开 App 时才能看到新请求。"
                : systemBlocked
                  ? "系统通知权限已关闭，请在系统设置中允许 ParkQR 发送通知。"
                  : "开启后，即使应用在后台或被系统划掉，也能收到挪车呼叫。"}
            </Text>
            {!pushStatus.hasProjectId ? (
              <Text style={styles.caption}>
                尚未配置 EAS Project ID：请在 app.json 的 extra.eas.projectId 中填写，或设置
                EXPO_PUBLIC_EAS_PROJECT_ID。
              </Text>
            ) : null}
            {systemBlocked ? (
              <SecondaryButton
                label="去系统设置开启通知"
                onPress={() => void openNotificationSettings()}
              />
            ) : (
              <SecondaryButton
                label="开启推送通知"
                onPress={() => void enablePush()}
                busy={pushBusy}
              />
            )}
          </>
        )}
        {pushError ? <ErrorText>{pushError}</ErrorText> : null}
        {pushNotice ? <Text style={styles.caption}>{pushNotice}</Text> : null}
      </Block>

      <Block>
        <Text style={styles.h2}>恢复码</Text>
        <Text style={styles.caption}>
          换手机时用它找回车辆。恢复码只在服务端保存哈希，请自己保管好。
        </Text>
        <Text style={styles.mono} selectable>
          {recovery || "本机没有保存恢复码"}
        </Text>
        {recovery ? (
          <SecondaryButton
            label={copied ? "已复制" : "复制恢复码"}
            onPress={() => void copyRecovery()}
          />
        ) : null}
      </Block>

      <Block>
        <Text style={styles.h2}>服务信息</Text>
        <View style={styles.row}>
          <Text style={styles.caption}>API</Text>
          <Text style={styles.caption} selectable>
            {apiBaseUrl}
          </Text>
        </View>
        <View style={styles.row}>
          <Text style={styles.caption}>账号 ID</Text>
          <Text style={styles.caption} selectable>
            {me.id}
          </Text>
        </View>
      </Block>
    </ScrollView>
  );
}
