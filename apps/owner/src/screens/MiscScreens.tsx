import { ScrollView, Text } from "react-native";
import Constants from "expo-constants";
import { useTheme } from "../theme";
import { Block, PageHeader, SettingRow } from "../ui";

export function AutomationScreen({ onBack }: { onBack: () => void }) {
  const { styles } = useTheme();
  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <PageHeader title="自动化" onBack={onBack} backLabel="设置" />
      <Block>
        <Text style={styles.h2}>M3 规划中</Text>
        <Text style={styles.caption}>
          这一页是 M3 的入口占位。自动化功能默认关闭，等真机验证通过后再逐步开放。
        </Text>
        <SettingRow label="蓝牙断开自动记录" hint="连接车机蓝牙，断开时开始停车" value="规划中" />
        <SettingRow label="停车轨迹" hint="最多 5 分钟或 500 米，仅存手机" value="规划中" />
        <SettingRow label="权限与通知自检" hint="启动时检查定位、蓝牙、通知状态" value="规划中" />
      </Block>
      <Text style={styles.caption}>
        在自动化完成前，停车、计费和提醒都可以手动完成。
      </Text>
    </ScrollView>
  );
}

export function AboutScreen({ onBack }: { onBack: () => void }) {
  const { styles } = useTheme();
  const version = Constants.expoConfig?.version ?? "0.1.0";
  return (
    <ScrollView contentContainerStyle={styles.scroll}>
      <PageHeader title="关于 ParkQR" onBack={onBack} backLabel="设置" />
      <Block>
        <Text style={styles.h1}>ParkQR</Text>
        <Text style={styles.caption}>版本 {version} · M4 计费与提醒</Text>
        <Text style={styles.body}>
          停车时记下位置，离车时让路人联系得到我但看不到手机号，取车时找得到车、算得清费用。
        </Text>
      </Block>
      <Block>
        <Text style={styles.h2}>设计原则</Text>
        <Text style={styles.body}>· 呼叫和停车各自可用，只共享车辆信息</Text>
        <Text style={styles.body}>· 记录先写本机，联网后同步</Text>
        <Text style={styles.body}>· 电话兜底默认关闭，必须主动授权</Text>
        <Text style={styles.body}>· 费率规则和提醒都留在手机上</Text>
        <Text style={styles.body}>· 新功能默认关闭，配置都有默认值</Text>
      </Block>
      <Text style={styles.caption}>
        M3 自动化（蓝牙触发、轨迹、自检）尚未实现，已预留入口。M5 多人邀请、聊天与 iOS 在后续加入。
      </Text>
    </ScrollView>
  );
}
