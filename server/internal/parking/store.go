// Package parking owns parking sessions, their photos and server-side sync.
// The phone is the source of truth: sessions are created offline with a
// client-generated id and later upserted here through idempotent calls.
package parking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"parkqr/internal/platform"
)

var (
	ErrNotFound  = errors.New("停车记录不存在")
	ErrForbidden = errors.New("没有操作权限")
)

const (
	maxFloorNoteLen     = 120
	maxPhotoBytes       = 8 << 20
	maxPhotoPixels      = 24_000_000
	maxPhotosPerSession = 12

	maxFeeNameLen     = 60
	maxFeeNoteLen     = 120
	maxFreeMinutes    = 7 * 24 * 60
	maxFeeUnitMinutes = 24 * 60
	maxPriceCents     = 1_000_000
	maxDailyCapCents  = 10_000_000
)

// Fee is the snapshot of a phone-side fee rule. The server never computes
// money; it only stores and returns what the phone recorded.
type Fee struct {
	Name          string `json:"name"`
	FreeMinutes   int    `json:"free_minutes"`
	UnitMinutes   int    `json:"unit_minutes"`
	PriceCents    int    `json:"price_cents"`
	DailyCapCents int    `json:"daily_cap_cents,omitempty"`
	Note          string `json:"note,omitempty"`
}

type Session struct {
	ID           string   `json:"id"`
	VehicleID    string   `json:"vehicle_id"`
	UserID       string   `json:"user_id"`
	UserNickname string   `json:"user_nickname"`
	Plate        string   `json:"plate"`
	MaskedPlate  string   `json:"masked_plate"`
	Status       string   `json:"status"`
	StartedAt    int64    `json:"started_at"`
	EndedAt      *int64   `json:"ended_at,omitempty"`
	FloorNote    string   `json:"floor_note"`
	Latitude     *float64 `json:"latitude,omitempty"`
	Longitude    *float64 `json:"longitude,omitempty"`
	Accuracy     *float64 `json:"accuracy,omitempty"`
	Fee          *Fee     `json:"fee,omitempty"`
	CreatedAt    int64    `json:"created_at"`
	UpdatedAt    int64    `json:"updated_at"`
	Photos       []Photo  `json:"photos"`
}

type Photo struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	URL       string `json:"url"`
	CreatedAt int64  `json:"created_at"`
}

type CreateInput struct {
	ID        string
	VehicleID string
	StartedAt int64
	EndedAt   *int64
	FloorNote string
	Latitude  *float64
	Longitude *float64
	Accuracy  *float64
	Fee       *Fee
}

type Patch struct {
	FloorNote *string
	Status    *string
	StartedAt *int64
	EndedAt   *int64
	Latitude  *float64
	Longitude *float64
	Accuracy  *float64
	Fee       *Fee
}

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) member(ctx context.Context, userID, vehicleID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM vehicle_member WHERE vehicle_id = ? AND user_id = ?`,
		vehicleID, userID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func validateSessionID(id string) error {
	id = strings.TrimSpace(id)
	if len(id) < 6 || len(id) > 80 {
		return errors.New("停车记录 ID 不合法")
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_', r == '-':
		default:
			return errors.New("停车记录 ID 不合法")
		}
	}
	return nil
}

func validateCoordinates(lat, lng, accuracy *float64) error {
	if (lat == nil) != (lng == nil) {
		return errors.New("请同时提供经纬度")
	}
	if lat == nil {
		return nil
	}
	if *lat < -90 || *lat > 90 || *lng < -180 || *lng > 180 {
		return errors.New("位置坐标不合法")
	}
	if accuracy != nil && (*accuracy < 0 || *accuracy > 100000) {
		return errors.New("定位精度不合法")
	}
	return nil
}

func normalizeStatus(status string) (string, error) {
	switch strings.TrimSpace(status) {
	case "", "active":
		return "active", nil
	case "ended":
		return "ended", nil
	default:
		return "", errors.New("停车状态不合法")
	}
}

func trimNote(note string) string {
	return trimRunes(strings.TrimSpace(note), maxFloorNoteLen)
}

func trimRunes(s string, max int) string {
	if len([]rune(s)) > max {
		return string([]rune(s)[:max])
	}
	return s
}

// normalizeFee validates and trims a client-provided snapshot. Money is kept in
// integer cents so it survives JSON round-trips exactly.
func normalizeFee(in *Fee) (*Fee, error) {
	if in == nil {
		return nil, nil
	}
	fee := *in
	fee.Name = trimRunes(strings.TrimSpace(fee.Name), maxFeeNameLen)
	if fee.Name == "" {
		return nil, errors.New("请填写计费规则名称")
	}
	if fee.FreeMinutes < 0 || fee.FreeMinutes > maxFreeMinutes {
		return nil, errors.New("免费时长不合法（0 到 10080 分钟）")
	}
	if fee.UnitMinutes < 1 || fee.UnitMinutes > maxFeeUnitMinutes {
		return nil, errors.New("计费单位不合法（1 到 1440 分钟）")
	}
	if fee.PriceCents < 0 || fee.PriceCents > maxPriceCents {
		return nil, errors.New("计费价格不合法")
	}
	if fee.DailyCapCents < 0 || fee.DailyCapCents > maxDailyCapCents {
		return nil, errors.New("封顶价格不合法")
	}
	fee.Note = trimRunes(strings.TrimSpace(fee.Note), maxFeeNoteLen)
	return &fee, nil
}

func encodeFee(f *Fee) (string, error) {
	if f == nil {
		return "", nil
	}
	b, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeFee(raw string) (*Fee, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var fee Fee
	if err := json.Unmarshal([]byte(raw), &fee); err != nil {
		return nil, err
	}
	return &fee, nil
}

// CreateOrUpdate upserts a client-created session. Retries of the same payload
// are harmless, which is what makes offline-first sync safe.
func (s *Store) CreateOrUpdate(ctx context.Context, userID string, in CreateInput) (Session, error) {
	id := strings.TrimSpace(in.ID)
	if err := validateSessionID(id); err != nil {
		return Session{}, err
	}
	if in.VehicleID == "" {
		return Session{}, errors.New("请选择车辆")
	}
	ok, err := s.member(ctx, userID, in.VehicleID)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrNotFound
	}
	if in.StartedAt <= 0 {
		return Session{}, errors.New("停车开始时间不合法")
	}
	if err := validateCoordinates(in.Latitude, in.Longitude, in.Accuracy); err != nil {
		return Session{}, err
	}

	now := time.Now().Unix()
	floorNote := trimNote(in.FloorNote)
	fee, err := normalizeFee(in.Fee)
	if err != nil {
		return Session{}, err
	}
	feeJSON, err := encodeFee(fee)
	if err != nil {
		return Session{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()

	var existingUser, existingStatus string
	var existingEnded sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT user_id, status, ended_at FROM parking_session WHERE id = ?`, id).
		Scan(&existingUser, &existingStatus, &existingEnded)
	switch {
	case err == nil:
		if existingUser != userID {
			return Session{}, ErrNotFound
		}
		// Offline clients may replay an older "active" payload after the
		// session was ended elsewhere. Ended wins, and the earliest end time
		// is kept.
		status := existingStatus
		endedAt := existingEnded
		if in.EndedAt != nil {
			ended := *in.EndedAt
			if ended <= 0 {
				ended = now
			}
			if !endedAt.Valid || ended < endedAt.Int64 {
				endedAt = sql.NullInt64{Int64: ended, Valid: true}
			}
			status = "ended"
		}
		if existingStatus == "ended" {
			status = "ended"
		}
		// An older offline payload may not carry a fee snapshot; keep the one
		// already stored instead of clearing it on replay.
		if _, err := tx.ExecContext(ctx, `
			UPDATE parking_session
			SET floor_note = ?, latitude = ?, longitude = ?, accuracy = ?,
			    fee_json = CASE WHEN ? = '' THEN fee_json ELSE ? END,
			    status = ?, ended_at = ?, updated_at = ?
			WHERE id = ?`,
			floorNote, in.Latitude, in.Longitude, in.Accuracy, feeJSON, feeJSON, status,
			nullInt(endedAt), now, id); err != nil {
			return Session{}, err
		}
	case errors.Is(err, sql.ErrNoRows):
		status := "active"
		var endedAt sql.NullInt64
		if in.EndedAt != nil {
			status = "ended"
			ended := *in.EndedAt
			if ended <= 0 {
				ended = now
			}
			endedAt = sql.NullInt64{Int64: ended, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO parking_session(
				id, vehicle_id, user_id, status, started_at, ended_at, floor_note,
				latitude, longitude, accuracy, fee_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.VehicleID, userID, status, in.StartedAt, nullInt(endedAt), floorNote,
			in.Latitude, in.Longitude, in.Accuracy, feeJSON, now, now); err != nil {
			return Session{}, err
		}
		// A member parking the same car again implicitly ends their previous
		// active session; keep one live record per user and vehicle.
		if status == "active" {
			if _, err := tx.ExecContext(ctx, `
				UPDATE parking_session SET status = 'ended', ended_at = ?, updated_at = ?
				WHERE user_id = ? AND vehicle_id = ? AND status = 'active' AND id <> ?`,
				now, now, userID, in.VehicleID, id); err != nil {
				return Session{}, err
			}
		}
	default:
		return Session{}, err
	}

	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	return s.Get(ctx, userID, id)
}

func (s *Store) Patch(ctx context.Context, userID, sessionID string, p Patch) (Session, error) {
	cur, err := s.Get(ctx, userID, sessionID)
	if err != nil {
		return Session{}, err
	}
	if cur.UserID != userID {
		return Session{}, ErrForbidden
	}

	sets := []string{}
	args := []any{}
	if p.FloorNote != nil {
		sets = append(sets, "floor_note = ?")
		args = append(args, trimNote(*p.FloorNote))
	}
	if p.StartedAt != nil {
		if *p.StartedAt <= 0 {
			return Session{}, errors.New("停车开始时间不合法")
		}
		sets = append(sets, "started_at = ?")
		args = append(args, *p.StartedAt)
	}
	if p.Fee != nil {
		fee, err := normalizeFee(p.Fee)
		if err != nil {
			return Session{}, err
		}
		raw, err := encodeFee(fee)
		if err != nil {
			return Session{}, err
		}
		sets = append(sets, "fee_json = ?")
		args = append(args, raw)
	}
	if p.Latitude != nil || p.Longitude != nil || p.Accuracy != nil {
		lat, lng, acc := cur.Latitude, cur.Longitude, cur.Accuracy
		if p.Latitude != nil {
			lat = p.Latitude
		}
		if p.Longitude != nil {
			lng = p.Longitude
		}
		if p.Accuracy != nil {
			acc = p.Accuracy
		}
		if err := validateCoordinates(lat, lng, acc); err != nil {
			return Session{}, err
		}
		sets = append(sets, "latitude = ?", "longitude = ?", "accuracy = ?")
		args = append(args, lat, lng, acc)
	}
	if p.Status != nil || p.EndedAt != nil {
		status := cur.Status
		if p.Status != nil {
			normalized, err := normalizeStatus(*p.Status)
			if err != nil {
				return Session{}, err
			}
			status = normalized
		}
		// Sending only ended_at is also a request to end the session.
		if p.EndedAt != nil && cur.Status != "ended" {
			status = "ended"
		}
		// Ending is a one-way transition for M2: an offline replay or an
		// accidental "reopen" must not resurrect a finished record.
		if status == "active" && cur.Status == "ended" {
			status = "ended"
		}
		if status == "ended" {
			endedAt := time.Now().Unix()
			if p.EndedAt != nil && *p.EndedAt > 0 {
				endedAt = *p.EndedAt
			}
			// Ending twice is idempotent and keeps the earliest end time.
			if cur.EndedAt != nil && *cur.EndedAt < endedAt {
				endedAt = *cur.EndedAt
			}
			sets = append(sets, "ended_at = ?")
			args = append(args, endedAt)
		}
		sets = append(sets, "status = ?")
		args = append(args, status)
	}
	if len(sets) == 0 {
		return cur, nil
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, time.Now().Unix())
	args = append(args, sessionID)

	if _, err := s.db.ExecContext(ctx,
		`UPDATE parking_session SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return Session{}, err
	}
	return s.Get(ctx, userID, sessionID)
}

func (s *Store) Get(ctx context.Context, userID, sessionID string) (Session, error) {
	row, err := s.getRow(ctx, userID, sessionID)
	if err != nil {
		return Session{}, err
	}
	photos, err := s.photosFor(ctx, []string{row.ID})
	if err != nil {
		return Session{}, err
	}
	row.Photos = photos[row.ID]
	if row.Photos == nil {
		row.Photos = []Photo{}
	}
	return row, nil
}

func (s *Store) getRow(ctx context.Context, userID, sessionID string) (Session, error) {
	var (
		out      Session
		endedAt  sql.NullInt64
		lat, lng sql.NullFloat64
		accuracy sql.NullFloat64
		feeJSON  string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.vehicle_id, p.user_id, u.nickname, v.plate, p.status,
		       p.started_at, p.ended_at, p.floor_note, p.latitude, p.longitude,
		       p.accuracy, p.created_at, p.updated_at, p.fee_json
		FROM parking_session p
		JOIN vehicle v ON v.id = p.vehicle_id
		JOIN user u ON u.id = p.user_id
		JOIN vehicle_member m ON m.vehicle_id = p.vehicle_id AND m.user_id = ?
		WHERE p.id = ?`, userID, sessionID).
		Scan(&out.ID, &out.VehicleID, &out.UserID, &out.UserNickname, &out.Plate, &out.Status,
			&out.StartedAt, &endedAt, &out.FloorNote, &lat, &lng, &accuracy,
			&out.CreatedAt, &out.UpdatedAt, &feeJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	out.MaskedPlate = maskPlate(out.Plate)
	if endedAt.Valid {
		v := endedAt.Int64
		out.EndedAt = &v
	}
	if lat.Valid && lng.Valid {
		la, ln := lat.Float64, lng.Float64
		out.Latitude, out.Longitude = &la, &ln
	}
	if accuracy.Valid {
		v := accuracy.Float64
		out.Accuracy = &v
	}
	fee, err := decodeFee(feeJSON)
	if err != nil {
		return Session{}, err
	}
	out.Fee = fee
	return out, nil
}

func (s *Store) List(ctx context.Context, userID, vehicleID, status string, limit int) ([]Session, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `
		SELECT p.id, p.vehicle_id, p.user_id, u.nickname, v.plate, p.status,
		       p.started_at, p.ended_at, p.floor_note, p.latitude, p.longitude,
		       p.accuracy, p.created_at, p.updated_at, p.fee_json
		FROM parking_session p
		JOIN vehicle v ON v.id = p.vehicle_id
		JOIN user u ON u.id = p.user_id
		JOIN vehicle_member m ON m.vehicle_id = p.vehicle_id
		WHERE m.user_id = ?`
	args := []any{userID}
	if vehicleID != "" {
		query += ` AND p.vehicle_id = ?`
		args = append(args, vehicleID)
	}
	if status != "" {
		query += ` AND p.status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY p.started_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Session{}
	ids := []string{}
	for rows.Next() {
		item, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
		ids = append(ids, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	photos, err := s.photosFor(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Photos = photos[out[i].ID]
		if out[i].Photos == nil {
			out[i].Photos = []Photo{}
		}
	}
	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSession(sc rowScanner) (Session, error) {
	var (
		out      Session
		endedAt  sql.NullInt64
		lat, lng sql.NullFloat64
		accuracy sql.NullFloat64
		feeJSON  string
	)
	if err := sc.Scan(&out.ID, &out.VehicleID, &out.UserID, &out.UserNickname, &out.Plate, &out.Status,
		&out.StartedAt, &endedAt, &out.FloorNote, &lat, &lng, &accuracy,
		&out.CreatedAt, &out.UpdatedAt, &feeJSON); err != nil {
		return Session{}, err
	}
	out.MaskedPlate = maskPlate(out.Plate)
	if endedAt.Valid {
		v := endedAt.Int64
		out.EndedAt = &v
	}
	if lat.Valid && lng.Valid {
		la, ln := lat.Float64, lng.Float64
		out.Latitude, out.Longitude = &la, &ln
	}
	if accuracy.Valid {
		v := accuracy.Float64
		out.Accuracy = &v
	}
	fee, err := decodeFee(feeJSON)
	if err != nil {
		return Session{}, err
	}
	out.Fee = fee
	out.Photos = []Photo{}
	return out, nil
}

func (s *Store) photosFor(ctx context.Context, sessionIDs []string) (map[string][]Photo, error) {
	out := map[string][]Photo{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(sessionIDs)), ",")
	args := make([]any, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, created_at FROM parking_photo
		WHERE session_id IN (`+placeholders+`)
		ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.SessionID, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.URL = "/api/v1/parking/photos/" + p.ID
		out[p.SessionID] = append(out[p.SessionID], p)
	}
	return out, rows.Err()
}

// AddPhoto stores an already validated and re-encoded JPEG.
func (s *Store) AddPhoto(ctx context.Context, userID, sessionID string, data []byte) (Photo, error) {
	if len(data) == 0 || len(data) > maxPhotoBytes {
		return Photo{}, errors.New("照片大小不合法")
	}
	session, err := s.Get(ctx, userID, sessionID)
	if err != nil {
		return Photo{}, err
	}
	if len(session.Photos) >= maxPhotosPerSession {
		return Photo{}, errors.New("每个停车记录最多 12 张照片，可以先删除一些")
	}
	now := time.Now().Unix()
	p := Photo{
		ID:        platform.NewID("pho"),
		SessionID: sessionID,
		CreatedAt: now,
	}
	p.URL = "/api/v1/parking/photos/" + p.ID
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO parking_photo(id, session_id, content_type, data, created_at)
		VALUES (?, ?, 'image/jpeg', ?, ?)`, p.ID, sessionID, data, now); err != nil {
		return Photo{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE parking_session SET updated_at = ? WHERE id = ?`, now, sessionID); err != nil {
		return Photo{}, err
	}
	return p, nil
}

func (s *Store) Photo(ctx context.Context, userID, photoID string) ([]byte, string, error) {
	var data []byte
	var contentType string
	err := s.db.QueryRowContext(ctx, `
		SELECT ph.data, ph.content_type
		FROM parking_photo ph
		JOIN parking_session p ON p.id = ph.session_id
		JOIN vehicle_member m ON m.vehicle_id = p.vehicle_id
		WHERE ph.id = ? AND m.user_id = ?`, photoID, userID).
		Scan(&data, &contentType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return data, contentType, nil
}

func (s *Store) DeletePhoto(ctx context.Context, userID, photoID string) error {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM parking_photo
		WHERE id = ? AND session_id IN (
			SELECT p.id FROM parking_session p
			JOIN vehicle_member m ON m.vehicle_id = p.vehicle_id
			WHERE m.user_id = ?
		)`, photoID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func nullInt(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// maskPlate mirrors vehicle.MaskPlate but avoids importing the vehicle package
// just for a display helper.
func maskPlate(plate string) string {
	r := []rune(strings.TrimSpace(plate))
	switch {
	case len(r) == 0:
		return ""
	case len(r) == 1:
		return "*"
	case len(r) == 2:
		return string(r[0]) + "*"
	case len(r) <= 4:
		return string(r[0]) + "***" + string(r[len(r)-1])
	default:
		return string(r[:2]) + "***" + string(r[len(r)-2:])
	}
}
