// Package contact owns the parking-request lifecycle: creation, visitor
// status, nudges, owner replies, close, notification scheduling and SSE.
package contact

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	"parkqr/internal/job"
	"parkqr/internal/notify"
	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
	"parkqr/internal/vehicle"
)

const (
	maxNudges         = 3
	nudgeCooldown     = 60 // seconds
	escalateAfter     = 180
	maxReasonLen      = 40
	maxVisitorMessage = 200
	maxOwnerReply     = 300
)

var Reasons = []string{
	"挡路需要挪车",
	"车灯未关",
	"车窗未关",
	"疑似剐蹭",
	"其他",
}

var (
	ErrNotFound      = errors.New("请求不存在")
	ErrBadToken      = errors.New("请求令牌无效")
	ErrCallDisabled  = errors.New("该车辆暂未开启呼叫")
	ErrRateLimited   = errors.New("操作太频繁，请稍后再试")
	ErrNotPending    = errors.New("请求已结束")
	ErrNudgeCooling  = errors.New("催促太频繁")
	ErrNudgeLimit    = errors.New("已达到催促次数上限")
	ErrClosed        = errors.New("请求已关闭")
	ErrInvalidReason = errors.New("请选择呼叫原因")
)

type Strategy struct {
	Primary                  []string `json:"primary"`
	Escalate                 []string `json:"escalate"`
	EscalateAfterSeconds     int64    `json:"escalate_after_seconds"`
	PhoneFallbackEnabled     bool     `json:"phone_fallback_enabled"`
	PhoneFallbackWaitSeconds int64    `json:"phone_fallback_wait_seconds"`
}

type Service struct {
	db       *sql.DB
	codes    *qrcode.Store
	notifier notify.Notifier
	enc      *platform.Cipher
	limiter  *Limiter
	hub      *Hub

	blockedIPs   map[string]bool
	blockedCodes map[string]bool
}

func NewService(
	db *sql.DB,
	codes *qrcode.Store,
	notifier notify.Notifier,
	enc *platform.Cipher,
	blockedIPs map[string]bool,
	blockedCodes map[string]bool,
) *Service {
	return &Service{
		db:           db,
		codes:        codes,
		notifier:     notifier,
		enc:          enc,
		limiter:      NewLimiter(),
		hub:          NewHub(),
		blockedIPs:   blockedIPs,
		blockedCodes: blockedCodes,
	}
}

// PublicVehicle is the minimal vehicle view returned to visitors.
type PublicVehicle struct {
	MaskedPlate  string   `json:"masked_plate"`
	LeaveMessage string   `json:"leave_message"`
	Reasons      []string `json:"reasons"`
}

type CodeInfo struct {
	Code string `json:"code"`
	PublicVehicle
}

type CreateResult struct {
	RequestID string        `json:"request_id"`
	Token     string        `json:"token"`
	Status    string        `json:"status"`
	CreatedAt int64         `json:"created_at"`
	Vehicle   PublicVehicle `json:"vehicle"`
}

type Message struct {
	ID        string `json:"id"`
	Sender    string `json:"sender"`
	Content   string `json:"content"`
	CreatedAt int64  `json:"created_at"`
}

type PublicRequest struct {
	ID                   string     `json:"id"`
	Status               string     `json:"status"`
	Reason               string     `json:"reason"`
	Message              string     `json:"message"`
	CreatedAt            int64      `json:"created_at"`
	ServerTime           int64      `json:"server_time"`
	WaitingSeconds       int64      `json:"waiting_seconds"`
	CanNudge             bool       `json:"can_nudge"`
	NudgeCooldownSeconds int64      `json:"nudge_cooldown_seconds"`
	NudgeCount           int        `json:"nudge_count"`
	Phone                string     `json:"phone,omitempty"`
	PhoneRevealAt        *int64     `json:"phone_reveal_at,omitempty"`
	MaskedPlate          string     `json:"masked_plate"`
	Messages             []Message  `json:"messages"`
	Locations            []Location `json:"locations"`
	VisitorRequestedAt   *int64     `json:"visitor_requested_at,omitempty"`
	OwnerRequestedAt     *int64     `json:"owner_requested_at,omitempty"`
}

type OwnerRequest struct {
	ID                 string     `json:"id"`
	VehicleID          string     `json:"vehicle_id"`
	Plate              string     `json:"plate"`
	MaskedPlate        string     `json:"masked_plate"`
	Reason             string     `json:"reason"`
	Message            string     `json:"message"`
	Status             string     `json:"status"`
	NudgeCount         int        `json:"nudge_count"`
	CreatedAt          int64      `json:"created_at"`
	UpdatedAt          int64      `json:"updated_at"`
	RepliedAt          *int64     `json:"replied_at,omitempty"`
	ClosedAt           *int64     `json:"closed_at,omitempty"`
	Messages           []Message  `json:"messages"`
	Locations          []Location `json:"locations"`
	VisitorRequestedAt *int64     `json:"visitor_requested_at,omitempty"`
	OwnerRequestedAt   *int64     `json:"owner_requested_at,omitempty"`
}

type NudgeResult struct {
	RequestID   string `json:"request_id"`
	NudgeCount  int    `json:"nudge_count"`
	NextNudgeAt *int64 `json:"next_nudge_at,omitempty"`
}

type row struct {
	ID                   string
	VehicleID            string
	Code                 string
	Reason               string
	Message              string
	Status               string
	VisitorTokenHash     string
	StrategyJSON         string
	RequesterIP          string
	NudgeCount           int
	LastNudgedAt         sql.NullInt64
	PhoneStageStartedAt  sql.NullInt64
	VisitorRequestedAt   sql.NullInt64
	OwnerRequestedAt     sql.NullInt64
	CreatedAt            int64
	UpdatedAt            int64
	RepliedAt            sql.NullInt64
	ClosedAt             sql.NullInt64
	Plate                string
	LeaveMessage         string
	CallEnabled          bool
	PhoneFallbackEnabled bool
	PhoneFallbackWait    int64
	PhoneEnc             []byte
}

func (r row) strategy() Strategy {
	var s Strategy
	if err := json.Unmarshal([]byte(r.StrategyJSON), &s); err != nil {
		slog.Error("parse strategy", "err", err, "request_id", r.ID)
	}
	return s
}

func (s *Service) CodeInfo(ctx context.Context, rawCode string) (CodeInfo, error) {
	info, err := s.codes.Resolve(ctx, rawCode)
	if err != nil {
		return CodeInfo{}, ErrNotFound
	}
	if !info.CallEnabled {
		return CodeInfo{}, ErrCallDisabled
	}
	return CodeInfo{
		Code: info.Code,
		PublicVehicle: PublicVehicle{
			MaskedPlate:  vehicle.MaskPlate(info.Plate),
			LeaveMessage: info.LeaveMessage,
			Reasons:      Reasons,
		},
	}, nil
}

// Create validates the short code, applies rate limits and writes the request,
// its notification strategy snapshot and all follow-up jobs in one transaction.
func (s *Service) Create(ctx context.Context, rawCode, ip, reason, message string) (CreateResult, error) {
	code, ok := qrcode.Normalize(rawCode)
	if !ok || s.blockedCodes[code] || s.blockedIPs[ip] {
		return CreateResult{}, ErrNotFound
	}
	if !s.limiter.Allow("create:ip:"+ip+":"+code, 3, 10*time.Minute) ||
		!s.limiter.Allow("create:code:"+code, 12, time.Hour) {
		return CreateResult{}, ErrRateLimited
	}

	reason = strings.TrimSpace(reason)
	if reason == "" {
		return CreateResult{}, ErrInvalidReason
	}
	if len([]rune(reason)) > maxReasonLen {
		reason = string([]rune(reason)[:maxReasonLen])
	}
	message = strings.TrimSpace(message)
	if len([]rune(message)) > maxVisitorMessage {
		message = string([]rune(message)[:maxVisitorMessage])
	}

	info, err := s.codes.Resolve(ctx, code)
	if err != nil {
		return CreateResult{}, ErrNotFound
	}
	if !info.CallEnabled {
		return CreateResult{}, ErrCallDisabled
	}

	strategy, err := s.strategyFor(ctx, info)
	if err != nil {
		return CreateResult{}, err
	}
	strategyJSON, err := json.Marshal(strategy)
	if err != nil {
		return CreateResult{}, err
	}

	now := time.Now().Unix()
	requestID := platform.NewID("req")
	token := platform.RandomToken(32)
	public := PublicVehicle{
		MaskedPlate:  vehicle.MaskPlate(info.Plate),
		LeaveMessage: info.LeaveMessage,
		Reasons:      Reasons,
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreateResult{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO contact_request(
			id, vehicle_id, code, reason, message, status, visitor_token_hash, requester_ip,
			strategy, nudge_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?, 0, ?, ?)`,
		requestID, info.VehicleID, code, reason, message, platform.HashToken(token), ip,
		string(strategyJSON), now, now); err != nil {
		return CreateResult{}, err
	}

	// Notify the owner immediately, then retry with bounded exponential
	// backoff plus jitter, and finally escalate to other vehicle members.
	if err := s.enqueueInitial(ctx, tx, requestID, now, strategy); err != nil {
		return CreateResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CreateResult{}, err
	}

	slog.Info("contact request created", "request_id", requestID, "vehicle_id", info.VehicleID, "code", code)
	return CreateResult{
		RequestID: requestID,
		Token:     token,
		Status:    "pending",
		CreatedAt: now,
		Vehicle:   public,
	}, nil
}

func (s *Service) strategyFor(ctx context.Context, info qrcode.Info) (Strategy, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, m.role
		FROM vehicle_member m JOIN user u ON u.id = m.user_id
		WHERE m.vehicle_id = ?
		ORDER BY CASE m.role WHEN 'owner' THEN 0 ELSE 1 END, m.created_at`, info.VehicleID)
	if err != nil {
		return Strategy{}, err
	}
	defer rows.Close()

	owner := ""
	members := []string{}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return Strategy{}, err
		}
		if role == "owner" && owner == "" {
			owner = id
		}
		members = append(members, id)
	}
	if err := rows.Err(); err != nil {
		return Strategy{}, err
	}
	// Close before the next query: the pool has a single connection.
	if err := rows.Close(); err != nil {
		return Strategy{}, err
	}

	// The preferred target is the member who most recently started an active
	// parking session for this vehicle. Without a synced session we fall back
	// to the owner, exactly as M1 did.
	primaryID := owner
	var lastParker string
	err = s.db.QueryRowContext(ctx, `
		SELECT user_id FROM parking_session
		WHERE vehicle_id = ? AND status = 'active'
		ORDER BY started_at DESC, created_at DESC LIMIT 1`, info.VehicleID).Scan(&lastParker)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Strategy{}, err
	}
	if lastParker != "" {
		for _, id := range members {
			if id == lastParker {
				primaryID = lastParker
				break
			}
		}
	}

	primary := []string{}
	escalate := []string{}
	if primaryID != "" {
		primary = append(primary, primaryID)
	}
	for _, id := range members {
		if id != primaryID {
			escalate = append(escalate, id)
		}
	}

	return Strategy{
		Primary:                  primary,
		Escalate:                 escalate,
		EscalateAfterSeconds:     escalateAfter,
		PhoneFallbackEnabled:     info.PhoneFallbackEnabled,
		PhoneFallbackWaitSeconds: info.PhoneFallbackWait,
	}, nil
}

func (s *Service) load(ctx context.Context, requestID string) (row, error) {
	var (
		r    row
		call int
		ph   int
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.vehicle_id, r.code, r.reason, r.message, r.status, r.visitor_token_hash,
		       r.strategy, r.requester_ip, r.nudge_count, r.last_nudged_at, r.phone_stage_started_at,
		       r.visitor_location_requested_at, r.owner_location_requested_at,
		       r.created_at, r.updated_at, r.replied_at, r.closed_at,
		       v.plate, v.leave_message, v.call_enabled, v.phone_fallback_enabled,
		       v.phone_fallback_wait_seconds, v.phone_enc
		FROM contact_request r JOIN vehicle v ON v.id = r.vehicle_id
		WHERE r.id = ?`, requestID).
		Scan(&r.ID, &r.VehicleID, &r.Code, &r.Reason, &r.Message, &r.Status, &r.VisitorTokenHash,
			&r.StrategyJSON, &r.RequesterIP, &r.NudgeCount, &r.LastNudgedAt, &r.PhoneStageStartedAt,
			&r.VisitorRequestedAt, &r.OwnerRequestedAt,
			&r.CreatedAt, &r.UpdatedAt, &r.RepliedAt, &r.ClosedAt,
			&r.Plate, &r.LeaveMessage, &call, &ph, &r.PhoneFallbackWait, &r.PhoneEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return row{}, ErrNotFound
	}
	if err != nil {
		return row{}, err
	}
	r.CallEnabled = call == 1
	r.PhoneFallbackEnabled = ph == 1
	return r, nil
}

func (s *Service) verifyVisitor(ctx context.Context, requestID, token string) (row, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return row{}, ErrBadToken
	}
	got := platform.HashToken(strings.TrimSpace(token))
	if subtle.ConstantTimeCompare([]byte(got), []byte(r.VisitorTokenHash)) != 1 {
		return row{}, ErrBadToken
	}
	return r, nil
}

func (s *Service) messages(ctx context.Context, requestID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, sender, content, created_at FROM message
		WHERE request_id = ? ORDER BY created_at, id`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Sender, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// PublicStatus returns the visitor view. The phone number is re-checked here
// against live authorization on every call.
func (s *Service) PublicStatus(ctx context.Context, requestID, token string) (PublicRequest, error) {
	r, err := s.verifyVisitor(ctx, requestID, token)
	if err != nil {
		return PublicRequest{}, err
	}
	return s.publicStatus(ctx, r)
}

func (s *Service) publicStatus(ctx context.Context, r row) (PublicRequest, error) {
	msgs, err := s.messages(ctx, r.ID)
	if err != nil {
		return PublicRequest{}, err
	}
	now := time.Now().Unix()
	strategy := r.strategy()
	locations, err := s.locations(ctx, r.ID, now)
	if err != nil {
		return PublicRequest{}, err
	}

	out := PublicRequest{
		ID:                 r.ID,
		Status:             r.Status,
		Reason:             r.Reason,
		Message:            r.Message,
		CreatedAt:          r.CreatedAt,
		ServerTime:         now,
		WaitingSeconds:     maxInt64(0, now-r.CreatedAt),
		NudgeCount:         r.NudgeCount,
		MaskedPlate:        vehicle.MaskPlate(r.Plate),
		Messages:           msgs,
		Locations:          locations,
		VisitorRequestedAt: nullIntPtr(r.VisitorRequestedAt),
		OwnerRequestedAt:   nullIntPtr(r.OwnerRequestedAt),
	}

	cooldown := int64(0)
	if r.Status == "pending" && r.LastNudgedAt.Valid {
		elapsed := now - r.LastNudgedAt.Int64
		if elapsed < nudgeCooldown {
			cooldown = nudgeCooldown - elapsed
		}
	}
	out.NudgeCooldownSeconds = cooldown
	out.CanNudge = r.Status == "pending" && r.NudgeCount < maxNudges && cooldown == 0

	if strategy.PhoneFallbackEnabled && r.PhoneFallbackEnabled && len(r.PhoneEnc) > 0 &&
		r.Status == "pending" && r.RepliedAt.Int64 == 0 {
		revealAt := r.CreatedAt + strategy.PhoneFallbackWaitSeconds
		out.PhoneRevealAt = &revealAt
		if now >= revealAt {
			phone, err := s.enc.Decrypt(r.PhoneEnc)
			if err != nil {
				slog.Error("decrypt fallback phone", "err", err, "request_id", r.ID)
			} else {
				out.Phone = phone
			}
		}
	}
	return out, nil
}

func (s *Service) Nudge(ctx context.Context, requestID, token string) (NudgeResult, error) {
	if _, err := s.verifyVisitor(ctx, requestID, token); err != nil {
		return NudgeResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NudgeResult{}, err
	}
	defer tx.Rollback()

	var (
		status    string
		count     int
		lastNudge sql.NullInt64
	)
	if err := tx.QueryRowContext(ctx,
		`SELECT status, nudge_count, last_nudged_at FROM contact_request WHERE id = ?`, requestID).
		Scan(&status, &count, &lastNudge); err != nil {
		return NudgeResult{}, err
	}
	if status != "pending" {
		return NudgeResult{}, ErrNotPending
	}
	now := time.Now().Unix()
	if count >= maxNudges {
		return NudgeResult{}, ErrNudgeLimit
	}
	if lastNudge.Valid && now-lastNudge.Int64 < nudgeCooldown {
		return NudgeResult{}, ErrNudgeCooling
	}

	next := count + 1
	if _, err := tx.ExecContext(ctx,
		`UPDATE contact_request SET nudge_count = ?, last_nudged_at = ?, updated_at = ? WHERE id = ?`,
		next, now, now, requestID); err != nil {
		return NudgeResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO message(id, request_id, sender, content, created_at)
		VALUES (?, ?, 'system', ?, ?)`,
		platform.NewID("msg"), requestID, fmt.Sprintf("路人第 %d 次催促", next), now); err != nil {
		return NudgeResult{}, err
	}
	if err := job.EnqueueTx(ctx, tx, job.Enqueue{
		Type:    "contact.notify",
		RunAt:   now,
		Payload: notifyPayload{RequestID: requestID, Scope: "all", Kind: "nudge"},
		IdemKey: "req:" + requestID + ":nudge:" + fmt.Sprint(next),
	}); err != nil {
		return NudgeResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return NudgeResult{}, err
	}

	s.publishStatus(ctx, requestID)
	nextAt := now + nudgeCooldown
	return NudgeResult{RequestID: requestID, NudgeCount: next, NextNudgeAt: &nextAt}, nil
}

func (s *Service) memberRole(ctx context.Context, vehicleID, userID string) (string, bool, error) {
	var role string
	err := s.db.QueryRowContext(ctx,
		`SELECT role FROM vehicle_member WHERE vehicle_id = ? AND user_id = ?`, vehicleID, userID).
		Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (s *Service) ownerRequest(ctx context.Context, r row) (OwnerRequest, error) {
	msgs, err := s.messages(ctx, r.ID)
	if err != nil {
		return OwnerRequest{}, err
	}
	locations, err := s.locations(ctx, r.ID, time.Now().Unix())
	if err != nil {
		return OwnerRequest{}, err
	}
	out := OwnerRequest{
		ID:                 r.ID,
		VehicleID:          r.VehicleID,
		Plate:              r.Plate,
		MaskedPlate:        vehicle.MaskPlate(r.Plate),
		Reason:             r.Reason,
		Message:            r.Message,
		Status:             r.Status,
		NudgeCount:         r.NudgeCount,
		CreatedAt:          r.CreatedAt,
		UpdatedAt:          r.UpdatedAt,
		Messages:           msgs,
		Locations:          locations,
		VisitorRequestedAt: nullIntPtr(r.VisitorRequestedAt),
		OwnerRequestedAt:   nullIntPtr(r.OwnerRequestedAt),
	}
	if r.RepliedAt.Valid {
		v := r.RepliedAt.Int64
		out.RepliedAt = &v
	}
	if r.ClosedAt.Valid {
		v := r.ClosedAt.Int64
		out.ClosedAt = &v
	}
	return out, nil
}

func (s *Service) OwnerList(ctx context.Context, userID, status string) ([]OwnerRequest, error) {
	query := `
		SELECT r.id, r.vehicle_id, r.code, r.reason, r.message, r.status, r.visitor_token_hash,
		       r.strategy, r.requester_ip, r.nudge_count, r.last_nudged_at, r.phone_stage_started_at,
		       r.visitor_location_requested_at, r.owner_location_requested_at,
		       r.created_at, r.updated_at, r.replied_at, r.closed_at,
		       v.plate, v.leave_message, v.call_enabled, v.phone_fallback_enabled,
		       v.phone_fallback_wait_seconds, v.phone_enc
		FROM contact_request r
		JOIN vehicle v ON v.id = r.vehicle_id
		JOIN vehicle_member m ON m.vehicle_id = r.vehicle_id
		WHERE m.user_id = ?`
	args := []any{userID}
	if status != "" {
		query += ` AND r.status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY r.created_at DESC LIMIT 100`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reqs := []row{}
	for rows.Next() {
		var (
			r    row
			call int
			ph   int
		)
		if err := rows.Scan(&r.ID, &r.VehicleID, &r.Code, &r.Reason, &r.Message, &r.Status,
			&r.VisitorTokenHash, &r.StrategyJSON, &r.RequesterIP, &r.NudgeCount, &r.LastNudgedAt,
			&r.PhoneStageStartedAt, &r.VisitorRequestedAt, &r.OwnerRequestedAt,
			&r.CreatedAt, &r.UpdatedAt, &r.RepliedAt, &r.ClosedAt,
			&r.Plate, &r.LeaveMessage, &call, &ph, &r.PhoneFallbackWait, &r.PhoneEnc); err != nil {
			return nil, err
		}
		r.CallEnabled = call == 1
		r.PhoneFallbackEnabled = ph == 1
		reqs = append(reqs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	out := make([]OwnerRequest, 0, len(reqs))
	for _, r := range reqs {
		item, err := s.ownerRequest(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) OwnerGet(ctx context.Context, userID, requestID string) (OwnerRequest, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}
	return s.ownerRequest(ctx, r)
}

// Reply marks the request replied (first time) and appends an owner message.
// Every pending follow-up notification job is cancelled.
func (s *Service) Reply(ctx context.Context, userID, requestID, content string) (OwnerRequest, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return OwnerRequest{}, fmt.Errorf("回应内容不能为空")
	}
	if len([]rune(content)) > maxOwnerReply {
		content = string([]rune(content)[:maxOwnerReply])
	}
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}
	if r.Status == "closed" {
		return OwnerRequest{}, ErrClosed
	}

	now := time.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OwnerRequest{}, err
	}
	defer tx.Rollback()

	if r.Status == "pending" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE contact_request SET status = 'replied', replied_at = ?, updated_at = ? WHERE id = ?`,
			now, now, requestID); err != nil {
			return OwnerRequest{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`UPDATE contact_request SET updated_at = ? WHERE id = ?`, now, requestID); err != nil {
			return OwnerRequest{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO message(id, request_id, sender, content, created_at)
		VALUES (?, ?, 'owner', ?, ?)`,
		platform.NewID("msg"), requestID, content, now); err != nil {
		return OwnerRequest{}, err
	}
	if err := cancelJobs(ctx, tx, requestID); err != nil {
		return OwnerRequest{}, err
	}
	if err := tx.Commit(); err != nil {
		return OwnerRequest{}, err
	}

	s.publishStatus(ctx, requestID)
	return s.OwnerGet(ctx, userID, requestID)
}

func (s *Service) Close(ctx context.Context, userID, requestID string) (OwnerRequest, error) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return OwnerRequest{}, err
	}
	if _, ok, err := s.memberRole(ctx, r.VehicleID, userID); err != nil {
		return OwnerRequest{}, err
	} else if !ok {
		return OwnerRequest{}, ErrNotFound
	}

	now := time.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OwnerRequest{}, err
	}
	defer tx.Rollback()

	if r.Status != "closed" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE contact_request SET status = 'closed', closed_at = ?, updated_at = ? WHERE id = ?`,
			now, now, requestID); err != nil {
			return OwnerRequest{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO message(id, request_id, sender, content, created_at)
			VALUES (?, ?, 'system', '车主已关闭请求', ?)`,
			platform.NewID("msg"), requestID, now); err != nil {
			return OwnerRequest{}, err
		}
	}
	// Closing a request also revokes any live location shares; location data
	// should never outlive the conversation that justified it.
	if _, err := tx.ExecContext(ctx, `
		UPDATE location_share SET revoked_at = ?, updated_at = ?
		WHERE request_id = ? AND revoked_at IS NULL`, now, now, requestID); err != nil {
		return OwnerRequest{}, err
	}
	if err := cancelJobs(ctx, tx, requestID); err != nil {
		return OwnerRequest{}, err
	}
	if err := tx.Commit(); err != nil {
		return OwnerRequest{}, err
	}

	s.publishStatus(ctx, requestID)
	return s.OwnerGet(ctx, userID, requestID)
}

func (s *Service) publishStatus(ctx context.Context, requestID string) {
	r, err := s.load(ctx, requestID)
	if err != nil {
		return
	}
	status, err := s.publicStatus(ctx, r)
	if err != nil {
		slog.Error("build public status for sse", "err", err)
		return
	}
	s.hub.Publish(requestID, Event{Name: "status", Data: status})
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

type execTx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// retryDelay returns 30s, 60s, 120s with up to 20% jitter. It is bounded and
// deliberately simple: a family-sized service does not need a rule engine.
func retryDelay(attempt int) int64 {
	base := int64(30)
	for i := 1; i < attempt; i++ {
		base *= 2
	}
	if base > 300 {
		base = 300
	}
	jitter := base / 5
	if jitter > 0 {
		base += rand.Int64N(jitter + 1)
	}
	return base
}
