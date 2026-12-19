// Package job implements a tiny persistent job queue on SQLite. Jobs are
// written in the same transaction as the state change that schedules them, and
// each has an idempotency key so retries cannot duplicate work.
package job

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"parkqr/internal/platform"
)

type Job struct {
	ID          string
	Type        string
	Payload     []byte
	Attempts    int
	MaxAttempts int
}

type Handler func(ctx context.Context, j Job) error

type Enqueue struct {
	Type        string
	RunAt       int64
	Payload     any
	IdemKey     string
	MaxAttempts int
}

type Runner struct {
	db       *sql.DB
	interval time.Duration
	mu       sync.RWMutex
	handlers map[string]Handler
}

func NewRunner(db *sql.DB) *Runner {
	return &Runner{
		db:       db,
		interval: 500 * time.Millisecond,
		handlers: map[string]Handler{},
	}
}

func (r *Runner) Handle(jobType string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[jobType] = h
}

func (r *Runner) handler(jobType string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[jobType]
	return h, ok
}

// Start runs the worker until ctx is cancelled. Stale "running" jobs from a
// previous process are put back into the queue first.
func (r *Runner) Start(ctx context.Context) {
	if _, err := r.db.ExecContext(ctx,
		`UPDATE job SET status = 'pending', updated_at = ? WHERE status = 'running'`,
		time.Now().Unix()); err != nil {
		slog.Error("reset stale jobs", "err", err)
	}
	go func() {
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for i := 0; i < 20; i++ {
					worked, err := r.RunOnce(ctx)
					if err != nil {
						slog.Error("job runner", "err", err)
						break
					}
					if !worked {
						break
					}
				}
			}
		}
	}()
}

func (r *Runner) RunOnce(ctx context.Context) (bool, error) {
	now := time.Now().Unix()
	var j Job
	err := r.db.QueryRowContext(ctx, `
		UPDATE job
		SET status = 'running', attempts = attempts + 1, updated_at = ?
		WHERE id = (
			SELECT id FROM job
			WHERE status = 'pending' AND run_at <= ?
			ORDER BY run_at, created_at
			LIMIT 1
		) AND status = 'pending'
		RETURNING id, type, payload, attempts, max_attempts`,
		now, now).Scan(&j.ID, &j.Type, &j.Payload, &j.Attempts, &j.MaxAttempts)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	h, ok := r.handler(j.Type)
	if !ok {
		r.finish(ctx, j, fmt.Errorf("没有注册的任务类型 %s", j.Type))
		return true, nil
	}

	err = runSafely(ctx, h, j)
	if err == nil {
		if _, uerr := r.db.ExecContext(ctx,
			`UPDATE job SET status = 'done', last_error = '', updated_at = ? WHERE id = ?`,
			time.Now().Unix(), j.ID); uerr != nil {
			return true, uerr
		}
		return true, nil
	}

	slog.Warn("job failed", "id", j.ID, "type", j.Type, "attempts", j.Attempts, "err", err)
	r.finish(ctx, j, err)
	return true, nil
}

func runSafely(ctx context.Context, h Handler, j Job) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return h(ctx, j)
}

func (r *Runner) finish(ctx context.Context, j Job, jobErr error) {
	now := time.Now().Unix()
	if j.Attempts >= j.MaxAttempts {
		_, _ = r.db.ExecContext(ctx,
			`UPDATE job SET status = 'failed', last_error = ?, updated_at = ? WHERE id = ?`,
			jobErr.Error(), now, j.ID)
		return
	}
	// Exponential backoff with jitter. Transport failures are rare; business
	// retries (notify again in 30s/60s/120s) are separate scheduled jobs.
	delay := int64(5)
	for i := 1; i < j.Attempts; i++ {
		delay *= 2
		if delay >= 60 {
			delay = 60
			break
		}
	}
	delay += int64(rand.IntN(int(delay/3) + 1))
	_, _ = r.db.ExecContext(ctx,
		`UPDATE job SET status = 'pending', last_error = ?, run_at = ?, updated_at = ? WHERE id = ?`,
		jobErr.Error(), now+delay, now, j.ID)
}

func (r *Runner) Enqueue(ctx context.Context, e Enqueue) error {
	return EnqueueTx(ctx, r.db, e)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func EnqueueTx(ctx context.Context, db execer, e Enqueue) error {
	if e.Type == "" {
		return errors.New("任务类型不能为空")
	}
	if e.RunAt == 0 {
		e.RunAt = time.Now().Unix()
	}
	if e.MaxAttempts <= 0 {
		e.MaxAttempts = 5
	}
	payload := []byte("{}")
	if e.Payload != nil {
		b, err := json.Marshal(e.Payload)
		if err != nil {
			return err
		}
		payload = b
	}
	var idem any
	if e.IdemKey != "" {
		idem = e.IdemKey
	}
	now := time.Now().Unix()
	platformID := platform.NewID("job")
	_, err := db.ExecContext(ctx, `
		INSERT INTO job(id, type, payload, idem_key, status, run_at, attempts, max_attempts, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'pending', ?, 0, ?, ?, ?)
		ON CONFLICT(idem_key) DO NOTHING`,
		platformID, e.Type, string(payload), idem, e.RunAt, e.MaxAttempts, now, now)
	return err
}

// CancelPrefix marks pending jobs with idem keys starting with prefix as
// cancelled. It is used when an owner replies or closes a request.
func CancelPrefixTx(ctx context.Context, db execer, prefix string) error {
	_, err := db.ExecContext(ctx,
		`UPDATE job SET status = 'cancelled', updated_at = ? WHERE status = 'pending' AND idem_key LIKE ?`,
		time.Now().Unix(), prefix+"%")
	return err
}
