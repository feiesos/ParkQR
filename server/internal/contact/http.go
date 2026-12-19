package contact

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"parkqr/internal/identity"
	"parkqr/internal/notify"
	"parkqr/internal/platform"
)

type Handler struct {
	svc        *Service
	logs       *notify.Dispatcher
	trustProxy bool
}

func NewHandler(svc *Service, logs *notify.Dispatcher, trustProxy bool) *Handler {
	return &Handler{svc: svc, logs: logs, trustProxy: trustProxy}
}

func (h *Handler) PublicCode(w http.ResponseWriter, r *http.Request) {
	info, err := h.svc.CodeInfo(r.Context(), r.PathValue("code"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, info)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	ip := platform.ClientIP(r, h.trustProxy)
	result, err := h.svc.Create(r.Context(), r.PathValue("code"), ip, req.Reason, req.Message)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusCreated, result)
}

func (h *Handler) PublicStatus(w http.ResponseWriter, r *http.Request) {
	token := requestToken(r)
	status, err := h.svc.PublicStatus(r.Context(), r.PathValue("requestId"), token)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, status)
}

func (h *Handler) Nudge(w http.ResponseWriter, r *http.Request) {
	token := requestToken(r)
	result, err := h.svc.Nudge(r.Context(), r.PathValue("requestId"), token)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, result)
}

type locationBody struct {
	Latitude   float64  `json:"latitude"`
	Longitude  float64  `json:"longitude"`
	Accuracy   *float64 `json:"accuracy"`
	Note       string   `json:"note"`
	TTLSeconds int64    `json:"ttl_seconds"`
}

func decodeLocation(w http.ResponseWriter, r *http.Request) (locationBody, bool) {
	var req locationBody
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return locationBody{}, false
	}
	return req, true
}

func (h *Handler) PublicShareLocation(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeLocation(w, r)
	if !ok {
		return
	}
	view, err := h.svc.VisitorShareLocation(r.Context(), r.PathValue("requestId"), requestToken(r),
		req.Latitude, req.Longitude, req.Accuracy, req.Note, req.TTLSeconds)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

func (h *Handler) PublicRevokeLocation(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.VisitorRevokeLocation(r.Context(), r.PathValue("requestId"), requestToken(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

func (h *Handler) PublicRequestLocation(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.VisitorRequestOwnerLocation(r.Context(), r.PathValue("requestId"), requestToken(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

func (h *Handler) OwnerShareLocation(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	req, ok := decodeLocation(w, r)
	if !ok {
		return
	}
	view, err := h.svc.OwnerShareLocation(r.Context(), user.ID, r.PathValue("requestId"),
		req.Latitude, req.Longitude, req.Accuracy, req.Note, req.TTLSeconds)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

func (h *Handler) OwnerRevokeLocation(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	view, err := h.svc.OwnerRevokeLocation(r.Context(), user.ID, r.PathValue("requestId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

func (h *Handler) OwnerRequestLocation(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	view, err := h.svc.OwnerRequestVisitorLocation(r.Context(), user.ID, r.PathValue("requestId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, view)
}

// Events streams visitor-facing status updates over SSE. EventSource cannot
// set headers, so the visitor token travels in the query string.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("requestId")
	token := requestToken(r)
	if _, err := h.svc.verifyVisitor(r.Context(), requestID, token); err != nil {
		h.fail(w, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		platform.Fail(w, http.StatusInternalServerError, "internal", "当前环境不支持实时推送")
		return
	}

	ch, cancel := h.svc.hub.Subscribe(requestID)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)

	if status, err := h.svc.PublicStatus(r.Context(), requestID, token); err == nil {
		if err := writeEvent(w, flusher, Event{Name: "status", Data: status}); err != nil {
			return
		}
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := writeEvent(w, flusher, ev); err != nil {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, ev Event) error {
	body, err := json.Marshal(ev.Data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, body); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func (h *Handler) OwnerList(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "pending" && status != "replied" && status != "closed" {
		status = ""
	}
	items, err := h.svc.OwnerList(r.Context(), user.ID, status)
	if err != nil {
		slog.Error("list requests", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取请求失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) OwnerGet(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	item, err := h.svc.OwnerGet(r.Context(), user.ID, r.PathValue("requestId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) Reply(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	item, err := h.svc.Reply(r.Context(), user.ID, r.PathValue("requestId"), req.Message)
	if err != nil {
		if errors.Is(err, ErrClosed) {
			platform.Fail(w, http.StatusConflict, "closed", err.Error())
			return
		}
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) Close(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	item, err := h.svc.Close(r.Context(), user.ID, r.PathValue("requestId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) Notifications(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	items, err := h.logs.List(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("request_id")))
	if err != nil {
		slog.Error("list notifications", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取通知记录失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func requestToken(r *http.Request) string {
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	return strings.TrimSpace(r.Header.Get("X-Request-Token"))
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrBadToken):
		platform.Fail(w, http.StatusNotFound, "not_found", "请求或短码不存在")
	case errors.Is(err, ErrCallDisabled):
		platform.Fail(w, http.StatusNotFound, "call_disabled", err.Error())
	case errors.Is(err, ErrRateLimited):
		platform.Fail(w, http.StatusTooManyRequests, "rate_limited", "操作太频繁，请稍后再试")
	case errors.Is(err, ErrNudgeCooling):
		platform.Fail(w, http.StatusTooManyRequests, "nudge_cooldown", "催促太频繁，请稍后再试")
	case errors.Is(err, ErrNudgeLimit):
		platform.Fail(w, http.StatusTooManyRequests, "nudge_limit", "已达到催促次数上限")
	case errors.Is(err, ErrNotPending):
		platform.Fail(w, http.StatusConflict, "not_pending", "请求已结束")
	case errors.Is(err, ErrClosed):
		platform.Fail(w, http.StatusConflict, "closed", err.Error())
	case errors.Is(err, ErrInvalidReason):
		platform.Fail(w, http.StatusBadRequest, "invalid_reason", err.Error())
	default:
		slog.Error("contact handler", "err", err)
		platform.Fail(w, http.StatusBadRequest, "invalid", err.Error())
	}
}
