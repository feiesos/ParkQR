import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import type { components } from "@parkqr/api";
import { amapMarkerUrl, coordinateLines } from "@parkqr/geo";
import {
  api,
  apiBaseUrl,
  codeFromLocation,
  errorMessage,
  requestStorageKey,
} from "./api";

type PublicCodeInfo = components["schemas"]["PublicCodeInfo"];
type PublicRequest = components["schemas"]["PublicRequest"];
type LocationShare = components["schemas"]["LocationShare"];
type SavedRequest = { id: string; token: string };

function mapLink(location: LocationShare): string {
  return amapMarkerUrl(location.latitude, location.longitude, "ParkQR位置");
}

function sharedAgo(updatedAt: number): string {
  const minutes = Math.max(0, Math.round((Date.now() / 1000 - updatedAt) / 60));
  if (minutes < 1) return "刚刚更新";
  if (minutes < 60) return `${minutes} 分钟前更新`;
  return `${Math.floor(minutes / 60)} 小时前更新`;
}

function clock(total: number): string {
  const seconds = Math.max(0, Math.round(total));
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

function politeDuration(total: number): string {
  const seconds = Math.max(0, Math.round(total));
  if (seconds < 60) return `${seconds} 秒`;
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return s === 0 ? `${m} 分钟` : `${m} 分 ${s} 秒`;
}

export function App() {
  const code = useMemo(codeFromLocation, []);
  const [booting, setBooting] = useState(true);
  const [fatal, setFatal] = useState("");
  const [info, setInfo] = useState<PublicCodeInfo | null>(null);
  const [request, setRequest] = useState<SavedRequest | null>(null);
  const [status, setStatus] = useState<PublicRequest | null>(null);
  const [statusAt, setStatusAt] = useState(Date.now());
  const [tick, setTick] = useState(Date.now());

  const [reason, setReason] = useState("");
  const [message, setMessage] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [nudging, setNudging] = useState(false);
  const [locating, setLocating] = useState(false);
  const [actionError, setActionError] = useState("");
  const [locationError, setLocationError] = useState("");

  const applyStatus = useCallback((next: PublicRequest) => {
    setStatus(next);
    setStatusAt(Date.now());
    setTick(Date.now());
  }, []);

  const fetchStatus = useCallback(async (target: SavedRequest): Promise<PublicRequest | null> => {
    const { data, error } = await api.GET("/api/public/v1/requests/{requestId}", {
      params: { path: { requestId: target.id }, query: { token: target.token } },
    });
    if (error || !data) return null;
    return data;
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      if (!code) {
        setFatal("短码无效。请重新扫描二维码，或确认链接是否完整。");
        setBooting(false);
        return;
      }
      const { data, error } = await api.GET("/api/public/v1/codes/{code}", {
        params: { path: { code } },
      });
      if (cancelled) return;
      if (error || !data) {
        setFatal(errorMessage(error));
        setBooting(false);
        return;
      }
      setInfo(data);

      const raw = sessionStorage.getItem(requestStorageKey(code));
      if (raw) {
        try {
          const saved = JSON.parse(raw) as SavedRequest;
          const restored = await fetchStatus(saved);
          if (cancelled) return;
          if (restored) {
            setRequest(saved);
            applyStatus(restored);
          } else {
            sessionStorage.removeItem(requestStorageKey(code));
          }
        } catch {
          sessionStorage.removeItem(requestStorageKey(code));
        }
      }
      if (!cancelled) setBooting(false);
    })();
    return () => {
      cancelled = true;
    };
  }, [code, fetchStatus, applyStatus]);

  // SSE gives instant updates; polling is a quiet fallback for flaky mobile
  // networks and proxies that buffer event streams.
  useEffect(() => {
    if (!request) return;
    const url = `${apiBaseUrl}/api/public/v1/requests/${encodeURIComponent(request.id)}/events?token=${encodeURIComponent(request.token)}`;
    const source = new EventSource(url);
    source.addEventListener("status", (event) => {
      try {
        const parsed = JSON.parse((event as MessageEvent).data) as PublicRequest;
        applyStatus(parsed);
      } catch {
        // Ignore malformed events; the next poll will recover.
      }
    });
    return () => source.close();
  }, [request, applyStatus]);

  useEffect(() => {
    if (!request) return;
    const timer = setInterval(async () => {
      const next = await fetchStatus(request);
      if (next) applyStatus(next);
    }, 10000);
    return () => clearInterval(timer);
  }, [request, fetchStatus, applyStatus]);

  useEffect(() => {
    if (!status || status.status !== "pending") return;
    const timer = setInterval(() => setTick(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [status]);

  const elapsed = Math.max(0, Math.floor((tick - statusAt) / 1000));
  const waiting = status ? status.waiting_seconds + elapsed : 0;
  const cooldown = status ? Math.max(0, status.nudge_cooldown_seconds - elapsed) : 0;
  const revealIn =
    status?.phone_reveal_at != null
      ? Math.max(0, status.phone_reveal_at - status.server_time - elapsed)
      : 0;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!reason) {
      setActionError("请选择呼叫原因");
      return;
    }
    setSubmitting(true);
    setActionError("");
    const { data, error } = await api.POST("/api/public/v1/codes/{code}/requests", {
      params: { path: { code } },
      body: { reason, message: message.trim() },
    });
    setSubmitting(false);
    if (error || !data) {
      setActionError(errorMessage(error));
      return;
    }
    const saved: SavedRequest = { id: data.request_id, token: data.token };
    sessionStorage.setItem(requestStorageKey(code), JSON.stringify(saved));
    setRequest(saved);
    const next = await fetchStatus(saved);
    if (next) applyStatus(next);
  }

  function resetRequest() {
    sessionStorage.removeItem(requestStorageKey(code));
    setRequest(null);
    setStatus(null);
    setReason("");
    setMessage("");
    setActionError("");
    setLocationError("");
  }

  async function nudge() {
    if (!request || !status) return;
    setNudging(true);
    setActionError("");
    const { error } = await api.POST("/api/public/v1/requests/{requestId}/nudge", {
      params: { path: { requestId: request.id }, query: { token: request.token } },
    });
    if (error) setActionError(errorMessage(error));
    const next = await fetchStatus(request);
    if (next) applyStatus(next);
    setNudging(false);
  }

  function browserPosition(): Promise<{ latitude: number; longitude: number; accuracy?: number }> {
    return new Promise((resolve, reject) => {
      if (!("geolocation" in navigator)) {
        reject(new Error("当前浏览器不支持定位"));
        return;
      }

      // Laptop/desktop browsers frequently answer with a Wi-Fi or network fix
      // that can be hundreds of metres off even when it claims ~150 m
      // accuracy. Collect several samples for a few seconds and keep the best
      // one instead of accepting the first (possibly cached) fix.
      const GOOD_ACCURACY_M = 35;
      const ACCEPTABLE_ACCURACY_M = 120;
      let best: { latitude: number; longitude: number; accuracy?: number } | null = null;
      let watchId: number | null = null;
      let finished = false;
      let overallTimer: ReturnType<typeof setTimeout> | undefined;
      let settleTimer: ReturnType<typeof setTimeout> | undefined;

      const accuracyOf = (fix: { accuracy?: number }) => fix.accuracy ?? Number.POSITIVE_INFINITY;
      const isAcceptable = (fix: { accuracy?: number }) =>
        fix.accuracy == null || fix.accuracy <= ACCEPTABLE_ACCURACY_M;

      const finish = (action: () => void) => {
        if (finished) return;
        finished = true;
        if (overallTimer) clearTimeout(overallTimer);
        if (settleTimer) clearTimeout(settleTimer);
        if (watchId != null) navigator.geolocation.clearWatch(watchId);
        action();
      };

      const finishWithBest = () => {
        if (best && isAcceptable(best)) {
          finish(() => resolve(best!));
          return;
        }
        if (best) {
          finish(() =>
            reject(
              new Error(
                `定位精度不足（约 ${Math.round(best!.accuracy ?? 0)} 米），可能是 Wi‑Fi 或电脑定位。请到窗边或室外，或改用手机浏览器再试`,
              ),
            ),
          );
          return;
        }
        finish(() => reject(new Error("定位失败，请到信号好一点的地方再试")));
      };

      const consider = (position: GeolocationPosition) => {
        const fix = {
          latitude: position.coords.latitude,
          longitude: position.coords.longitude,
          accuracy: position.coords.accuracy,
        };
        if (!best || accuracyOf(fix) < accuracyOf(best)) best = fix;
        if (isAcceptable(fix) && accuracyOf(fix) <= GOOD_ACCURACY_M) {
          finish(() => resolve(fix));
          return;
        }
        if (!settleTimer) {
          // Good enough after a short settling window; if the first fix is
          // still coarse we keep waiting until the overall timeout.
          settleTimer = setTimeout(() => {
            if (best && isAcceptable(best)) finishWithBest();
          }, 4000);
        }
      };

      overallTimer = setTimeout(finishWithBest, 12000);

      try {
        watchId = navigator.geolocation.watchPosition(
          consider,
          (err) => {
            if (err.code === err.PERMISSION_DENIED) {
              finish(() =>
                reject(new Error("没有定位权限，请在浏览器设置里允许定位")),
              );
              return;
            }
            if (err.code === err.POSITION_UNAVAILABLE && !best) {
              finish(() =>
                reject(new Error("定位失败，请到信号好一点的地方再试")),
              );
              return;
            }
            if (err.code === err.TIMEOUT) finishWithBest();
          },
          { enableHighAccuracy: true, timeout: 12000, maximumAge: 0 },
        );
      } catch {
        finish(() => reject(new Error("当前浏览器不支持定位")));
      }
    });
  }

  async function shareLocation() {
    if (!request) return;
    setLocating(true);
    setLocationError("");
    try {
      const position = await browserPosition();
      const { data, error } = await api.POST(
        "/api/public/v1/requests/{requestId}/location",
        {
          params: { path: { requestId: request.id }, query: { token: request.token } },
          body: {
            latitude: position.latitude,
            longitude: position.longitude,
            accuracy: position.accuracy,
            note: "",
            ttl_seconds: 900,
          },
        },
      );
      if (error || !data) {
        setLocationError(errorMessage(error));
        return;
      }
      applyStatus(data);
    } catch (err) {
      setLocationError(err instanceof Error ? err.message : "定位失败");
    } finally {
      setLocating(false);
    }
  }

  async function stopSharingLocation() {
    if (!request) return;
    setLocating(true);
    setLocationError("");
    const { data, error } = await api.DELETE(
      "/api/public/v1/requests/{requestId}/location",
      { params: { path: { requestId: request.id }, query: { token: request.token } } },
    );
    setLocating(false);
    if (error || !data) {
      setLocationError(errorMessage(error));
      return;
    }
    applyStatus(data);
  }

  async function askOwnerLocation() {
    if (!request) return;
    setLocating(true);
    setLocationError("");
    const { data, error } = await api.POST(
      "/api/public/v1/requests/{requestId}/location-request",
      { params: { path: { requestId: request.id }, query: { token: request.token } } },
    );
    setLocating(false);
    if (error || !data) {
      setLocationError(errorMessage(error));
      return;
    }
    applyStatus(data);
  }

  if (booting) {
    return (
      <div className="shell">
        <Header />
        <main className="page">
          <p className="note">正在打开…</p>
        </main>
      </div>
    );
  }

  if (fatal || !info) {
    return (
      <div className="shell">
        <Header />
        <main className="page">
          <section className="stack">
            <h1 className="title">暂时无法呼叫</h1>
            <p className="note">{fatal || "短码不可用，请重新扫码。"}</p>
          </section>
        </main>
      </div>
    );
  }

  return (
    <div className="shell">
      <Header />
      <main className="page">
        {status ? (
          <StatusPanel
            status={status}
            waiting={waiting}
            cooldown={cooldown}
            revealIn={revealIn}
            nudging={nudging}
            actionError={actionError}
            locating={locating}
            locationError={locationError}
            onNudge={nudge}
            onShareLocation={shareLocation}
            onStopShareLocation={stopSharingLocation}
            onAskOwnerLocation={askOwnerLocation}
            onReset={resetRequest}
          />
        ) : (
          <form className="stack" onSubmit={submit}>
            <section className="plate-block">
              <p className="eyebrow">这辆车的车主</p>
              <h1 className="plate">{info.masked_plate}</h1>
              {info.leave_message && <p className="leave">{info.leave_message}</p>}
            </section>

            <section className="stack-sm">
              <p className="label">发生了什么？</p>
              <div className="chips">
                {info.reasons.map((item) => (
                  <button
                    key={item}
                    type="button"
                    className={`chip${reason === item ? " selected" : ""}`}
                    onClick={() => {
                      setReason(item);
                      setActionError("");
                    }}
                  >
                    {item}
                  </button>
                ))}
              </div>
            </section>

            <label className="field">
              <span className="label">留言（可选）</span>
              <textarea
                value={message}
                maxLength={200}
                rows={3}
                placeholder="例如：车挡住了出口，麻烦尽快来一下"
                onChange={(event) => setMessage(event.target.value)}
              />
            </label>

            {actionError && <p className="error">{actionError}</p>}

            <button className="primary" type="submit" disabled={submitting}>
              {submitting ? "正在呼叫…" : "呼叫车主"}
            </button>
            <p className="note">系统只会转达呼叫原因和留言，不会保留任何隐私信息。</p>
          </form>
        )}
      </main>
    </div>
  );
}

function Header() {
  return (
    <header className="brand">
      <span className="brand-mark">ParkQR</span>
      <span className="brand-sub">联系车主</span>
    </header>
  );
}

function StatusPanel({
  status,
  waiting,
  cooldown,
  revealIn,
  nudging,
  actionError,
  locating,
  locationError,
  onNudge,
  onShareLocation,
  onStopShareLocation,
  onAskOwnerLocation,
  onReset,
}: {
  status: PublicRequest;
  waiting: number;
  cooldown: number;
  revealIn: number;
  nudging: boolean;
  actionError: string;
  locating: boolean;
  locationError: string;
  onNudge: () => void;
  onShareLocation: () => void;
  onStopShareLocation: () => void;
  onAskOwnerLocation: () => void;
  onReset: () => void;
}) {
  const pending = status.status === "pending";
  const closed = status.status === "closed";
  const myShare = status.locations.find((item) => item.party === "visitor");
  const ownerShare = status.locations.find((item) => item.party === "owner");
  const title =
    status.status === "replied"
      ? "车主已回应"
      : status.status === "closed"
        ? "请求已关闭"
        : "已通知车主";

  return (
    <section className="stack">
      <div className="status-head">
        <p className="eyebrow">{pending ? "等待车主回应" : "请求状态"}</p>
        <h1 className="title">{title}</h1>
        {pending && <p className="timer">{clock(waiting)}</p>}
      </div>

      <div className="card">
        <div className="row">
          <span>车牌</span>
          <strong>{status.masked_plate}</strong>
        </div>
        <div className="row">
          <span>原因</span>
          <strong>{status.reason}</strong>
        </div>
        {status.message && (
          <div className="row">
            <span>你的留言</span>
            <span>{status.message}</span>
          </div>
        )}
        {status.nudge_count > 0 && (
          <p className="note">已催促 {status.nudge_count} 次</p>
        )}
      </div>

      {status.messages.length > 0 && (
        <div className="card stack-sm">
          <p className="label">对话</p>
          {status.messages.map((item) => (
            <div key={item.id} className={`bubble ${item.sender}`}>
              <span className="bubble-meta">
                {item.sender === "owner" ? "车主" : "系统"}
              </span>
              <p>{item.content}</p>
            </div>
          ))}
        </div>
      )}

      {!closed && (
        <div className="card stack-sm">
          <p className="label">位置共享</p>

          {ownerShare ? (
            <div className="share-row">
              <div>
                <span className="bubble-meta">车主的位置</span>
                <p className="share-coords">
                  {coordinateLines(ownerShare.latitude, ownerShare.longitude, ownerShare.accuracy)[0]}
                </p>
                <p className="note">
                  {coordinateLines(ownerShare.latitude, ownerShare.longitude, ownerShare.accuracy)[1]}
                </p>
                {ownerShare.note && <p className="note">“{ownerShare.note}”</p>}
                <p className="note">{sharedAgo(ownerShare.updated_at)}</p>
              </div>
              <a className="secondary small" href={mapLink(ownerShare)} target="_blank" rel="noreferrer">
                看地图
              </a>
            </div>
          ) : (
            <div className="share-row">
              <div>
                <span className="bubble-meta">车主的位置</span>
                <p className="note">
                  {status.visitor_requested_at
                    ? "已请求车主分享位置，等车主回应。"
                    : "车主还没有共享位置。"}
                </p>
              </div>
              <button
                className="secondary small"
                type="button"
                onClick={onAskOwnerLocation}
                disabled={locating}
              >
                {status.visitor_requested_at ? "再请求一次" : "请求共享"}
              </button>
            </div>
          )}

          <div className="share-row">
            <div>
              <span className="bubble-meta">你的位置</span>
              {myShare ? (
                <>
                  <p className="share-coords">
                    {coordinateLines(myShare.latitude, myShare.longitude, myShare.accuracy)[0]}
                  </p>
                  <p className="note">
                    {coordinateLines(myShare.latitude, myShare.longitude, myShare.accuracy)[1]}
                  </p>
                  <p className="note">{sharedAgo(myShare.updated_at)}</p>
                </>
              ) : (
                <p className="note">
                  {status.owner_requested_at
                    ? "车主请求你共享位置，方便找到彼此。"
                    : "共享位置可以帮助车主更快找到你。"}
                </p>
              )}
            </div>
            {myShare ? (
              <button
                className="secondary small"
                type="button"
                onClick={onStopShareLocation}
                disabled={locating}
              >
                停止共享
              </button>
            ) : (
              <button
                className="secondary small"
                type="button"
                onClick={onShareLocation}
                disabled={locating}
              >
                {locating ? "定位中…" : "共享位置"}
              </button>
            )}
          </div>

          {locationError && <p className="error">{locationError}</p>}
          <p className="note">
            位置只在本次请求内可见，默认 15 分钟后自动失效；车主关闭请求后立即失效。
          </p>
        </div>
      )}

      {status.phone && (
        <a className="primary" href={`tel:${status.phone}`}>
          拨打车主电话 {status.phone}
        </a>
      )}

      {pending && !status.phone && (
        <section className="stack-sm">
          {status.phone_reveal_at != null && (
            <p className="note">
              车主已授权电话兜底，约 {politeDuration(revealIn)} 后显示预留电话。
            </p>
          )}
          <button
            className="secondary"
            type="button"
            onClick={onNudge}
            disabled={nudging || !status.can_nudge || cooldown > 0}
          >
            {nudging
              ? "正在催促…"
              : cooldown > 0
                ? `${cooldown} 秒后可再次催促`
                : status.nudge_count >= 3
                  ? "已催促 3 次"
                  : "再催一下"}
          </button>
          {actionError && <p className="error">{actionError}</p>}
          <p className="note">
            催促有冷却时间和次数上限；车主回应后，页面会自动更新。
          </p>
        </section>
      )}

      {!pending && (
        <section className="stack-sm">
          <p className="note">
            {status.status === "replied"
              ? "车主已在系统中回应，请查看上方对话。"
              : "本次呼叫已结束。如果仍然需要帮助，可以重新发起一次呼叫。"}
          </p>
          {status.status === "closed" && (
            <button className="secondary" type="button" onClick={onReset}>
              重新发起呼叫
            </button>
          )}
        </section>
      )}
    </section>
  );
}
