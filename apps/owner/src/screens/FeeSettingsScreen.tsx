import { useCallback, useEffect, useState } from "react";
import { Alert, ScrollView, Text, View } from "react-native";
import { useTheme } from "../theme";
import {
  Block,
  ErrorText,
  Field,
  PageHeader,
  PrimaryButton,
  SecondaryButton,
  Sheet,
} from "../ui";
import {
  DEFAULT_REMINDER_MINUTES,
  deleteFeeRule,
  describeRule,
  emptyFeeRule,
  formatMoney,
  getDefaultFeeRule,
  getReminderLeadMinutes,
  listFeeRules,
  normalizeRule,
  saveFeeRule,
  setDefaultFeeRule,
  setReminderLeadMinutes,
  type FeeRule,
} from "../fees";
import {
  ensureNotificationPermission,
  notificationPermissionGranted,
  openNotificationSettings,
  rescheduleActiveReminders,
} from "../notifications";

function centsToInput(cents: number): string {
  if (!cents) return "";
  return (cents / 100).toFixed(2).replace(/\.?0+$/, "");
}

function inputToCents(text: string): number {
  const value = Number.parseFloat(text.replace(/[^\d.]/g, ""));
  if (!Number.isFinite(value) || value < 0) return Number.NaN;
  return Math.round(value * 100);
}

export function FeeSettingsScreen({ onBack }: { onBack: () => void }) {
  const { styles } = useTheme();
  const [rules, setRules] = useState<FeeRule[]>([]);
  const [defaultId, setDefaultId] = useState("");
  const [lead, setLead] = useState(String(DEFAULT_REMINDER_MINUTES));
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [granted, setGranted] = useState<boolean | null>(null);

  const [editing, setEditing] = useState<FeeRule | null>(null);
  const [name, setName] = useState("");
  const [freeText, setFreeText] = useState("30");
  const [unitText, setUnitText] = useState("60");
  const [priceText, setPriceText] = useState("6");
  const [capText, setCapText] = useState("");
  const [noteText, setNoteText] = useState("");

  const load = useCallback(async () => {
    const list = await listFeeRules();
    setRules(list);
    // Falls back to the first rule when the saved default was deleted.
    setDefaultId((await getDefaultFeeRule())?.id ?? "");
    setLead(String(await getReminderLeadMinutes()));
    setGranted(await notificationPermissionGranted());
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  function openEditor(rule?: FeeRule) {
    const draft = rule ?? emptyFeeRule();
    setEditing(draft);
    setName(draft.name);
    setFreeText(String(draft.free_minutes));
    setUnitText(String(draft.unit_minutes));
    setPriceText(centsToInput(draft.price_cents));
    setCapText(centsToInput(draft.daily_cap_cents));
    setNoteText(draft.note);
    setError("");
    setNotice("");
  }

  async function saveRule() {
    if (!editing) return;
    if (!name.trim()) {
      setError("给这条费率规则起个名字，例如「万象城 B2」");
      return;
    }
    const free = Number.parseInt(freeText || "0", 10);
    const unit = Number.parseInt(unitText || "0", 10);
    const price = inputToCents(priceText || "0");
    const cap = capText.trim() ? inputToCents(capText) : 0;
    if (!Number.isFinite(free) || free < 0) {
      setError("免费时长要填 0 或正整数");
      return;
    }
    if (!Number.isFinite(unit) || unit < 1) {
      setError("计费单位至少要 1 分钟");
      return;
    }
    if (!Number.isFinite(price)) {
      setError("价格填写不正确");
      return;
    }
    if (!Number.isFinite(cap) || cap < 0) {
      setError("封顶价格填写不正确");
      return;
    }
    const clean = normalizeRule({
      id: editing.id,
      name,
      free_minutes: free,
      unit_minutes: unit,
      price_cents: price,
      daily_cap_cents: cap,
      note: noteText,
    });
    await saveFeeRule(clean);
    setEditing(null);
    setNotice(`已保存「${clean.name}」`);
    await load();
  }

  async function removeRule(rule: FeeRule) {
    Alert.alert("删除这条费率规则？", `「${rule.name}」将从本机删除，已开始的停车记录仍保留快照。`, [
      { text: "取消", style: "cancel" },
      {
        text: "删除",
        style: "destructive",
        onPress: () => {
          void (async () => {
            await deleteFeeRule(rule.id);
            setEditing(null);
            setNotice("已删除");
            await load();
          })();
        },
      },
    ]);
  }

  async function chooseDefault(rule: FeeRule) {
    await setDefaultFeeRule(rule.id);
    setDefaultId(rule.id);
    setNotice(`新的停车会使用「${rule.name}」`);
  }

  async function saveLead() {
    const minutes = Number.parseInt(lead || "0", 10);
    if (!Number.isFinite(minutes) || minutes < 0 || minutes > 120) {
      setError("提前提醒请填 0 到 120 分钟");
      return;
    }
    await setReminderLeadMinutes(minutes);
    await rescheduleActiveReminders();
    setNotice(minutes === 0 ? "已关闭提前提醒，只保留开始计费提醒" : `将在计费前 ${minutes} 分钟提醒`);
    setError("");
    setGranted(await notificationPermissionGranted());
  }

  async function enableNotifications() {
    const ok = await ensureNotificationPermission();
    setGranted(ok);
    if (ok) setNotice("通知已开启，新的停车会自动安排提醒");
    else setNotice("还没有通知权限，可以在系统设置里开启");
  }

  return (
    <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
      <PageHeader title="计费与提醒" onBack={onBack} backLabel="设置" />
      {error ? <ErrorText>{error}</ErrorText> : null}
      {notice ? <Text style={styles.caption}>{notice}</Text> : null}

      <Block>
        <Text style={styles.h2}>到期提醒</Text>
        <Text style={styles.caption}>
          免费时长结束前用手机本地通知提醒你，不需要联网，也不会上传停车时间。
        </Text>
        <Field
          label="提前多少分钟提醒（0 表示只提醒开始计费）"
          value={lead}
          onChangeText={setLead}
          keyboardType="number-pad"
          maxLength={3}
        />
        <SecondaryButton label="保存提醒设置" onPress={() => void saveLead()} />
        <View style={styles.row}>
          <Text style={styles.caption}>
            {granted === null
              ? "正在检查通知权限…"
              : granted
                ? "通知权限已开启"
                : "通知权限未开启"}
          </Text>
          {granted === false ? (
            <Text style={styles.link} onPress={() => void enableNotifications()}>
              去开启
            </Text>
          ) : granted ? (
            <Text style={styles.link} onPress={() => void openNotificationSettings()}>
              系统设置
            </Text>
          ) : null}
        </View>
      </Block>

      <Block>
        <Text style={styles.h2}>费率规则</Text>
        <Text style={styles.caption}>
          规则只保存在本机。开始停车时会把当时生效的规则复制到记录里，之后修改规则不会影响旧记录。
        </Text>

        {rules.length === 0 ? (
          <Text style={styles.body}>还没有费率规则。添加一条后，停车页会显示预估费用。</Text>
        ) : (
          rules.map((rule) => {
            const isDefault = rule.id === defaultId;
            return (
              <View key={rule.id} style={styles.listRow}>
                <View style={styles.row}>
                  <Text style={styles.h2}>{rule.name}</Text>
                  {isDefault ? (
                    <View style={styles.tinyBadge}>
                      <Text style={styles.tinyBadgeText}>默认</Text>
                    </View>
                  ) : null}
                </View>
                <Text style={styles.caption}>{describeRule(rule)}</Text>
                {rule.note ? <Text style={styles.caption}>{rule.note}</Text> : null}
                <View style={styles.row}>
                  <Text style={styles.link} onPress={() => openEditor(rule)}>
                    编辑
                  </Text>
                  <Text style={styles.link} onPress={() => void chooseDefault(rule)}>
                    {isDefault ? "当前默认" : "设为默认"}
                  </Text>
                </View>
              </View>
            );
          })
        )}

        <PrimaryButton label="添加费率规则" onPress={() => openEditor()} />
      </Block>

      <Text style={styles.caption}>
        费用只是估算，最终以停车场收费为准。金额按「分钟数向上取整 × 单价」计算，可设置每 24 小时封顶。
      </Text>

      <Sheet
        visible={editing !== null}
        title={rules.some((rule) => rule.id === editing?.id) ? "编辑费率规则" : "新增费率规则"}
        onClose={() => setEditing(null)}
        footer={
          <View style={{ gap: 12 }}>
            <PrimaryButton label="保存规则" onPress={() => void saveRule()} />
            {editing && rules.some((rule) => rule.id === editing.id) ? (
              <SecondaryButton label="删除这条规则" onPress={() => void removeRule(editing)} />
            ) : null}
          </View>
        }
      >
        <Field
          label="名称"
          value={name}
          onChangeText={setName}
          placeholder="例如：万象城 B2"
          maxLength={60}
        />
        <View style={styles.row}>
          <View style={{ flex: 1 }}>
            <Field
              label="免费时长（分钟）"
              value={freeText}
              onChangeText={setFreeText}
              keyboardType="number-pad"
              maxLength={5}
            />
          </View>
          <View style={{ flex: 1 }}>
            <Field
              label="计费单位（分钟）"
              value={unitText}
              onChangeText={setUnitText}
              keyboardType="number-pad"
              maxLength={4}
            />
          </View>
        </View>
        <View style={styles.row}>
          <View style={{ flex: 1 }}>
            <Field
              label="每个单位价格（元）"
              value={priceText}
              onChangeText={setPriceText}
              keyboardType="decimal-pad"
              maxLength={8}
              placeholder="6"
            />
          </View>
          <View style={{ flex: 1 }}>
            <Field
              label="24 小时封顶（元，可空）"
              value={capText}
              onChangeText={setCapText}
              keyboardType="decimal-pad"
              maxLength={8}
              placeholder="不封顶"
            />
          </View>
        </View>
        <Field
          label="备注（可选）"
          value={noteText}
          onChangeText={setNoteText}
          placeholder="例如：夜间 22:00 后 10 元"
          maxLength={120}
          multiline
        />
        {priceText.trim() ? (
          <Text style={styles.caption}>
            预览：{formatMoney(inputToCents(priceText) || 0)}/{unitText || "?"} 分钟
            {capText.trim() ? ` · 封顶 ${formatMoney(inputToCents(capText) || 0)}/天` : ""}
          </Text>
        ) : null}
      </Sheet>
    </ScrollView>
  );
}
