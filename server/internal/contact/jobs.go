package contact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"parkqr/internal/job"
	"parkqr/internal/notify"
	"parkqr/internal/vehicle"
)

type notifyPayload struct {
	RequestID string `json:"request_id"`
	Scope     string `json:"scope"`
	Kind      string `json:"kind"`
}

func (s *Service) RegisterJobs(r *job.Runner) {
	r.Handle("contact.notify", s.handleNotify)
	r.Handle("contact.escalate", s.handleEscalate)
	r.Handle("contact.phone", s.handlePhone)
}

func (s *Service) enqueueInitial(ctx context.Context, tx execTx, requestID string, now int64, strategy Strategy) error {
	if err := job.EnqueueTx(ctx, tx, job.Enqueue{
		Type:    "contact.notify",
		RunAt:   now,
		Payload: notifyPayload{RequestID: requestID, Scope: "primary", Kind: "initial"},
		IdemKey: "req:" + requestID + ":initial",
	}); err != nil {
		return err
	}
	for i := 1; i <= 3; i++ {
		if err := job.EnqueueTx(ctx, tx, job.Enqueue{
			Type:    "contact.notify",
			RunAt:   now + retryDelay(i),
			Payload: notifyPayload{RequestID: requestID, Scope: "primary", Kind: "retry"},
			IdemKey: fmt.Sprintf("req:%s:retry:%d", requestID, i),
		}); err != nil {
			return err
		}
	}
	if len(strategy.Escalate) > 0 {
		runAt := now + strategy.EscalateAfterSeconds
		if runAt <= now {
			runAt = now + escalateAfter
		}
		if err := job.EnqueueTx(ctx, tx, job.Enqueue{
			Type:    "contact.escalate",
			RunAt:   runAt,
			Payload: map[string]string{"request_id": requestID},
			IdemKey: "req:" + requestID + ":escalate",
		}); err != nil {
			return err
		}
	}
	if strategy.PhoneFallbackEnabled {
		wait := strategy.PhoneFallbackWaitSeconds
		if wait <= 0 {
			wait = 600
		}
		if err := job.EnqueueTx(ctx, tx, job.Enqueue{
			Type:    "contact.phone",
			RunAt:   now + wait,
			Payload: map[string]string{"request_id": requestID},
			IdemKey: "req:" + requestID + ":phone",
		}); err != nil {
			return err
		}
	}
	return nil
}

func cancelJobs(ctx context.Context, tx execTx, requestID string) error {
	return job.CancelPrefixTx(ctx, tx, "req:"+requestID+":")
}

func (s *Service) handleNotify(ctx context.Context, j job.Job) error {
	var p notifyPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	r, err := s.load(ctx, p.RequestID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return nil
	}
	strategy := r.strategy()
	ids := strategy.Primary
	if p.Scope == "all" {
		ids = append(append([]string{}, strategy.Primary...), strategy.Escalate...)
	}
	return s.notifyTargets(ctx, r, ids, p.Kind)
}

func (s *Service) handleEscalate(ctx context.Context, j job.Job) error {
	var p struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	r, err := s.load(ctx, p.RequestID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return nil
	}
	return s.notifyTargets(ctx, r, r.strategy().Escalate, "escalate")
}

func (s *Service) handlePhone(ctx context.Context, j job.Job) error {
	var p struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	r, err := s.load(ctx, p.RequestID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return nil
	}
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx,
		`UPDATE contact_request SET phone_stage_started_at = ?, updated_at = ? WHERE id = ? AND phone_stage_started_at IS NULL`,
		now, now, r.ID); err != nil {
		slog.Error("mark phone stage", "err", err)
	}
	s.publishStatus(ctx, r.ID)
	return nil
}

type target struct {
	ID    string
	Token string
}

func (s *Service) notifyTargets(ctx context.Context, r row, userIDs []string, kind string) error {
	seen := map[string]bool{}
	ids := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	// Each user may have several registered devices. A user without any push
	// token still yields one row with an empty token so the dispatcher records
	// a log entry for the audit trail.
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, COALESCE(p.token, '')
		FROM user u
		LEFT JOIN push_token p ON p.user_id = u.id
		WHERE u.id IN (`+placeholders+`)
		ORDER BY u.id, p.updated_at DESC`, args...)
	if err != nil {
		return err
	}
	targets := []target{}
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.ID, &t.Token); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	title, body := notificationCopy(r, kind)
	var errs []error
	for _, t := range targets {
		_, err := s.notifier.Send(ctx, notify.Message{
			RequestID: r.ID,
			UserID:    t.ID,
			Token:     t.Token,
			Title:     title,
			Body:      body,
			Data:      map[string]string{"kind": kind},
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("通知 %s: %w", t.ID, err))
		}
	}
	return errors.Join(errs...)
}

func notificationCopy(r row, kind string) (string, string) {
	plate := vehicle.MaskPlate(r.Plate)
	base := plate + " · " + r.Reason
	if r.Message != "" {
		msg := r.Message
		if len([]rune(msg)) > 100 {
			msg = string([]rune(msg)[:100]) + "…"
		}
		base += "：" + msg
	}
	switch kind {
	case "retry":
		return "挪车请求仍未回应", base + "。打开 ParkQR 回应车主。"
	case "nudge":
		return "路人再次催促", base + "。请尽快回应。"
	case "escalate":
		return "挪车请求已升级通知", base + "。车主暂未回应，请协助联系。"
	default:
		return "有人需要你挪车", base + "。打开 ParkQR 回应。"
	}
}
