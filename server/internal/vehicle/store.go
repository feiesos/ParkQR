package vehicle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
)

var (
	ErrNotFound  = errors.New("车辆不存在")
	ErrForbidden = errors.New("没有操作权限")
)

type Vehicle struct {
	ID                       string `json:"id"`
	OwnerID                  string `json:"-"`
	Plate                    string `json:"plate"`
	MaskedPlate              string `json:"masked_plate"`
	LeaveMessage             string `json:"leave_message"`
	CallEnabled              bool   `json:"call_enabled"`
	PhoneFallbackEnabled     bool   `json:"phone_fallback_enabled"`
	PhoneMasked              string `json:"phone_masked"`
	PhoneFallbackWaitSeconds int64  `json:"phone_fallback_wait_seconds"`
	Role                     string `json:"role"`
	CreatedAt                int64  `json:"created_at"`
	UpdatedAt                int64  `json:"updated_at"`
}

type Store struct {
	db    *sql.DB
	codes *qrcode.Store
	enc   *platform.Cipher
}

func NewStore(db *sql.DB, codes *qrcode.Store, enc *platform.Cipher) *Store {
	return &Store{db: db, codes: codes, enc: enc}
}

func MaskPlate(plate string) string {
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

func (s *Store) Create(ctx context.Context, userID, plate, leaveMessage string) (Vehicle, string, error) {
	plate = strings.TrimSpace(plate)
	if plate == "" {
		return Vehicle{}, "", errors.New("请填写车牌")
	}
	if len([]rune(plate)) > 20 {
		return Vehicle{}, "", errors.New("车牌太长")
	}
	leaveMessage = strings.TrimSpace(leaveMessage)
	if len([]rune(leaveMessage)) > 120 {
		return Vehicle{}, "", errors.New("留言太长")
	}

	now := time.Now().Unix()
	v := Vehicle{
		ID:                       platform.NewID("veh"),
		OwnerID:                  userID,
		Plate:                    plate,
		MaskedPlate:              MaskPlate(plate),
		LeaveMessage:             leaveMessage,
		CallEnabled:              true,
		PhoneFallbackEnabled:     false,
		PhoneFallbackWaitSeconds: 600,
		Role:                     "owner",
		CreatedAt:                now,
		UpdatedAt:                now,
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Vehicle{}, "", err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO vehicle(id, owner_user_id, plate, leave_message, call_enabled,
			phone_fallback_enabled, phone_fallback_wait_seconds, phone_last4, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, 0, 600, '', ?, ?)`,
		v.ID, userID, plate, leaveMessage, now, now); err != nil {
		return Vehicle{}, "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO vehicle_member(vehicle_id, user_id, role, created_at)
		VALUES (?, ?, 'owner', ?)`, v.ID, userID, now); err != nil {
		return Vehicle{}, "", err
	}
	code, err := s.codes.CreateTx(ctx, tx, v.ID)
	if err != nil {
		return Vehicle{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return Vehicle{}, "", err
	}
	return v, code, nil
}

func (s *Store) ListForUser(ctx context.Context, userID string) ([]Vehicle, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT v.id, v.owner_user_id, v.plate, v.leave_message, v.call_enabled,
		       v.phone_fallback_enabled, COALESCE(v.phone_last4, ''),
		       v.phone_fallback_wait_seconds, m.role, v.created_at, v.updated_at
		FROM vehicle v
		JOIN vehicle_member m ON m.vehicle_id = v.id
		WHERE m.user_id = ?
		ORDER BY v.created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Vehicle{}
	for rows.Next() {
		var (
			v         Vehicle
			call, pho int
			last4     string
		)
		if err := rows.Scan(&v.ID, &v.OwnerID, &v.Plate, &v.LeaveMessage, &call, &pho, &last4,
			&v.PhoneFallbackWaitSeconds, &v.Role, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		v.CallEnabled = call == 1
		v.PhoneFallbackEnabled = pho == 1
		v.PhoneMasked = maskPhone(last4)
		v.MaskedPlate = MaskPlate(v.Plate)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GetForUser(ctx context.Context, userID, vehicleID string) (Vehicle, error) {
	var (
		v         Vehicle
		call, pho int
		last4     string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT v.id, v.owner_user_id, v.plate, v.leave_message, v.call_enabled,
		       v.phone_fallback_enabled, COALESCE(v.phone_last4, ''),
		       v.phone_fallback_wait_seconds, m.role, v.created_at, v.updated_at
		FROM vehicle v
		JOIN vehicle_member m ON m.vehicle_id = v.id
		WHERE v.id = ? AND m.user_id = ?`, vehicleID, userID).
		Scan(&v.ID, &v.OwnerID, &v.Plate, &v.LeaveMessage, &call, &pho, &last4,
			&v.PhoneFallbackWaitSeconds, &v.Role, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Vehicle{}, ErrNotFound
	}
	if err != nil {
		return Vehicle{}, err
	}
	v.CallEnabled = call == 1
	v.PhoneFallbackEnabled = pho == 1
	v.PhoneMasked = maskPhone(last4)
	v.MaskedPlate = MaskPlate(v.Plate)
	return v, nil
}

func (s *Store) Update(ctx context.Context, userID, vehicleID string, plate, leaveMessage *string, callEnabled *bool) (Vehicle, error) {
	v, err := s.GetForUser(ctx, userID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if v.Role != "owner" {
		return Vehicle{}, ErrForbidden
	}

	sets := []string{}
	args := []any{}
	if plate != nil {
		p := strings.TrimSpace(*plate)
		if p == "" {
			return Vehicle{}, errors.New("请填写车牌")
		}
		if len([]rune(p)) > 20 {
			return Vehicle{}, errors.New("车牌太长")
		}
		sets = append(sets, "plate = ?")
		args = append(args, p)
	}
	if leaveMessage != nil {
		m := strings.TrimSpace(*leaveMessage)
		if len([]rune(m)) > 120 {
			return Vehicle{}, errors.New("留言太长")
		}
		sets = append(sets, "leave_message = ?")
		args = append(args, m)
	}
	if callEnabled != nil {
		b := 0
		if *callEnabled {
			b = 1
		}
		sets = append(sets, "call_enabled = ?")
		args = append(args, b)
	}
	if len(sets) > 0 {
		sets = append(sets, "updated_at = ?")
		args = append(args, time.Now().Unix())
		args = append(args, vehicleID)
		if _, err := s.db.ExecContext(ctx,
			`UPDATE vehicle SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return Vehicle{}, err
		}
	}
	return s.GetForUser(ctx, userID, vehicleID)
}

// SetPhoneFallback enables or disables the last-resort phone channel. The
// phone number is encrypted at rest and only ever returned to the visitor
// through contact request eligibility checks.
func (s *Store) SetPhoneFallback(ctx context.Context, userID, vehicleID string, enabled bool, phone *string, waitSeconds *int) (Vehicle, error) {
	v, err := s.GetForUser(ctx, userID, vehicleID)
	if err != nil {
		return Vehicle{}, err
	}
	if v.Role != "owner" {
		return Vehicle{}, ErrForbidden
	}

	wait := v.PhoneFallbackWaitSeconds
	if waitSeconds != nil {
		wait = int64(*waitSeconds)
	}
	if wait < 60 {
		wait = 60
	}
	if wait > 86400 {
		wait = 86400
	}

	phoneEnc := []byte(nil)
	last4 := ""
	if phone != nil {
		p := strings.TrimSpace(*phone)
		if p != "" {
			if err := validatePhone(p); err != nil {
				return Vehicle{}, err
			}
			blob, err := s.enc.Encrypt(p)
			if err != nil {
				return Vehicle{}, err
			}
			phoneEnc = blob
			last4 = phoneLast4(p)
		}
	}
	if enabled && phoneEnc == nil && v.PhoneMasked == "" {
		return Vehicle{}, errors.New("启用电话兜底前请先填写预留电话")
	}

	now := time.Now().Unix()
	if phoneEnc != nil {
		_, err = s.db.ExecContext(ctx, `
			UPDATE vehicle SET phone_fallback_enabled = ?, phone_fallback_wait_seconds = ?,
			       phone_enc = ?, phone_last4 = ?, updated_at = ?
			WHERE id = ?`, boolInt(enabled), wait, phoneEnc, last4, now, vehicleID)
	} else {
		_, err = s.db.ExecContext(ctx, `
			UPDATE vehicle SET phone_fallback_enabled = ?, phone_fallback_wait_seconds = ?, updated_at = ?
			WHERE id = ?`, boolInt(enabled), wait, now, vehicleID)
	}
	if err != nil {
		return Vehicle{}, err
	}
	return s.GetForUser(ctx, userID, vehicleID)
}

func (s *Store) CodeList(ctx context.Context, userID, vehicleID string) ([]qrcode.Code, error) {
	if _, err := s.GetForUser(ctx, userID, vehicleID); err != nil {
		return nil, err
	}
	return s.codes.List(ctx, vehicleID)
}

func (s *Store) CreateCode(ctx context.Context, userID, vehicleID string) (qrcode.Code, error) {
	if _, err := s.GetForUser(ctx, userID, vehicleID); err != nil {
		return qrcode.Code{}, err
	}
	return s.codes.CreateForVehicle(ctx, vehicleID)
}

func (s *Store) RotateCode(ctx context.Context, userID, vehicleID string) (qrcode.Code, error) {
	v, err := s.GetForUser(ctx, userID, vehicleID)
	if err != nil {
		return qrcode.Code{}, err
	}
	if v.Role != "owner" {
		return qrcode.Code{}, ErrForbidden
	}
	return s.codes.Rotate(ctx, vehicleID)
}

func (s *Store) SetCodeStatus(ctx context.Context, userID, vehicleID, code, status string) (qrcode.Code, error) {
	v, err := s.GetForUser(ctx, userID, vehicleID)
	if err != nil {
		return qrcode.Code{}, err
	}
	if v.Role != "owner" {
		return qrcode.Code{}, ErrForbidden
	}
	if status != "active" && status != "disabled" {
		return qrcode.Code{}, fmt.Errorf("短码状态不合法")
	}
	return s.codes.SetStatus(ctx, vehicleID, code, status)
}

func maskPhone(last4 string) string {
	last4 = strings.TrimSpace(last4)
	if last4 == "" {
		return ""
	}
	return "****" + last4
}

func phoneLast4(phone string) string {
	digits := make([]rune, 0, len(phone))
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return string(digits)
	}
	return string(digits[len(digits)-4:])
}

func validatePhone(p string) error {
	count := 0
	for _, r := range p {
		if r >= '0' && r <= '9' {
			count++
			continue
		}
		if r == ' ' || r == '-' || r == '+' {
			continue
		}
		return errors.New("预留电话格式不正确")
	}
	if count < 5 {
		return errors.New("预留电话格式不正确")
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
