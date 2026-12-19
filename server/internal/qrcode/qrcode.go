// Package qrcode owns short-code generation, normalization, resolution and
// public URL construction. It intentionally knows nothing about rate limits or
// notifications: those belong to the contact package.
package qrcode

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"parkqr/internal/platform"
)

// Alphabet omits I, O, 0 and 1 to avoid ambiguous characters.
const Alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// Length is the short-code length. 10 characters from a 32-symbol alphabet
// give roughly 2^50 combinations, which is the size the plan settled on.
const Length = 10

var (
	ErrNotFound = errors.New("短码不存在")
	ErrDisabled = errors.New("短码已停用")
)

type Code struct {
	Code      string `json:"code"`
	URL       string `json:"url"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

// Info is the minimal vehicle view the visitor entry point needs.
type Info struct {
	Code                 string
	VehicleID            string
	Plate                string
	LeaveMessage         string
	CallEnabled          bool
	PhoneFallbackEnabled bool
	PhoneFallbackWait    int64
}

type Store struct {
	db      *sql.DB
	baseURL string
}

func NewStore(db *sql.DB, publicBaseURL string) *Store {
	return &Store{db: db, baseURL: strings.TrimRight(publicBaseURL, "/")}
}

// Generate returns a cryptographically random code from Alphabet.
func Generate() (string, error) {
	buf := make([]byte, Length)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, Length)
	for i, b := range buf {
		out[i] = Alphabet[int(b)%len(Alphabet)]
	}
	return string(out), nil
}

// Normalize cleans user input: trims, uppercases and validates the format.
// It also accepts a pasted /p/<code> path or full URL and extracts the code.
func Normalize(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if i := strings.Index(s, "/p/"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != Length {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(Alphabet, rune(s[i])) {
			return "", false
		}
	}
	return s, true
}

// URL builds the public scan URL for a code.
func (s *Store) URL(code string) string {
	return s.baseURL + "/p/" + code
}

func (s *Store) CreateForVehicle(ctx context.Context, vehicleID string) (Code, error) {
	code, err := s.insertWithRetry(ctx, s.db, vehicleID)
	if err != nil {
		return Code{}, err
	}
	return Code{Code: code, URL: s.URL(code), Status: "active", CreatedAt: time.Now().Unix()}, nil
}

func (s *Store) CreateTx(ctx context.Context, tx *sql.Tx, vehicleID string) (string, error) {
	return s.insertWithRetry(ctx, tx, vehicleID)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Store) insertWithRetry(ctx context.Context, db execer, vehicleID string) (string, error) {
	now := time.Now().Unix()
	var lastErr error
	for i := 0; i < 6; i++ {
		code, err := Generate()
		if err != nil {
			return "", err
		}
		_, err = db.ExecContext(ctx,
			`INSERT INTO qr_code(id, code, vehicle_id, status, created_at, updated_at)
			 VALUES (?, ?, ?, 'active', ?, ?)`,
			platform.NewID("qr"), code, vehicleID, now, now)
		if err == nil {
			return code, nil
		}
		lastErr = err
		if !isUniqueViolation(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("生成短码失败: %w", lastErr)
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed: unique")
}

func (s *Store) Resolve(ctx context.Context, rawCode string) (Info, error) {
	code, ok := Normalize(rawCode)
	if !ok {
		return Info{}, ErrNotFound
	}
	var (
		info    Info
		status  string
		call    int
		phoneOn int
		wait    int64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT q.code, q.status, v.id, v.plate, v.leave_message, v.call_enabled,
		       v.phone_fallback_enabled, v.phone_fallback_wait_seconds
		FROM qr_code q
		JOIN vehicle v ON v.id = q.vehicle_id
		WHERE q.code = ?`, code).
		Scan(&info.Code, &status, &info.VehicleID, &info.Plate, &info.LeaveMessage, &call, &phoneOn, &wait)
	if errors.Is(err, sql.ErrNoRows) {
		return Info{}, ErrNotFound
	}
	if err != nil {
		return Info{}, err
	}
	if status != "active" {
		return Info{}, ErrDisabled
	}
	info.CallEnabled = call == 1
	info.PhoneFallbackEnabled = phoneOn == 1
	info.PhoneFallbackWait = wait
	return info, nil
}

func (s *Store) List(ctx context.Context, vehicleID string) ([]Code, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, status, created_at FROM qr_code WHERE vehicle_id = ? ORDER BY created_at DESC`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Code{}
	for rows.Next() {
		var c Code
		if err := rows.Scan(&c.Code, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.URL = s.URL(c.Code)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SetStatus(ctx context.Context, vehicleID, rawCode, status string) (Code, error) {
	code, ok := Normalize(rawCode)
	if !ok {
		return Code{}, ErrNotFound
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE qr_code SET status = ?, updated_at = ? WHERE vehicle_id = ? AND code = ?`,
		status, time.Now().Unix(), vehicleID, code)
	if err != nil {
		return Code{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Code{}, ErrNotFound
	}
	var c Code
	if err := s.db.QueryRowContext(ctx,
		`SELECT code, status, created_at FROM qr_code WHERE vehicle_id = ? AND code = ?`, vehicleID, code).
		Scan(&c.Code, &c.Status, &c.CreatedAt); err != nil {
		return Code{}, err
	}
	c.URL = s.URL(c.Code)
	return c, nil
}

// Rotate disables every active code for the vehicle and inserts a fresh one.
func (s *Store) Rotate(ctx context.Context, vehicleID string) (Code, error) {
	now := time.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Code{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE qr_code SET status = 'disabled', updated_at = ? WHERE vehicle_id = ? AND status = 'active'`,
		now, vehicleID); err != nil {
		return Code{}, err
	}
	code, err := s.CreateTx(ctx, tx, vehicleID)
	if err != nil {
		return Code{}, err
	}
	if err := tx.Commit(); err != nil {
		return Code{}, err
	}
	return Code{Code: code, URL: s.URL(code), Status: "active", CreatedAt: now}, nil
}
