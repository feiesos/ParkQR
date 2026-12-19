import { useState } from "react";
import { ScrollView, Text, View } from "react-native";
import type { components } from "@parkqr/api";
import { useTheme } from "../theme";
import { Block, SettingRow } from "../ui";
import { VehiclesScreen } from "./VehiclesScreen";
import { ProfileScreen } from "./ProfileScreen";
import { FeeSettingsScreen } from "./FeeSettingsScreen";
import { NotificationsScreen } from "./NotificationsScreen";
import { BackupScreen } from "./BackupScreen";
import { AboutScreen, AutomationScreen } from "./MiscScreens";

type User = components["schemas"]["User"];
type Route =
  | "home"
  | "vehicles"
  | "fees"
  | "automation"
  | "profile"
  | "notifications"
  | "backup"
  | "about";

export function MeScreen({
  me,
  recovery,
  onMeChange,
}: {
  me: User;
  recovery: string;
  onMeChange: (user: User) => void;
}) {
  const { styles } = useTheme();
  const [route, setRoute] = useState<Route>("home");

  if (route === "vehicles") return <VehiclesScreen onBack={() => setRoute("home")} />;
  if (route === "fees") return <FeeSettingsScreen onBack={() => setRoute("home")} />;
  if (route === "automation") {
    return <AutomationScreen onBack={() => setRoute("home")} />;
  }
  if (route === "profile") {
    return (
      <ProfileScreen
        me={me}
        recovery={recovery}
        onMeChange={onMeChange}
        onBack={() => setRoute("home")}
      />
    );
  }
  if (route === "notifications") {
    return <NotificationsScreen onBack={() => setRoute("home")} />;
  }
  if (route === "backup") return <BackupScreen onBack={() => setRoute("home")} />;
  if (route === "about") return <AboutScreen onBack={() => setRoute("home")} />;

  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <Text style={styles.h1}>设置</Text>
      <Text style={styles.caption}>
        {me.nickname} · 本机账号
      </Text>

      <Block>
        <SettingRow
          label="车辆与二维码"
          hint="打印车内二维码、离车留言、电话兜底"
          onPress={() => setRoute("vehicles")}
        />
        <SettingRow
          label="计费与提醒"
          hint="费率规则、免费时长结束前提醒"
          onPress={() => setRoute("fees")}
        />
        <SettingRow
          label="自动化"
          hint="蓝牙触发与轨迹：M3 规划中"
          onPress={() => setRoute("automation")}
        />
      </Block>

      <Block>
        <SettingRow
          label="账号与通知"
          hint="昵称、挪车推送、恢复码"
          onPress={() => setRoute("profile")}
        />
        <SettingRow
          label="通知记录"
          hint="服务端最近发过哪些呼叫通知"
          onPress={() => setRoute("notifications")}
        />
        <SettingRow
          label="数据与备份"
          hint="服务端数据库快照与保留份数"
          onPress={() => setRoute("backup")}
        />
      </Block>

      <Block>
        <SettingRow
          label="关于 ParkQR"
          hint="版本、隐私与设计原则"
          onPress={() => setRoute("about")}
        />
      </Block>

      <View style={{ height: 8 }} />
      <Text style={styles.caption}>
        停车记录与费率规则先保存在本机，联网后同步给同一辆车的成员。
      </Text>
    </ScrollView>
  );
}
