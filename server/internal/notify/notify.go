// Package notify sends owner notifications through Expo Push
// (expo-notifications) and always keeps a local audit trail. Devices register
// their Expo push token through the identity API; when no token is available
// the notification is only logged so local development still works.
package notify

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"parkqr/internal/platform"
)

// ChannelID is the Android notification channel the owner app creates for
// parking calls. It must match the channel created in apps/owner.
const ChannelID = "parkqr-alerts"

const defaultExpoPushURL = "https://exp.host/--/api/v2/push/send"

type Message struct {
	RequestID string
	UserID    string
	Token     string
	Title     string
	Body      string
	Data      map[string]string
}

type Notifier interface {
	Send(ctx context.Context, msg Message) (channel string, err error)
}

type Dispatcher struct {
	mode        string
	endpoint    string
	accessToken string
	db          *sql.DB
	client      *http.Client
}

func New(db *sql.DB, mode, endpoint, accessToken string) *Dispatcher {
	if mode != "log" {
		mode = "auto"
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		endpoint = defaultExpoPushURL
	}
	return &Dispatcher{
		mode:        mode,
		endpoint:    endpoint,
		accessToken: strings.TrimSpace(accessToken),
		db:          db,
		client:      &http.Client{Timeout: 10 * time.Second},
	}
}

// Send pushes to the device token through Expo when available; otherwise it
// records the notification locally. Every attempt is written to notify_log
// for inspection from the owner app.
func (d *Dispatcher) Send(ctx context.Context, msg Message) (string, error) {
	channel := "log"
	if d.useExpo(msg) {
		channel = "expo"
		err := d.sendExpo(ctx, msg)
		if err != nil {
			var ticketErr *ticketError
			if errors.As(err, &ticketErr) && ticketErr.Code == "DeviceNotRegistered" {
				// The app was uninstalled or the token was rotated. Drop the
				// stale token and do not make the job queue retry it forever.
				d.removeToken(ctx, msg.Token)
				d.log(ctx, msg, channel, err)
				return channel, nil
			}
			d.log(ctx, msg, channel, err)
			return channel, err
		}
		d.log(ctx, msg, channel, nil)
		return channel, nil
	}

	slog.Info("notification", "request_id", msg.RequestID, "user_id", msg.UserID,
		"title", msg.Title, "body", msg.Body)
	d.log(ctx, msg, channel, nil)
	return channel, nil
}

func (d *Dispatcher) useExpo(msg Message) bool {
	if d.mode == "log" {
		return false
	}
	return d.endpoint != "" && strings.TrimSpace(msg.Token) != ""
}

type expoMessage struct {
	To        string            `json:"to"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	Sound     string            `json:"sound"`
	Priority  string            `json:"priority"`
	ChannelID string            `json:"channelId,omitempty"`
	Data      map[string]string `json:"data,omitempty"`
}

type expoTicket struct {
	Status  string `json:"status"`
	ID      string `json:"id"`
	Message string `json:"message"`
	Details struct {
		Error string `json:"error"`
	} `json:"details"`
}

type expoResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

type ticketError struct {
	Code    string
	Message string
}

func (e *ticketError) Error() string {
	if e.Message != "" {
		return "Expo Push " + e.Code + ": " + e.Message
	}
	return "Expo Push 返回错误: " + e.Code
}

func (d *Dispatcher) sendExpo(ctx context.Context, msg Message) error {
	data := make(map[string]string, len(msg.Data)+1)
	for k, v := range msg.Data {
		data[k] = v
	}
	if msg.RequestID != "" {
		data["request_id"] = msg.RequestID
	}
	payload := []expoMessage{{
		To:        msg.Token,
		Title:     msg.Title,
		Body:      msg.Body,
		Sound:     "default",
		Priority:  "high",
		ChannelID: ChannelID,
		Data:      data,
	}}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if d.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+d.accessToken)
	}
	res, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Expo Push 返回 %d: %s", res.StatusCode, shortBody(raw))
	}

	var parsed expoResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("解析 Expo Push 响应失败: %w", err)
	}
	if len(parsed.Errors) > 0 {
		e := parsed.Errors[0]
		return &ticketError{Code: e.Code, Message: e.Message}
	}

	tickets, err := parseTickets(parsed.Data)
	if err != nil {
		return err
	}
	for _, ticket := range tickets {
		if ticket.Status != "error" {
			continue
		}
		code := ticket.Details.Error
		if code == "" {
			code = "UnknownError"
		}
		return &ticketError{Code: code, Message: ticket.Message}
	}
	if len(tickets) == 0 {
		return errors.New("Expo Push 响应缺少 data")
	}
	return nil
}

func parseTickets(raw json.RawMessage) ([]expoTicket, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var tickets []expoTicket
		if err := json.Unmarshal(trimmed, &tickets); err != nil {
			return nil, fmt.Errorf("解析 Expo Push ticket 失败: %w", err)
		}
		return tickets, nil
	}
	var ticket expoTicket
	if err := json.Unmarshal(trimmed, &ticket); err != nil {
		return nil, fmt.Errorf("解析 Expo Push ticket 失败: %w", err)
	}
	return []expoTicket{ticket}, nil
}

func shortBody(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len([]rune(s)) > 200 {
		s = string([]rune(s)[:200]) + "…"
	}
	return s
}

func (d *Dispatcher) removeToken(ctx context.Context, token string) {
	if strings.TrimSpace(token) == "" {
		return
	}
	if _, err := d.db.ExecContext(ctx, `DELETE FROM push_token WHERE token = ?`, token); err != nil {
		slog.Error("remove invalid push token", "err", err)
	}
}

func (d *Dispatcher) log(ctx context.Context, msg Message, channel string, sendErr error) {
	status := "sent"
	detail := ""
	if sendErr != nil {
		status = "failed"
		detail = sendErr.Error()
	}
	if channel == "log" && sendErr == nil {
		status = "logged"
	}
	_, err := d.db.ExecContext(ctx, `
		INSERT INTO notify_log(id, request_id, user_id, channel, status, title, body, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		platform.NewID("ntf"), msg.RequestID, msg.UserID, channel, status, msg.Title, msg.Body, detail, time.Now().Unix())
	if err != nil {
		slog.Error("write notify log", "err", err)
	}
}

type LogItem struct {
	ID        string `json:"id"`
	RequestID string `json:"request_id"`
	UserID    string `json:"user_id"`
	Channel   string `json:"channel"`
	Status    string `json:"status"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Detail    string `json:"detail"`
	CreatedAt int64  `json:"created_at"`
}

var ErrForbidden = errors.New("无权限")

func (d *Dispatcher) List(ctx context.Context, userID, requestID string) ([]LogItem, error) {
	query := `
		SELECT n.id, n.request_id, n.user_id, n.channel, n.status, n.title, n.body, n.detail, n.created_at
		FROM notify_log n
		WHERE (
			n.user_id = ?
			OR EXISTS (
				SELECT 1 FROM contact_request r
				JOIN vehicle_member m ON m.vehicle_id = r.vehicle_id
				WHERE r.id = n.request_id AND m.user_id = ?
			)
		)`
	args := []any{userID, userID}
	if requestID != "" {
		query += ` AND n.request_id = ?`
		args = append(args, requestID)
	}
	query += ` ORDER BY n.created_at DESC LIMIT 100`

	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []LogItem{}
	for rows.Next() {
		var it LogItem
		if err := rows.Scan(&it.ID, &it.RequestID, &it.UserID, &it.Channel, &it.Status,
			&it.Title, &it.Body, &it.Detail, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
