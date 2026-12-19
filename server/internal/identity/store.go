package identity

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

const recoveryAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789"

type User struct {
	ID        string `json:"id"`
	Nickname  string `json:"nickname"`
	CreatedAt int64  `json:"created_at"`
}

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Signup silently creates a user plus a device and returns the only copy of the
// device token and recovery code.
func (s *Store) Signup(ctx context.Context, deviceName string) (User, string, string, error) {
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		deviceName = "手机"
	}
	if len([]rune(deviceName)) > 60 {
		deviceName = string([]rune(deviceName)[:60])
	}

	now := time.Now().Unix()
	userID := platform.NewID("usr")
	user := User{
		ID:        userID,
		Nickname:  "车主" + userID[len(userID)-4:],
		CreatedAt: now,
	}

	token := "pqt_" + platform.RandomToken(32)
	recovery := recoveryCode()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, "", "", err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user(id, nickname, recovery_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		user.ID, user.Nickname, platform.HashToken(recovery), now, now); err != nil {
		return User{}, "", "", err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO device(id, user_id, name, token_hash, created_at, last_seen_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		platform.NewID("dev"), user.ID, deviceName, platform.HashToken(token), now, now); err != nil {
		return User{}, "", "", err
	}
	if err := tx.Commit(); err != nil {
		return User{}, "", "", err
	}
	return user, token, recovery, nil
}

func recoveryCode() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	var b strings.Builder
	for i, v := range buf {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(recoveryAlphabet[int(v)%len(recoveryAlphabet)])
	}
	return b.String()
}

func (s *Store) Authenticate(ctx context.Context, token string) (User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return User{}, errors.New("缺少设备令牌")
	}
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.nickname, u.created_at
		FROM device d JOIN user u ON u.id = d.user_id
		WHERE d.token_hash = ?`, platform.HashToken(token)).
		Scan(&u.ID, &u.Nickname, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errors.New("设备令牌无效")
	}
	if err != nil {
		return User{}, err
	}
	// Best effort last-seen update; never fail a request because of it.
	_, _ = s.db.ExecContext(ctx, `UPDATE device SET last_seen_at = ? WHERE token_hash = ?`,
		time.Now().Unix(), platform.HashToken(token))
	return u, nil
}

func (s *Store) Me(ctx context.Context, userID string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, nickname, created_at FROM user WHERE id = ?`, userID).
		Scan(&u.ID, &u.Nickname, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, sql.ErrNoRows
	}
	return u, err
}

func (s *Store) UpdateMe(ctx context.Context, userID string, nickname *string) (User, error) {
	sets := []string{}
	args := []any{}
	if nickname != nil {
		n := strings.TrimSpace(*nickname)
		if n == "" {
			return User{}, fmt.Errorf("昵称不能为空")
		}
		if len([]rune(n)) > 40 {
			n = string([]rune(n)[:40])
		}
		sets = append(sets, "nickname = ?")
		args = append(args, n)
	}
	if len(sets) > 0 {
		sets = append(sets, "updated_at = ?")
		args = append(args, time.Now().Unix())
		args = append(args, userID)
		if _, err := s.db.ExecContext(ctx,
			`UPDATE user SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return User{}, err
		}
	}
	return s.Me(ctx, userID)
}
