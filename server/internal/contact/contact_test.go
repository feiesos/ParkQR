package contact

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"parkqr/internal/identity"
	"parkqr/internal/job"
	"parkqr/internal/notify"
	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
	"parkqr/internal/vehicle"
)

type fakeNotifier struct {
	sent []notify.Message
	err  error
}

func (f *fakeNotifier) Send(_ context.Context, msg notify.Message) (string, error) {
	f.sent = append(f.sent, msg)
	return "test", f.err
}

func setup(t *testing.T) (*Service, *identity.Store, *vehicle.Store, *fakeNotifier, *sql.DB, identity.User, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := platform.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	enc, err := platform.NewCipher(db, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	codes := qrcode.NewStore(db, "https://p.example.cn")
	idStore := identity.NewStore(db)
	vehStore := vehicle.NewStore(db, codes, enc)
	fake := &fakeNotifier{}
	svc := NewService(db, codes, fake, enc, nil, nil)

	ctx := context.Background()
	user, _, _, err := idStore.Signup(ctx, "测试机")
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := vehStore.Create(ctx, user.ID, "粤B12345", "临时停车，请打电话")
	if err != nil {
		t.Fatal(err)
	}
	return svc, idStore, vehStore, fake, db, user, code
}

func TestCreateNudgeReplyFlow(t *testing.T) {
	ctx := context.Background()
	svc, _, _, fake, db, user, code := setup(t)

	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "挡住出口了")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if result.Status != "pending" {
		t.Fatalf("status = %s", result.Status)
	}
	if result.Vehicle.MaskedPlate != "粤B***45" {
		t.Fatalf("masked plate = %s", result.Vehicle.MaskedPlate)
	}

	var pending int
	if err := db.QueryRow(`SELECT COUNT(1) FROM job WHERE status = 'pending' AND idem_key LIKE ?`,
		"req:"+result.RequestID+":%").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 4 { // initial + 3 retries, no escalation target, phone off
		t.Fatalf("pending jobs = %d, want 4", pending)
	}

	status, err := svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !status.CanNudge || status.NudgeCount != 0 || status.Phone != "" {
		t.Fatalf("unexpected status: %+v", status)
	}

	if _, err := svc.Nudge(ctx, result.RequestID, result.Token); err != nil {
		t.Fatalf("nudge: %v", err)
	}
	if _, err := svc.Nudge(ctx, result.RequestID, result.Token); !errors.Is(err, ErrNudgeCooling) {
		t.Fatalf("second nudge error = %v, want cooldown", err)
	}

	payload, _ := json.Marshal(notifyPayload{RequestID: result.RequestID, Scope: "primary", Kind: "initial"})
	if err := svc.handleNotify(ctx, jobFromPayload(payload)); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if len(fake.sent) != 1 {
		t.Fatalf("notifier calls = %d, want 1", len(fake.sent))
	}
	if fake.sent[0].Title != "有人需要你挪车" {
		t.Fatalf("title = %q", fake.sent[0].Title)
	}

	reply, err := svc.Reply(ctx, user.ID, result.RequestID, "马上来")
	if err != nil {
		t.Fatalf("reply: %v", err)
	}
	if reply.Status != "replied" || reply.RepliedAt == nil {
		t.Fatalf("reply status = %+v", reply)
	}

	var stillPending int
	if err := db.QueryRow(`SELECT COUNT(1) FROM job WHERE status = 'pending' AND idem_key LIKE ?`,
		"req:"+result.RequestID+":%").Scan(&stillPending); err != nil {
		t.Fatal(err)
	}
	if stillPending != 0 {
		t.Fatalf("pending jobs after reply = %d, want 0", stillPending)
	}

	before := len(fake.sent)
	if err := svc.handleNotify(ctx, jobFromPayload(payload)); err != nil {
		t.Fatalf("notify after reply: %v", err)
	}
	if len(fake.sent) != before {
		t.Fatal("notification should not be sent after reply")
	}

	status, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "replied" || status.CanNudge {
		t.Fatalf("unexpected replied status: %+v", status)
	}
	if len(status.Messages) == 0 {
		t.Fatal("expected owner reply in messages")
	}
}

func TestPhoneFallbackEligibility(t *testing.T) {
	ctx := context.Background()
	svc, _, vehStore, _, db, user, code := setup(t)

	phone := "13800138000"
	enabled := true
	wait := 60
	vehicles, err := vehStore.ListForUser(ctx, user.ID)
	if err != nil || len(vehicles) != 1 {
		t.Fatalf("list vehicles: %v %d", err, len(vehicles))
	}
	vehicleID := vehicles[0].ID
	if _, err := vehStore.SetPhoneFallback(ctx, user.ID, vehicleID, enabled, &phone, &wait); err != nil {
		t.Fatalf("set phone fallback: %v", err)
	}

	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}

	status, err := svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if status.Phone != "" {
		t.Fatal("phone must not be revealed before the wait period")
	}

	if _, err := db.Exec(`UPDATE contact_request SET created_at = created_at - 120 WHERE id = ?`, result.RequestID); err != nil {
		t.Fatal(err)
	}
	status, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if status.Phone != phone {
		t.Fatalf("phone = %q, want %q", status.Phone, phone)
	}

	// Owner replies: the phone entry must disappear immediately.
	if _, err := svc.Reply(ctx, user.ID, result.RequestID, "已下来"); err != nil {
		t.Fatal(err)
	}
	status, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if status.Phone != "" {
		t.Fatal("phone must be hidden after reply")
	}
}

func TestPhoneFallbackDisabledAfterRequestCreated(t *testing.T) {
	ctx := context.Background()
	svc, _, vehStore, _, db, user, code := setup(t)

	phone := "13800138000"
	wait := 60
	vehicles, _ := vehStore.ListForUser(ctx, user.ID)
	vehicleID := vehicles[0].ID
	if _, err := vehStore.SetPhoneFallback(ctx, user.ID, vehicleID, true, &phone, &wait); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vehStore.SetPhoneFallback(ctx, user.ID, vehicleID, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE contact_request SET created_at = created_at - 120 WHERE id = ?`, result.RequestID); err != nil {
		t.Fatal(err)
	}
	status, err := svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if status.Phone != "" {
		t.Fatal("revoked authorization must hide the phone immediately")
	}
}

func TestWrongVisitorToken(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _, code := setup(t)
	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublicStatus(ctx, result.RequestID, "wrong"); !errors.Is(err, ErrBadToken) {
		t.Fatalf("error = %v, want ErrBadToken", err)
	}
}

func jobFromPayload(payload []byte) job.Job {
	return job.Job{Payload: payload}
}

func TestLocationSharingBetweenVisitorAndOwner(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, user, code := setup(t)

	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}
	acc := 8.0
	view, err := svc.VisitorShareLocation(ctx, result.RequestID, result.Token,
		22.543096, 114.057865, &acc, "我在车尾", 900)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 1 || view.Locations[0].Party != "visitor" {
		t.Fatalf("visitor share missing: %+v", view.Locations)
	}
	if view.Locations[0].Note != "我在车尾" {
		t.Fatalf("note = %q", view.Locations[0].Note)
	}

	// Owner asks the visitor to share; the visitor sees the request.
	ownerView, err := svc.OwnerRequestVisitorLocation(ctx, user.ID, result.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if ownerView.OwnerRequestedAt == nil {
		t.Fatal("owner request timestamp missing")
	}
	view, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if view.OwnerRequestedAt == nil {
		t.Fatal("visitor cannot see the owner's location request")
	}

	// Visitor asks the owner, then the owner shares.
	if _, err := svc.VisitorRequestOwnerLocation(ctx, result.RequestID, result.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OwnerShareLocation(ctx, user.ID, result.RequestID,
		22.540000, 114.050000, nil, "我在楼上马上下来", 900); err != nil {
		t.Fatal(err)
	}
	view, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 2 {
		t.Fatalf("locations = %d, want 2", len(view.Locations))
	}
	if view.VisitorRequestedAt == nil {
		t.Fatal("visitor request timestamp missing")
	}

	// Revoking only removes that side's position.
	view, err = svc.VisitorRevokeLocation(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 1 || view.Locations[0].Party != "owner" {
		t.Fatalf("after revoke: %+v", view.Locations)
	}

	// Closing the request invalidates every location immediately.
	if _, err := svc.Close(ctx, user.ID, result.RequestID); err != nil {
		t.Fatal(err)
	}
	view, err = svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 0 {
		t.Fatalf("locations after close: %+v", view.Locations)
	}
	if _, err := svc.VisitorShareLocation(ctx, result.RequestID, result.Token,
		22.5, 114.0, nil, "", 900); !errors.Is(err, ErrClosed) {
		t.Fatalf("share after close error = %v, want ErrClosed", err)
	}
}

func TestLocationShareExpires(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, db, _, code := setup(t)
	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VisitorShareLocation(ctx, result.RequestID, result.Token,
		22.5, 114.0, nil, "", 60); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE location_share SET expires_at = 1 WHERE request_id = ?`,
		result.RequestID); err != nil {
		t.Fatal(err)
	}
	view, err := svc.PublicStatus(ctx, result.RequestID, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 0 {
		t.Fatalf("expired location still visible: %+v", view.Locations)
	}
}

func TestNotifyTargetsUsesRegisteredPushTokens(t *testing.T) {
	ctx := context.Background()
	svc, _, _, fake, db, user, code := setup(t)

	now := int64(1_700_000_000)
	for _, token := range []string{"ExponentPushToken[owner-a]", "ExponentPushToken[owner-b]"} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO push_token(token, user_id, platform, created_at, updated_at)
			VALUES (?, ?, 'android', ?, ?)`, token, user.ID, now, now); err != nil {
			t.Fatal(err)
		}
	}

	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "挡住出口了")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(notifyPayload{RequestID: result.RequestID, Scope: "primary", Kind: "initial"})
	if err := svc.handleNotify(ctx, jobFromPayload(payload)); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if len(fake.sent) != 2 {
		t.Fatalf("notifier calls = %d, want 2 devices", len(fake.sent))
	}
	got := map[string]bool{}
	for _, msg := range fake.sent {
		got[msg.Token] = true
		if msg.UserID != user.ID || msg.Data["kind"] != "initial" || msg.RequestID != result.RequestID {
			t.Fatalf("unexpected message: %+v", msg)
		}
	}
	if !got["ExponentPushToken[owner-a]"] || !got["ExponentPushToken[owner-b]"] {
		t.Fatalf("tokens = %+v", got)
	}
}

func TestLastParkerBecomesPrimaryTarget(t *testing.T) {
	ctx := context.Background()
	svc, idStore, vehStore, _, db, user, code := setup(t)
	vehicles, err := vehStore.ListForUser(ctx, user.ID)
	if err != nil || len(vehicles) != 1 {
		t.Fatalf("vehicles: %v %d", err, len(vehicles))
	}
	vehicleID := vehicles[0].ID

	parker, _, _, err := idStore.Signup(ctx, "家人")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO vehicle_member(vehicle_id, user_id, role, created_at) VALUES (?, ?, 'member', ?)`,
		vehicleID, parker.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO parking_session(id, vehicle_id, user_id, status, started_at, floor_note, created_at, updated_at)
		VALUES ('sess_parker_01', ?, ?, 'active', ?, 'B1', ?, ?)`,
		vehicleID, parker.ID, 1_700_000_000, 1_700_000_000, 1_700_000_000); err != nil {
		t.Fatal(err)
	}

	result, err := svc.Create(ctx, code, "1.2.3.4", "挡路需要挪车", "")
	if err != nil {
		t.Fatal(err)
	}
	var strategyJSON string
	if err := db.QueryRow(`SELECT strategy FROM contact_request WHERE id = ?`,
		result.RequestID).Scan(&strategyJSON); err != nil {
		t.Fatal(err)
	}
	var strategy Strategy
	if err := json.Unmarshal([]byte(strategyJSON), &strategy); err != nil {
		t.Fatal(err)
	}
	if len(strategy.Primary) != 1 || strategy.Primary[0] != parker.ID {
		t.Fatalf("primary = %v, want last parker %s", strategy.Primary, parker.ID)
	}
	if len(strategy.Escalate) != 1 || strategy.Escalate[0] != user.ID {
		t.Fatalf("escalate = %v, want owner %s", strategy.Escalate, user.ID)
	}
}
