package contact

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"parkqr/internal/platform"
)

const (
	defaultLocationTTL = 900 // 15 minutes
	minLocationTTL     = 60
	maxLocationTTL     = 3600
	maxLocationNote    = 80
)

// Location is one party's shared position inside a contact request. The
// visitor never sees internal user ids, only which side shared it.
type Location struct {
	Party     string   `json:"party"`
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Accuracy  *float64 `json:"accuracy,omitempty"`
	Note      string   `json:"note"`
	CreatedAt int64    `json:"created_at"`
	UpdatedAt int64    `json:"updated_at"`
	ExpiresAt int64    `json:"expires_at"`
}

func clampTTL(ttl int64) int64 {
	switch {
	case ttl <= 0:
		return defaultLocationTTL
	case ttl < minLocationTTL:
		return minLocationTTL
	case ttl > maxLocationTTL:
		return maxLocationTTL
	default:
		return ttl
	}
}

func validateLocation(lat, lng float64, accuracy *float64) error {
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return errors.New("位置坐标不合法")
	}
	if accuracy != nil && (*accuracy < 0 || *accuracy > 100000) {
		return errors.New("定位精度不合法")
	}
	return nil
}

func (s *Service) locations(ctx context.Context, requestID string, now int64) ([]Location, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT party, latitude, longitude, accuracy, note, created_at, updated_at, expires_at
		FROM location_share
		WHERE request_id = ? AND revoked_at IS NULL AND expires_at > ?
		ORDER BY updated_at DESC`, requestID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Location{}
	for rows.Next() {
		var (
			loc Location
			acc sql.NullFloat64
		)
		if err := rows.Scan(&loc.Party, &loc.Latitude, &loc.Longitude, &acc, &loc.Note,
			&loc.CreatedAt, &loc.UpdatedAt, &loc.ExpiresAt); err != nil {
			return nil, err
		}
		if acc.Valid {
			v := acc.Float64
			loc.Accuracy = &v
		}
		out = append(out, loc)
	}
	return out, rows.Err()
}

func (s *Service) upsertLocation(ctx context.Context, requestID, party, userID string,
	lat, lng float64, accuracy *float64, note string, ttl int64) error {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return err
	}
	if r.Status == "closed" {
		return ErrClosed
	}
	if err := validateLocation(lat, lng, accuracy); err != nil {
		return err
	}
	if !s.limiter.Allow("loc:"+requestID+":"+party, 30, 10*time.Minute) {
		return ErrRateLimited
	}
	now := time.Now().Unix()
	note = strings.TrimSpace(note)
	if len([]rune(note)) > maxLocationNote {
		note = string([]rune(note)[:maxLocationNote])
	}
	expires := now + clampTTL(ttl)

	// Upsert keeps one live position per party. Sharing again after a revoke
	// clears revoked_at and extends the expiry.
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO location_share(
			id, request_id, party, user_id, latitude, longitude, accuracy, note,
			expires_at, revoked_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)
		ON CONFLICT(request_id, party) DO UPDATE SET
			user_id = excluded.user_id,
			latitude = excluded.latitude,
			longitude = excluded.longitude,
			accuracy = excluded.accuracy,
			note = excluded.note,
			expires_at = excluded.expires_at,
			revoked_at = NULL,
			updated_at = excluded.updated_at`,
		platform.NewID("loc"), requestID, party, userID, lat, lng, accuracy, note,
		expires, now, now)
	return err
}

func (s *Service) revokeLocation(ctx context.Context, requestID, party string) error {
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx, `
		UPDATE location_share SET revoked_at = ?, updated_at = ?
		WHERE request_id = ? AND party = ? AND revoked_at IS NULL`,
		now, now, requestID, party); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE contact_request SET updated_at = ? WHERE id = ?`, now, requestID)
	return err
}

func (s *Service) markLocationRequest(ctx context.Context, requestID, party string) error {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return err
	}
	if r.Status == "closed" {
		return ErrClosed
	}
	if !s.limiter.Allow("locreq:"+requestID+":"+party, 10, 10*time.Minute) {
		return ErrRateLimited
	}
	column := "visitor_location_requested_at"
	if party == "owner" {
		column = "owner_location_requested_at"
	}
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx,
		`UPDATE contact_request SET `+column+` = ?, updated_at = ? WHERE id = ?`,
		now, now, requestID)
	return err
}

// Visitor-facing location endpoints.

func (s *Service) VisitorShareLocation(ctx context.Context, requestID, token string,
	lat, lng float64, accuracy *float64, note string, ttl int64) (PublicRequest, error) {
	r, err := s.verifyVisitor(ctx, requestID, token)
	if err != nil {
		return PublicRequest{}, err
	}
	if err := s.upsertLocation(ctx, r.ID, "visitor", "", lat, lng, accuracy, note, ttl); err != nil {
		return PublicRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.PublicStatus(ctx, requestID, token)
}

func (s *Service) VisitorRevokeLocation(ctx context.Context, requestID, token string) (PublicRequest, error) {
	r, err := s.verifyVisitor(ctx, requestID, token)
	if err != nil {
		return PublicRequest{}, err
	}
	if err := s.revokeLocation(ctx, r.ID, "visitor"); err != nil {
		return PublicRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.PublicStatus(ctx, requestID, token)
}

// VisitorRequestOwnerLocation asks the owner to share their position.
func (s *Service) VisitorRequestOwnerLocation(ctx context.Context, requestID, token string) (PublicRequest, error) {
	r, err := s.verifyVisitor(ctx, requestID, token)
	if err != nil {
		return PublicRequest{}, err
	}
	if err := s.markLocationRequest(ctx, r.ID, "visitor"); err != nil {
		return PublicRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.PublicStatus(ctx, requestID, token)
}

// Owner-facing location endpoints.

func (s *Service) OwnerShareLocation(ctx context.Context, userID, requestID string,
	lat, lng float64, accuracy *float64, note string, ttl int64) (OwnerRequest, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}
	if err := s.upsertLocation(ctx, r.ID, "owner", userID, lat, lng, accuracy, note, ttl); err != nil {
		return OwnerRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.OwnerGet(ctx, userID, requestID)
}

func (s *Service) OwnerRevokeLocation(ctx context.Context, userID, requestID string) (OwnerRequest, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}
	if err := s.revokeLocation(ctx, r.ID, "owner"); err != nil {
		return OwnerRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.OwnerGet(ctx, userID, requestID)
}

// OwnerRequestVisitorLocation asks the visitor to share their position.
func (s *Service) OwnerRequestVisitorLocation(ctx context.Context, userID, requestID string) (OwnerRequest, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}
	if err := s.markLocationRequest(ctx, r.ID, "owner"); err != nil {
		return OwnerRequest{}, err
	}
	s.publishStatus(ctx, r.ID)
	return s.OwnerGet(ctx, userID, requestID)
}

func nullIntPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}
