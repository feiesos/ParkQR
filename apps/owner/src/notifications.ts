// expo-notifications setup shared by local fee reminders and remote Expo Push
// call alerts. Fee reminders are scheduled locally; call alerts are sent by the
// Go server through Expo Push and arrive even when the app is swiped away.
import AsyncStorage from "@react-native-async-storage/async-storage";
import * as Notifications from "expo-notifications";
import { Linking, Platform } from "react-native";
import { describeRule, formatMoney, getReminderLeadMinutes } from "./fees";
import { listLocalSessions, type LocalSession } from "./parking";

export const FEE_CHANNEL_ID = "parking-fee";
// Must match notify.ChannelID on the server: remote pushes target this Android
// channel so they get heads-up presentation and sound in the background.
export const ALERT_CHANNEL_ID = "parkqr-alerts";

const CHANNEL_ID = FEE_CHANNEL_ID;
const IDS_KEY = "parkqr.parking.notifications.v1";
const SUPPORTED = Platform.OS !== "web";

type SessionIds = { ready?: string; charge?: string };
type IdMap = Record<string, SessionIds>;

let configured = false;
let permissionAsked = false;
let channelsReady: Promise<void> | null = null;

/** Installs the foreground handler and Android channels once per launch. */
export function configureNotifications(): void {
  if (!SUPPORTED || configured) return;
  configured = true;
  Notifications.setNotificationHandler({
    handleNotification: async () => ({
      shouldShowBanner: true,
      shouldShowList: true,
      shouldPlaySound: true,
      shouldSetBadge: false,
    }),
  });
  void ensureNotificationChannels();
}

/** Creates the Android channels used by local reminders and remote call pushes. */
export function ensureNotificationChannels(): Promise<void> {
  if (!SUPPORTED) return Promise.resolve();
  if (!channelsReady) {
    channelsReady = (async () => {
      if (Platform.OS !== "android") return;
      // Android 13+ needs a channel before the permission prompt can appear.
      await Notifications.setNotificationChannelAsync(ALERT_CHANNEL_ID, {
        name: "挪车呼叫",
        description: "路人扫码呼叫车主的推送通知",
        importance: Notifications.AndroidImportance.MAX,
        vibrationPattern: [0, 250, 250, 250],
        lightColor: "#FFC400",
        sound: "default",
        lockscreenVisibility: Notifications.AndroidNotificationVisibility.PUBLIC,
      }).catch(() => undefined);
      await Notifications.setNotificationChannelAsync(FEE_CHANNEL_ID, {
        name: "停车计费提醒",
        importance: Notifications.AndroidImportance.DEFAULT,
        vibrationPattern: [0, 250, 250, 250],
        lightColor: "#FFC400",
      }).catch(() => undefined);
    })();
  }
  return channelsReady;
}

/**
 * Requests notification permission. Returns false when the user said no or the
 * platform has no notification support. By default we only prompt once per
 * launch so the app never nags on every parking session; explicit pushes from
 * settings pass force=true to ask again when the OS allows it.
 */
export async function ensureNotificationPermission(force = false): Promise<boolean> {
  if (!SUPPORTED) return false;
  configureNotifications();
  try {
    await ensureNotificationChannels();
    const current = await Notifications.getPermissionsAsync();
    if (current.granted) return true;
    if (!current.canAskAgain) return false;
    if (!force && permissionAsked) return false;
    permissionAsked = true;
    const next = await Notifications.requestPermissionsAsync();
    return next.granted;
  } catch {
    return false;
  }
}

/** Current permission state without prompting. False on web/no support. */
export async function notificationPermissionGranted(): Promise<boolean> {
  if (!SUPPORTED) return false;
  configureNotifications();
  try {
    const current = await Notifications.getPermissionsAsync();
    return current.granted;
  } catch {
    return false;
  }
}

export type NotificationPermissionState = {
  granted: boolean;
  canAskAgain: boolean;
  status: "granted" | "denied" | "undetermined" | "unsupported";
};

/** Detailed permission state used by the push notification settings page. */
export async function getNotificationPermissionState(): Promise<NotificationPermissionState> {
  if (!SUPPORTED) {
    return { granted: false, canAskAgain: false, status: "unsupported" };
  }
  configureNotifications();
  try {
    const current = await Notifications.getPermissionsAsync();
    const status = current.granted
      ? "granted"
      : current.status === "denied"
        ? "denied"
        : current.canAskAgain
          ? "undetermined"
          : "denied";
    return { granted: current.granted, canAskAgain: current.canAskAgain, status };
  } catch {
    return { granted: false, canAskAgain: false, status: "denied" };
  }
}

async function readIds(): Promise<IdMap> {
  const raw = await AsyncStorage.getItem(IDS_KEY);
  if (!raw) return {};
  try {
    return JSON.parse(raw) as IdMap;
  } catch {
    return {};
  }
}

async function writeIds(map: IdMap): Promise<void> {
  await AsyncStorage.setItem(IDS_KEY, JSON.stringify(map));
}

async function cancelId(id: string | undefined): Promise<void> {
  if (!id) return;
  try {
    await Notifications.cancelScheduledNotificationAsync(id);
  } catch {
    // Already delivered or pruned; nothing to do.
  }
}

/** Cancels both reminders for a session. Safe to call when none exist. */
export async function cancelFeeReminders(sessionId: string): Promise<void> {
  if (!SUPPORTED) return;
  const map = await readIds();
  const ids = map[sessionId];
  if (!ids) return;
  await cancelId(ids.ready);
  await cancelId(ids.charge);
  delete map[sessionId];
  await writeIds(map);
}

async function scheduleAt(
  identifier: string,
  date: Date,
  title: string,
  body: string,
  sessionId: string,
): Promise<string | null> {
  try {
    return await Notifications.scheduleNotificationAsync({
      identifier,
      content: {
        title,
        body,
        data: { kind: "parking-fee", session_id: sessionId },
      },
      trigger: {
        type: Notifications.SchedulableTriggerInputTypes.DATE,
        date,
        channelId: CHANNEL_ID,
      },
    });
  } catch {
    return null;
  }
}

/**
 * Replaces the reminders for one session. Two notifications are scheduled:
 * one before the free window ends (configurable lead) and one at the exact
 * moment charging starts. Both are skipped when the moment has already passed.
 */
export async function scheduleFeeReminders(session: LocalSession): Promise<void> {
  if (!SUPPORTED) return;
  configureNotifications();
  await cancelFeeReminders(session.id);

  const fee = session.fee;
  if (session.status !== "active" || !fee || fee.free_minutes <= 0) return;
  if (!(await ensureNotificationPermission())) return;

  const lead = await getReminderLeadMinutes();
  const now = Date.now();
  const chargeAt = (session.started_at + fee.free_minutes * 60) * 1000;
  const readyAt = chargeAt - lead * 60 * 1000;
  const minGap = 3_000;
  const ids: SessionIds = {};

  // lead = 0 means the user only wants the "charging started" notice.
  if (lead > 0 && readyAt > now + minGap) {
    const minutes = lead;
    const ready = await scheduleAt(
      `parkqr-fee-ready-${session.id}`,
      new Date(readyAt),
      "免费停车快结束了",
      `${fee.name} 还有约 ${minutes} 分钟开始计费（${describeRule(fee)}）。`,
      session.id,
    );
    if (ready) ids.ready = ready;
  }

  if (chargeAt > now + minGap) {
    const charge = await scheduleAt(
      `parkqr-fee-charge-${session.id}`,
      new Date(chargeAt),
      "开始计费了",
      `${fee.name} 免费时长已结束，之后按 ${formatMoney(fee.price_cents)}/${fee.unit_minutes} 分钟估算。`,
      session.id,
    );
    if (charge) ids.charge = charge;
  }

  if (ids.ready || ids.charge) {
    const map = await readIds();
    map[session.id] = ids;
    await writeIds(map);
  }
}

/** Called on launch: drops stale reminders and re-arms every active session. */
export async function rescheduleActiveReminders(): Promise<void> {
  if (!SUPPORTED) return;
  configureNotifications();
  const sessions = await listLocalSessions();
  const active = sessions.filter((item) => item.status === "active" && item.fee);
  const activeIds = new Set(active.map((item) => item.id));

  const map = await readIds();
  for (const sessionId of Object.keys(map)) {
    if (!activeIds.has(sessionId)) await cancelFeeReminders(sessionId);
  }
  // Launch-time re-arming must not surprise the user with a permission prompt;
  // only starting a session or opening fee settings asks for permission.
  if (!(await notificationPermissionGranted())) return;
  for (const session of active) {
    await scheduleFeeReminders(session);
  }
}

/** Opens the system settings where the user can re-enable notifications. */
export async function openNotificationSettings(): Promise<void> {
  if (!SUPPORTED) return;
  try {
    await Linking.openSettings();
  } catch {
    // Some launchers do not expose an app-settings intent; ignore.
  }
}
