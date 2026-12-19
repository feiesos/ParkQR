// Fee rules live on the phone. The server only ever sees the snapshot that was
// copied into a parking session, so a family member opening the record later
// sees the same estimate even if the rule was edited or deleted afterwards.
import AsyncStorage from "@react-native-async-storage/async-storage";

export type FeeRule = {
  id: string;
  name: string;
  free_minutes: number;
  unit_minutes: number;
  price_cents: number;
  /** 0 means no daily cap. */
  daily_cap_cents: number;
  note: string;
};

/** JSON shape synced to the server and stored on a session. */
export type FeeSnapshot = {
  name: string;
  free_minutes: number;
  unit_minutes: number;
  price_cents: number;
  daily_cap_cents?: number;
  note?: string;
};

const RULES_KEY = "parkqr.fee.rules.v1";
const DEFAULT_KEY = "parkqr.fee.default.v1";
const REMINDER_KEY = "parkqr.fee.reminder.v1";

export const DEFAULT_REMINDER_MINUTES = 5;

export function newFeeRuleId(): string {
  const rand = Math.random().toString(36).slice(2, 8);
  return `fee_${Date.now().toString(36)}_${rand}`;
}

export function emptyFeeRule(): FeeRule {
  return {
    id: newFeeRuleId(),
    name: "",
    free_minutes: 30,
    unit_minutes: 60,
    price_cents: 600,
    daily_cap_cents: 0,
    note: "",
  };
}

export async function listFeeRules(): Promise<FeeRule[]> {
  const raw = await AsyncStorage.getItem(RULES_KEY);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as FeeRule[];
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

async function writeRules(rules: FeeRule[]): Promise<void> {
  await AsyncStorage.setItem(RULES_KEY, JSON.stringify(rules));
}

export async function saveFeeRule(rule: FeeRule): Promise<FeeRule> {
  const clean = normalizeRule(rule);
  const rules = await listFeeRules();
  const index = rules.findIndex((item) => item.id === clean.id);
  if (index >= 0) rules[index] = clean;
  else rules.unshift(clean);
  await writeRules(rules);
  const current = await getDefaultFeeRuleId();
  if (!current) await setDefaultFeeRule(clean.id);
  return clean;
}

export async function deleteFeeRule(id: string): Promise<void> {
  const rules = (await listFeeRules()).filter((item) => item.id !== id);
  await writeRules(rules);
  const current = await getDefaultFeeRuleId();
  if (current === id) await setDefaultFeeRule(rules[0]?.id ?? "");
}

export async function getDefaultFeeRuleId(): Promise<string> {
  return (await AsyncStorage.getItem(DEFAULT_KEY)) ?? "";
}

export async function setDefaultFeeRule(id: string): Promise<void> {
  if (!id) {
    await AsyncStorage.removeItem(DEFAULT_KEY);
    return;
  }
  await AsyncStorage.setItem(DEFAULT_KEY, id);
}

/** The rule that new sessions snapshot; falls back to the first rule. */
export async function getDefaultFeeRule(): Promise<FeeRule | null> {
  const rules = await listFeeRules();
  if (rules.length === 0) return null;
  const id = await getDefaultFeeRuleId();
  return rules.find((item) => item.id === id) ?? rules[0];
}

export async function getReminderLeadMinutes(): Promise<number> {
  const raw = await AsyncStorage.getItem(REMINDER_KEY);
  const value = raw ? Number.parseInt(raw, 10) : NaN;
  if (!Number.isFinite(value) || value < 0 || value > 120) {
    return DEFAULT_REMINDER_MINUTES;
  }
  return value;
}

export async function setReminderLeadMinutes(minutes: number): Promise<void> {
  const clamped = Math.min(120, Math.max(0, Math.round(minutes)));
  await AsyncStorage.setItem(REMINDER_KEY, String(clamped));
}

export function normalizeRule(rule: FeeRule): FeeRule {
  return {
    id: rule.id || newFeeRuleId(),
    name: rule.name.trim().slice(0, 60) || "未命名规则",
    free_minutes: clampInt(rule.free_minutes, 0, 7 * 24 * 60),
    unit_minutes: clampInt(rule.unit_minutes, 1, 24 * 60),
    price_cents: clampInt(rule.price_cents, 0, 1_000_000),
    daily_cap_cents: clampInt(rule.daily_cap_cents, 0, 10_000_000),
    note: rule.note.trim().slice(0, 120),
  };
}

export function ruleToSnapshot(rule: FeeRule): FeeSnapshot {
  const snapshot: FeeSnapshot = {
    name: rule.name,
    free_minutes: rule.free_minutes,
    unit_minutes: rule.unit_minutes,
    price_cents: rule.price_cents,
  };
  if (rule.daily_cap_cents > 0) snapshot.daily_cap_cents = rule.daily_cap_cents;
  if (rule.note) snapshot.note = rule.note;
  return snapshot;
}

function clampInt(value: number, min: number, max: number): number {
  const n = Number.isFinite(value) ? Math.round(value) : min;
  return Math.min(max, Math.max(min, n));
}

/**
 * Estimates the fee for a session. Free minutes are subtracted first, then each
 * started billing unit is charged. A daily cap is applied per 24-hour window
 * measured from the parking start, so a long stay cannot exceed
 * `daily_cap_cents` per day.
 */
export function calculateFee(fee: FeeSnapshot | null | undefined, elapsedSeconds: number): number {
  if (!fee) return 0;
  const elapsed = Math.max(0, Math.floor(elapsedSeconds));
  const free = Math.max(0, fee.free_minutes) * 60;
  if (elapsed <= free) return 0;

  const unit = Math.max(1, fee.unit_minutes) * 60;
  const price = Math.max(0, fee.price_cents);
  const cap = Math.max(0, fee.daily_cap_cents ?? 0);
  const day = 24 * 60 * 60;

  if (cap === 0) {
    const units = Math.ceil((elapsed - free) / unit);
    return units * price;
  }

  let total = 0;
  for (let start = 0; start < elapsed; start += day) {
    const windowEnd = Math.min(elapsed, start + day);
    const billStart = Math.max(start, free);
    if (windowEnd <= billStart) continue;
    const units = Math.ceil((windowEnd - billStart) / unit);
    total += Math.min(units * price, cap);
  }
  return total;
}

/** Seconds until the free window ends; negative when it already has. */
export function secondsUntilCharge(fee: FeeSnapshot | null | undefined, startedAt: number): number {
  if (!fee || fee.free_minutes <= 0) return 0;
  const chargeAt = startedAt + fee.free_minutes * 60;
  return chargeAt - Math.floor(Date.now() / 1000);
}

/** "¥6", "¥6.5", "¥6.05" — cents stay exact and small change reads naturally. */
export function formatMoney(cents: number): string {
  const value = Math.max(0, Math.round(cents)) / 100;
  const text = value.toFixed(2).replace(/\.?0+$/, "");
  return `¥${text || "0"}`;
}

/** Short human summary of a rule, e.g. "免费 30 分 · ¥6/小时 · 封顶 ¥40". */
export function describeRule(fee: FeeSnapshot | FeeRule): string {
  const parts: string[] = [];
  parts.push(fee.free_minutes > 0 ? `免费 ${fee.free_minutes} 分` : "无免费时长");
  const unit =
    fee.unit_minutes === 60
      ? "小时"
      : fee.unit_minutes === 1
        ? "分钟"
        : `${fee.unit_minutes} 分钟`;
  parts.push(`${formatMoney(fee.price_cents)}/${unit}`);
  const cap = fee.daily_cap_cents ?? 0;
  if (cap > 0) parts.push(`封顶 ${formatMoney(cap)}/天`);
  return parts.join(" · ");
}
