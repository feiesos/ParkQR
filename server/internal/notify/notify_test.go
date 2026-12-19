package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"parkqr/internal/platform"
)

const testToken = "ExponentPushToken[test-token-123]"

func setupDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := platform.Open(filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now().Unix()
	if _, err := db.Exec(`INSERT INTO user(id, nickname, recovery_hash, created_at, updated_at)
		VALUES ('usr_notify', '车主', 'hash', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO push_token(token, user_id, platform, created_at, updated_at)
		VALUES (?, 'usr_notify', 'android', ?, ?)`, testToken, now, now); err != nil {
		t.Fatalf("insert push token: %v", err)
	}
	return db
}

func TestSendExpoPush(t *testing.T) {
	db := setupDB(t)
	var gotAuth, gotMethod string
	var gotPayload []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotPayload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"status":"ok","id":"ticket-1"}]}`))
	}))
	defer srv.Close()

	d := New(db, "auto", srv.URL, "secret-token")
	channel, err := d.Send(context.Background(), Message{
		RequestID: "req_1",
		UserID:    "usr_notify",
		Token:     testToken,
		Title:     "有人需要你挪车",
		Body:      "粤B***45 · 挡路需要挪车",
		Data:      map[string]string{"kind": "initial"},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if channel != "expo" {
		t.Fatalf("channel = %q, want expo", channel)
	}
	if gotMethod != http.MethodPost || gotAuth != "Bearer secret-token" {
		t.Fatalf("method/auth = %q %q", gotMethod, gotAuth)
	}
	if len(gotPayload) != 1 {
		t.Fatalf("payload messages = %d, want 1", len(gotPayload))
	}
	msg := gotPayload[0]
	if msg["to"] != testToken || msg["title"] != "有人需要你挪车" || msg["body"] != "粤B***45 · 挡路需要挪车" {
		t.Fatalf("unexpected payload: %+v", msg)
	}
	if msg["sound"] != "default" || msg["priority"] != "high" || msg["channelId"] != ChannelID {
		t.Fatalf("push options wrong: %+v", msg)
	}
	data, _ := msg["data"].(map[string]any)
	if data["request_id"] != "req_1" || data["kind"] != "initial" {
		t.Fatalf("push data wrong: %+v", data)
	}

	var channelLogged, status string
	if err := db.QueryRow(`SELECT channel, status FROM notify_log ORDER BY created_at DESC LIMIT 1`).
		Scan(&channelLogged, &status); err != nil {
		t.Fatalf("query log: %v", err)
	}
	if channelLogged != "expo" || status != "sent" {
		t.Fatalf("notify log = %q/%q, want expo/sent", channelLogged, status)
	}
}

func TestSendWithoutTokenLogsOnly(t *testing.T) {
	db := setupDB(t)
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	d := New(db, "auto", srv.URL, "")
	channel, err := d.Send(context.Background(), Message{
		RequestID: "req_1",
		UserID:    "usr_notify",
		Title:     "有人需要你挪车",
		Body:      "body",
	})
	if err != nil || channel != "log" {
		t.Fatalf("send = %q, %v; want log, nil", channel, err)
	}
	if called {
		t.Fatal("server must not be called without a token")
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM notify_log ORDER BY created_at DESC LIMIT 1`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "logged" {
		t.Fatalf("status = %q, want logged", status)
	}
}

func TestLogModeNeverCallsExpo(t *testing.T) {
	db := setupDB(t)
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	d := New(db, "log", srv.URL, "")
	channel, err := d.Send(context.Background(), Message{Token: testToken, Title: "t", Body: "b"})
	if err != nil || channel != "log" {
		t.Fatalf("send = %q, %v; want log, nil", channel, err)
	}
	if called {
		t.Fatal("log mode must not call Expo")
	}
}

func TestDeviceNotRegisteredRemovesToken(t *testing.T) {
	db := setupDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"status":"error","message":"not registered","details":{"error":"DeviceNotRegistered"}}]}`))
	}))
	defer srv.Close()

	d := New(db, "auto", srv.URL, "")
	channel, err := d.Send(context.Background(), Message{
		RequestID: "req_1",
		UserID:    "usr_notify",
		Token:     testToken,
		Title:     "t",
		Body:      "b",
	})
	if err != nil || channel != "expo" {
		t.Fatalf("send = %q, %v; want expo, nil (permanent ticket error is not retried)", channel, err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(1) FROM push_token WHERE token = ?`, testToken).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("invalid token still stored")
	}
	var status, detail string
	if err := db.QueryRow(`SELECT status, detail FROM notify_log ORDER BY created_at DESC LIMIT 1`).
		Scan(&status, &detail); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(detail, "DeviceNotRegistered") {
		t.Fatalf("log = %q/%q, want failed with DeviceNotRegistered", status, detail)
	}
}

func TestSendExpoTransientFailureKeepsToken(t *testing.T) {
	db := setupDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer srv.Close()

	d := New(db, "auto", srv.URL, "")
	if _, err := d.Send(context.Background(), Message{
		RequestID: "req_1",
		UserID:    "usr_notify",
		Token:     testToken,
		Title:     "t",
		Body:      "b",
	}); err == nil {
		t.Fatal("expected transient error to be returned for retry")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(1) FROM push_token WHERE token = ?`, testToken).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("token count = %d, want 1", count)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM notify_log ORDER BY created_at DESC LIMIT 1`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
}

func TestSendExpoTopLevelError(t *testing.T) {
	db := setupDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"code":"InvalidCredentials","message":"bad credentials"}]}`))
	}))
	defer srv.Close()

	d := New(db, "auto", srv.URL, "")
	_, err := d.Send(context.Background(), Message{Token: testToken, Title: "t", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "InvalidCredentials") {
		t.Fatalf("error = %v, want InvalidCredentials", err)
	}
}
