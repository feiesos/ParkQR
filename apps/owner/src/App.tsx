import { useCallback, useEffect, useState } from "react";
import {
  ActivityIndicator,
  AppState,
  Platform,
  Pressable,
  Text,
  View,
} from "react-native";
import { StatusBar } from "expo-status-bar";
import { SafeAreaProvider, SafeAreaView, useSafeAreaInsets } from "react-native-safe-area-context";
import type { components } from "@parkqr/api";
import { api, errorMessage, setApiToken } from "./api";
import { storage } from "./storage";
import { useTheme } from "./theme";
import { Block, ErrorText, PrimaryButton } from "./ui";
import { RequestsScreen } from "./screens/RequestsScreen";
import { MeScreen } from "./screens/MeScreen";
import { ParkScreen } from "./screens/ParkScreen";
import { RecordsScreen } from "./screens/RecordsScreen";
import { configureNotifications, rescheduleActiveReminders } from "./notifications";
import {
  addNativePushTokenListener,
  addNotificationOpenListener,
  isContactPushData,
  promptEnablePushIfNeeded,
  syncPushRegistration,
} from "./push";

type User = components["schemas"]["User"];
type Phase = "boot" | "offline" | "welcome" | "ready";
type Tab = "park" | "records" | "requests" | "me";

export default function App() {
  return (
    <SafeAreaProvider>
      <Root />
    </SafeAreaProvider>
  );
}

function Root() {
  const { styles } = useTheme();
  const insets = useSafeAreaInsets();
  const [phase, setPhase] = useState<Phase>("boot");
  const [me, setMe] = useState<User | null>(null);
  const [recovery, setRecovery] = useState("");
  const [showRecovery, setShowRecovery] = useState(false);
  const [bootError, setBootError] = useState("");
  const [signupBusy, setSignupBusy] = useState(false);
  const [signupError, setSignupError] = useState("");
  const [tab, setTab] = useState<Tab>("park");
  const [pendingCount, setPendingCount] = useState(0);
  const [openRequestId, setOpenRequestId] = useState<string | null>(null);

  const consumeOpenRequest = useCallback(() => setOpenRequestId(null), []);

  const boot = useCallback(async () => {
    setPhase("boot");
    setBootError("");
    try {
      const token = await storage.getToken();
      const savedRecovery = await storage.getRecovery();
      if (savedRecovery) setRecovery(savedRecovery);
      if (!token) {
        setPhase("welcome");
        return;
      }
      setApiToken(token);
      const { data, response } = await api.GET("/api/v1/me");
      if (data) {
        setMe(data);
        setPhase("ready");
        return;
      }
      if (response?.status === 401) {
        await storage.clearToken();
        setApiToken(null);
        setPhase("welcome");
        return;
      }
      setBootError("无法连接服务端");
      setPhase("offline");
    } catch {
      setBootError("无法连接服务端，请检查网络和 API 地址");
      setPhase("offline");
    }
  }, []);

  useEffect(() => {
    void boot();
  }, [boot]);

  useEffect(() => {
    if (phase !== "ready") return;
    let active = true;
    const tick = async () => {
      const { data } = await api.GET("/api/v1/requests", {
        params: { query: { status: "pending" } },
      });
      if (active && data) setPendingCount(data.items.length);
    };
    void tick();
    const timer = setInterval(() => void tick(), 8000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [phase]);

  // Local fee reminders must be re-armed after a reboot or a long time in the
  // background, because the OS can drop scheduled local notifications. The
  // same foreground hook keeps the Expo push token registered.
  useEffect(() => {
    if (phase !== "ready") return;
    configureNotifications();
    void rescheduleActiveReminders();
    void syncPushRegistration();
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "active") {
        void rescheduleActiveReminders();
        void syncPushRegistration();
      }
    });
    return () => sub.remove();
  }, [phase]);

  // Tapping a call notification (including from a killed app) opens the
  // requests tab; a local fee reminder opens the records tab.
  useEffect(() => {
    if (phase !== "ready") return;
    const sub = addNotificationOpenListener((data) => {
      if (isContactPushData(data)) {
        if (typeof data.request_id === "string" && data.request_id) {
          setOpenRequestId(data.request_id);
        }
        setTab("requests");
        return;
      }
      if (data.kind === "parking-fee") setTab("records");
    });
    const tokenSub = addNativePushTokenListener(() => {
      void syncPushRegistration(true);
    });
    return () => {
      sub.remove();
      tokenSub.remove();
    };
  }, [phase]);

  async function createAccount() {
    setSignupBusy(true);
    setSignupError("");
    try {
      const { data, error } = await api.POST("/api/v1/devices", {
        body: {
          device_name:
            Platform.OS === "ios" ? "iPhone" : Platform.OS === "android" ? "Android" : "Web",
        },
      });
      if (error || !data) {
        setSignupError(errorMessage(error));
        return;
      }
      setApiToken(data.token);
      await storage.setToken(data.token);
      await storage.setRecovery(data.recovery_code);
      setRecovery(data.recovery_code);
      setMe(data.user);
      setPhase("ready");
      setShowRecovery(true);
    } catch {
      setSignupError("无法连接服务端，请确认 API 地址可访问");
    } finally {
      setSignupBusy(false);
    }
  }

  if (phase === "boot") {
    return (
      <SafeAreaView style={styles.safe} edges={["top", "bottom", "left", "right"]}>
        <StatusBar style="auto" />
        <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 16 }}>
          <ActivityIndicator style={{ transform: [{ scale: 1.3 }] }} />
          <Text style={styles.caption}>正在连接 ParkQR…</Text>
        </View>
      </SafeAreaView>
    );
  }

  if (phase === "offline") {
    return (
      <SafeAreaView style={styles.safe} edges={["top", "bottom", "left", "right"]}>
        <StatusBar style="auto" />
        <View style={[styles.scroll, { flex: 1, justifyContent: "center" }]}>
          <Text style={styles.h2}>暂时连不上服务端</Text>
          <Text style={styles.body}>{bootError}</Text>
          <Text style={styles.caption}>
            如果你在手机上调试，请确认 PARKQR 服务监听在电脑的 8080 端口，并设置
            EXPO_PUBLIC_API_BASE_URL 为电脑的局域网地址。
          </Text>
          <PrimaryButton label="重试" onPress={() => void boot()} />
        </View>
      </SafeAreaView>
    );
  }

  if (phase === "welcome") {
    return (
      <SafeAreaView style={styles.safe} edges={["top", "bottom", "left", "right"]}>
        <StatusBar style="auto" />
        <View style={[styles.scroll, { flex: 1, justifyContent: "center" }]}>
          <Text style={styles.brand}>ParkQR</Text>
          <Text style={styles.h1}>让路人扫码找到你</Text>
          <Text style={styles.body}>
            生成一张车内二维码。需要挪车的人扫码呼叫，你在这里回应，双方都不用暴露手机号。
          </Text>
          <Block>
            <Text style={styles.body}>1. 创建账号并添加车辆</Text>
            <Text style={styles.body}>2. 打印二维码放在车里</Text>
            <Text style={styles.body}>3. 收到呼叫后一键回应</Text>
          </Block>
          {signupError ? <ErrorText>{signupError}</ErrorText> : null}
          <PrimaryButton
            label="创建我的账号"
            onPress={() => void createAccount()}
            busy={signupBusy}
          />
          <Text style={styles.caption}>
            首次打开会静默创建账号，不需要手机号或密码。恢复码会在下一步显示。
          </Text>
        </View>
      </SafeAreaView>
    );
  }

  if (showRecovery) {
    return (
      <SafeAreaView style={styles.safe} edges={["top", "bottom", "left", "right"]}>
        <StatusBar style="auto" />
        <View style={[styles.scroll, { flex: 1, justifyContent: "center" }]}>
          <Text style={styles.h2}>你的恢复码</Text>
          <Text style={styles.body}>
            换手机时用它找回车辆。只保存在本机和你的手上，请截图或抄下来。
          </Text>
          <Block>
            <Text style={styles.mono} selectable>
              {recovery}
            </Text>
          </Block>
          <PrimaryButton
            label="我已记下，开始使用"
            onPress={() => {
              setShowRecovery(false);
              void promptEnablePushIfNeeded();
            }}
          />
        </View>
      </SafeAreaView>
    );
  }

  if (!me) {
    return (
      <SafeAreaView style={styles.safe} edges={["top", "bottom", "left", "right"]}>
        <StatusBar style="auto" />
        <View style={[styles.scroll, { flex: 1, justifyContent: "center" }]}>
          <Text style={styles.body}>账号状态异常。</Text>
          <PrimaryButton label="重新连接" onPress={() => void boot()} />
        </View>
      </SafeAreaView>
    );
  }

  const tabs: { key: Tab; label: string }[] = [
    { key: "park", label: "停车" },
    { key: "records", label: "记录" },
    { key: "requests", label: "请求" },
    { key: "me", label: "设置" },
  ];

  return (
    <SafeAreaView style={styles.safe} edges={["top", "left", "right"]}>
      <StatusBar style="auto" />
      <View style={styles.header}>
        <Text style={styles.brand}>ParkQR</Text>
        <Text style={styles.brandSub}>车主端</Text>
      </View>

      <View style={{ flex: 1 }}>
        {tab === "park" ? <ParkScreen /> : null}
        {tab === "records" ? <RecordsScreen /> : null}
        {tab === "requests" ? (
          <RequestsScreen
            openRequestId={openRequestId}
            onOpenRequestConsumed={consumeOpenRequest}
          />
        ) : null}
        {tab === "me" ? (
          <MeScreen me={me} recovery={recovery} onMeChange={setMe} />
        ) : null}
      </View>

      <View style={[styles.tabbar, { paddingBottom: Math.max(insets.bottom, 8) }]}>
        {tabs.map((item) => {
          const active = tab === item.key;
          return (
            <Pressable
              key={item.key}
              style={styles.tab}
              onPress={() => setTab(item.key)}
            >
              <View style={[styles.tabCapsule, active && styles.tabCapsuleActive]}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                  <Text style={active ? styles.tabLabelActive : styles.tabLabel}>
                    {item.label}
                  </Text>
                  {item.key === "requests" && pendingCount > 0 ? (
                    <View style={styles.badge}>
                      <Text style={styles.badgeText}>{pendingCount}</Text>
                    </View>
                  ) : null}
                </View>
              </View>
            </Pressable>
          );
        })}
      </View>
    </SafeAreaView>
  );
}
