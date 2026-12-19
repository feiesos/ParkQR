package backup

import (
	"log/slog"
	"net/http"
	"time"

	"parkqr/internal/identity"
	"parkqr/internal/platform"
)

type Handler struct {
	manager  *Manager
	interval time.Duration
}

func NewHandler(manager *Manager, interval time.Duration) *Handler {
	return &Handler{manager: manager, interval: interval}
}

// Status reports the automatic backup schedule and the files on disk.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if _, ok := identity.UserFrom(r.Context()); !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	items, err := h.manager.List()
	if err != nil {
		slog.Error("list backups", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取备份列表失败")
		return
	}
	payload := map[string]any{
		"enabled":          h.interval > 0,
		"interval_seconds": int64(h.interval / time.Second),
		"keep":             h.manager.Keep(),
		"items":            items,
	}
	// Omit `latest` entirely when there is nothing yet, matching the optional
	// field in the OpenAPI schema.
	if len(items) > 0 {
		payload["latest"] = items[0]
	}
	platform.JSON(w, http.StatusOK, payload)
}

// Create takes a snapshot on demand.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if _, ok := identity.UserFrom(r.Context()); !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	info, err := h.manager.Snapshot(r.Context())
	if err != nil {
		slog.Error("create backup", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "创建备份失败，请稍后再试")
		return
	}
	platform.JSON(w, http.StatusCreated, info)
}
