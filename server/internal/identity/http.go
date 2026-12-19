package identity

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"parkqr/internal/platform"
)

type ctxKey struct{}

// Handler exposes identity endpoints.
type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

func (h *Handler) Signup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceName string `json:"device_name"`
	}
	if r.ContentLength > 0 {
		if err := platform.Decode(w, r, &req); err != nil {
			platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
			return
		}
	}
	user, token, recovery, err := h.store.Signup(r.Context(), req.DeviceName)
	if err != nil {
		slog.Error("signup", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "创建账号失败")
		return
	}
	platform.JSON(w, http.StatusCreated, map[string]any{
		"token":         token,
		"recovery_code": recovery,
		"user":          user,
	})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	fresh, err := h.store.Me(r.Context(), user.ID)
	if err != nil {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "账号不存在")
		return
	}
	platform.JSON(w, http.StatusOK, fresh)
}

func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Nickname *string `json:"nickname"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	updated, err := h.store.UpdateMe(r.Context(), user.ID, req.Nickname)
	if err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	platform.JSON(w, http.StatusOK, updated)
}

func (h *Handler) RegisterPushToken(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Token    string `json:"token"`
		Platform string `json:"platform"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	platformName, err := h.store.RegisterPushToken(r.Context(), user.ID, req.Token, req.Platform)
	if err != nil {
		if errors.Is(err, ErrInvalidPushToken) || errors.Is(err, ErrInvalidPushSource) {
			platform.Fail(w, http.StatusBadRequest, "invalid_push_token", err.Error())
			return
		}
		slog.Error("register push token", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "保存推送令牌失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{
		"registered": true,
		"platform":   platformName,
	})
}

func (h *Handler) DeletePushToken(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	if _, err := h.store.DeletePushToken(r.Context(), user.ID, req.Token); err != nil {
		if errors.Is(err, ErrInvalidPushToken) {
			platform.Fail(w, http.StatusBadRequest, "invalid_push_token", err.Error())
			return
		}
		slog.Error("delete push token", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "移除推送令牌失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{
		"registered": false,
		"platform":   "",
	})
}

// RequireAuth resolves a bearer token and stores the user in the request
// context. It is the only authentication mechanism for the owner API.
func (s *Store) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(strings.ToLower(header), "bearer ") {
			token = strings.TrimSpace(header[7:])
		}
		if token == "" {
			platform.Fail(w, http.StatusUnauthorized, "unauthorized", "缺少设备令牌")
			return
		}
		user, err := s.Authenticate(r.Context(), token)
		if err != nil {
			platform.Fail(w, http.StatusUnauthorized, "unauthorized", err.Error())
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	}
}

func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}
