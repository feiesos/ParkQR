package parking

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"parkqr/internal/identity"
	"parkqr/internal/platform"
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		ID        string   `json:"id"`
		VehicleID string   `json:"vehicle_id"`
		StartedAt int64    `json:"started_at"`
		EndedAt   *int64   `json:"ended_at"`
		FloorNote string   `json:"floor_note"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
		Accuracy  *float64 `json:"accuracy"`
		Fee       *Fee     `json:"fee"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	item, err := h.store.CreateOrUpdate(r.Context(), user.ID, CreateInput{
		ID:        req.ID,
		VehicleID: req.VehicleID,
		StartedAt: req.StartedAt,
		EndedAt:   req.EndedAt,
		FloorNote: req.FloorNote,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		Accuracy:  req.Accuracy,
		Fee:       req.Fee,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "active" && status != "ended" {
		status = ""
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	items, err := h.store.List(r.Context(), user.ID,
		strings.TrimSpace(r.URL.Query().Get("vehicle_id")), status, limit)
	if err != nil {
		slog.Error("list parking sessions", "err", err)
		platform.Fail(w, http.StatusInternalServerError, "internal", "读取停车记录失败")
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	item, err := h.store.Get(r.Context(), user.ID, r.PathValue("sessionId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	var req struct {
		FloorNote *string  `json:"floor_note"`
		Status    *string  `json:"status"`
		StartedAt *int64   `json:"started_at"`
		EndedAt   *int64   `json:"ended_at"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
		Accuracy  *float64 `json:"accuracy"`
		Fee       *Fee     `json:"fee"`
	}
	if err := platform.Decode(w, r, &req); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return
	}
	item, err := h.store.Patch(r.Context(), user.ID, r.PathValue("sessionId"), Patch{
		FloorNote: req.FloorNote,
		Status:    req.Status,
		StartedAt: req.StartedAt,
		EndedAt:   req.EndedAt,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		Accuracy:  req.Accuracy,
		Fee:       req.Fee,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (h *Handler) AddPhoto(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_photo", "照片上传失败，请选择小于 8MB 的图片")
		return
	}
	file, _, err := r.FormFile("photo")
	if err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_photo", "请选择一张照片")
		return
	}
	defer file.Close()

	data, err := reencodeJPEG(file)
	if err != nil {
		platform.Fail(w, http.StatusBadRequest, "invalid_photo", err.Error())
		return
	}
	photo, err := h.store.AddPhoto(r.Context(), user.ID, r.PathValue("sessionId"), data)
	if err != nil {
		h.fail(w, err)
		return
	}
	platform.JSON(w, http.StatusCreated, photo)
}

func (h *Handler) Photo(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	data, contentType, err := h.store.Photo(r.Context(), user.ID, r.PathValue("photoId"))
	if err != nil {
		h.fail(w, err)
		return
	}
	if contentType == "" {
		contentType = "image/jpeg"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	user, ok := identity.UserFrom(r.Context())
	if !ok {
		platform.Fail(w, http.StatusUnauthorized, "unauthorized", "请先创建账号")
		return
	}
	if err := h.store.DeletePhoto(r.Context(), user.ID, r.PathValue("photoId")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reencodeJPEG decodes the upload and writes a fresh JPEG. This strips EXIF
// (including GPS metadata) and normalises whatever camera format arrived.
func reencodeJPEG(file io.Reader) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, errors.New("无法识别的图片格式，请选择 JPG 或 PNG 照片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPhotoPixels {
		return nil, errors.New("图片尺寸过大，请重新拍摄")
	}
	seeker, ok := file.(io.Seeker)
	if !ok {
		return nil, errors.New("无法读取图片")
	}
	if _, err := seeker.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(file)
	if err != nil {
		return nil, errors.New("无法读取图片")
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	if buf.Len() > maxPhotoBytes {
		return nil, errors.New("照片压缩后仍然过大，请选择更小的图片")
	}
	return buf.Bytes(), nil
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		platform.Fail(w, http.StatusNotFound, "not_found", "停车记录不存在")
	case errors.Is(err, ErrForbidden):
		platform.Fail(w, http.StatusForbidden, "forbidden", err.Error())
	default:
		slog.Error("parking handler", "err", err)
		platform.Fail(w, http.StatusBadRequest, "invalid", err.Error())
	}
}
