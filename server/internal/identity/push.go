package identity

import (
	"context"
	"errors"
	"strings"
	"time"
)

const maxPushTokenLen = 255

var (
	ErrInvalidPushToken  = errors.New("推送令牌格式不正确")
	ErrInvalidPushSource = errors.New("不支持的设备平台")
)

func normalizePushToken(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if t == "" || len(t) > maxPushTokenLen {
		return "", ErrInvalidPushToken
	}
	if !strings.HasPrefix(t, "ExponentPushToken[") && !strings.HasPrefix(t, "ExpoPushToken[") {
		return "", ErrInvalidPushToken
	}
	if !strings.HasSuffix(t, "]") {
		return "", ErrInvalidPushToken
	}
	return t, nil
}

func normalizePushPlatform(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p != "android" && p != "ios" {
		return "", ErrInvalidPushSource
	}
	return p, nil
}

// RegisterPushToken upserts the Expo push token for the current device. A token
// belongs to exactly one user; signing in on another account moves it.
func (s *Store) RegisterPushToken(ctx context.Context, userID, token, platform string) (string, error) {
	normalized, err := normalizePushToken(token)
	if err != nil {
		return "", err
	}
	normalizedPlatform, err := normalizePushPlatform(platform)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO push_token(token, user_id, platform, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(token) DO UPDATE SET
			user_id = excluded.user_id,
			platform = excluded.platform,
			updated_at = excluded.updated_at`,
		normalized, userID, normalizedPlatform, now, now); err != nil {
		return "", err
	}
	return normalizedPlatform, nil
}

// DeletePushToken removes a token owned by the user. Deleting an already
// missing token is a no-op.
func (s *Store) DeletePushToken(ctx context.Context, userID, token string) (bool, error) {
	normalized, err := normalizePushToken(token)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM push_token WHERE token = ? AND user_id = ?`, normalized, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
