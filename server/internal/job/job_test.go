package job

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"parkqr/internal/platform"
)

func TestEnqueueIdempotentAndRunOnce(t *testing.T) {
	db, err := platform.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	runner := NewRunner(db)
	runs := 0
	runner.Handle("test", func(_ context.Context, _ Job) error {
		runs++
		return nil
	})

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := runner.Enqueue(ctx, Enqueue{
			Type:    "test",
			Payload: map[string]string{"x": "1"},
			IdemKey: "same-key",
		}); err != nil {
			t.Fatal(err)
		}
	}

	worked, err := runner.RunOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("RunOnce = %v, %v", worked, err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1 (idempotent enqueue)", runs)
	}
	worked, err = runner.RunOnce(ctx)
	if err != nil || worked {
		t.Fatalf("second RunOnce = %v, %v; want false, nil", worked, err)
	}
}

func TestFailureSchedulesRetry(t *testing.T) {
	db, err := platform.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	runner := NewRunner(db)
	runner.Handle("flaky", func(_ context.Context, _ Job) error {
		return errors.New("boom")
	})
	ctx := context.Background()
	if err := runner.Enqueue(ctx, Enqueue{Type: "flaky", MaxAttempts: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	var (
		status   string
		attempts int
		runAt    int64
	)
	if err := db.QueryRow(`SELECT status, attempts, run_at FROM job`).Scan(&status, &attempts, &runAt); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 1 {
		t.Fatalf("status=%s attempts=%d, want pending/1", status, attempts)
	}
	if runAt <= time.Now().Unix() {
		t.Fatalf("retry run_at = %d, want in the future", runAt)
	}
}
