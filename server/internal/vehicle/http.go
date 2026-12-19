package vehicle

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"parkqr/internal/identity"
	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

type detailResponse struct {
	Vehicle Vehicle       `json:"vehicle"`
	QRCodes []qrcode.Code `json:"qrcodes"`
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	items, err := h.store.ListForUser(r.Context(), user.ID)
	if err != nil {
		slog.Error("list vehicles", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取车辆失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Plate        string `json:"plate"`
		LeaveMessage string `json:"leave_message"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	v, _, err := h.store.Create(r.Context(), user.ID, req.Plate, req.LeaveMessage)
	if err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	codes, err := h.store.CodeList(r.Context(), user.ID, v.ID)
	if err != nil {
		slog.Error("list codes", "err", err)
	}
	platform.JSON(w, http.StatusCreated, detailResponse{Vehicle: v, QRCodes: codes})
}

func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	h.detail(w, r)
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	vehicleID := r.PathValue("vehicleId")
	v, err := h.store.GetForUser(r.Context(), user.ID, vehicleID)
	if errors.Is(err, ErrNotFound) {
		platform.Fail(w, http.StatusNotFound, "not_found", "车辆不存在")
		return
	}
	if err != nil {
		slog.Error("get vehicle", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取车辆失败")
		return
	}
	codes, err := h.store.CodeList(r.Context(), user.ID, vehicleID)
	if err != nil {
		slog.Error("list codes", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取短码失败")
		return
	}
	platform.JSON(w, http.StatusOK, detailResponse{Vehicle: v, QRCodes: codes})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Plate        *string `json:"plate"`
		LeaveMessage *string `json:"leave_message"`
		CallEnabled  *bool   `json:"call_enabled"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	v, err := h.store.Update(r.Context(), user.ID, r.PathValue("vehicleId"),
		req.Plate, req.LeaveMessage, req.CallEnabled)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.writeDetail(w, r, v)
}

func (h *Handler) SetPhoneFallback(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Enabled     bool    `json:"enabled"`
		Phone       *string `json:"phone"`
		WaitSeconds *int    `json:"wait_seconds"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	v, err := h.store.SetPhoneFallback(r.Context(), user.ID, r.PathValue("vehicleId"),
		req.Enabled, req.Phone, req.WaitSeconds)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, v)
}

func (h *Handler) ListCodes(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	items, err := h.store.CodeList(r.Context(), user.ID, r.PathValue("vehicleId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) CreateCode(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	c, err := h.store.CreateCode(r.Context(), user.ID, r.PathValue("vehicleId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusCreated, c)
}

func (h *Handler) RotateCode(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	c, err := h.store.RotateCode(r.Context(), user.ID, r.PathValue("vehicleId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusCreated, c)
}

func (h *Handler) SetCodeStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	c, err := h.store.SetCodeStatus(r.Context(), user.ID, r.PathValue("vehicleId"),
		strings.TrimSpace(r.PathValue("code")), req.Status)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, c)
}

func (h *Handler) writeDetail(w http.ResponseWriter, r *http.Request, v Vehicle) {
	user, _ := identity.UserFrom(r.Context())
	codes, err := h.store.CodeList(r.Context(), user.ID, v.ID)
	if err != nil {
		slog.Error("list codes", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取短码失败")
		return
	}
	platform.JSON(w, http.StatusOK, detailResponse{Vehicle: v, QRCodes: codes})
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		platform.Fail(w, http.StatusNotFound, "not_found", "车辆不存在")
	case errors.Is(err, ErrForbidden):
		platform.Fail(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, qrcode.ErrNotFound):
		platform.Fail(w, http.StatusNotFound, "not_found", "短码不存在")
	default:
		slog.Error("vehicle handler", "err", err)
		platform.Fail(w, http.StatusBadRequest, "invalid", err.Error())
	}
}
