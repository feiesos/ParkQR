package parking

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"path/filepath"
	"testing"

	"parkqr/internal/identity"
	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
	"parkqr/internal/vehicle"
)

func setup(t *testing.T) (*Store, *identity.Store, *vehicle.Store, identity.User, string) {
	t.Helper()
	db, err := platform.Open(filepath.Join(t.TempDir(), "test.db"))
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
	ctx := context.Background()
	user, _, _, err := idStore.Signup(ctx, "测试机")
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := vehStore.Create(ctx, user.ID, "粤B12345", "")
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(db), idStore, vehStore, user, v.ID
}

func TestCreateSyncAndEnd(t *testing.T) {
	ctx := context.Background()
	store, _, _, user, vehicleID := setup(t)
	lat, lng := 22.543096, 114.057865
	acc := 12.5

	s, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID:        "sess_test_0001",
		VehicleID: vehicleID,
		StartedAt: 1_700_000_000,
		FloorNote: "B2 靠近电梯",
		Latitude:  &lat,
		Longitude: &lng,
		Accuracy:  &acc,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.Status != "active" || s.FloorNote != "B2 靠近电梯" || s.Latitude == nil {
		t.Fatalf("unexpected session: %+v", s)
	}
	if s.MaskedPlate != "粤B***45" {
		t.Fatalf("masked plate = %s", s.MaskedPlate)
	}

	// Replaying the same offline payload must not create a duplicate.
	again, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID:        "sess_test_0001",
		VehicleID: vehicleID,
		StartedAt: 1_700_000_000,
		FloorNote: "B2 靠近电梯（更新）",
		Latitude:  &lat,
		Longitude: &lng,
	})
	if err != nil {
		t.Fatalf("resync: %v", err)
	}
	if again.FloorNote != "B2 靠近电梯（更新）" {
		t.Fatalf("resync did not update: %+v", again)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(1) FROM parking_session WHERE id = ?`, s.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rows = %d, want 1", count)
	}

	// Ending twice keeps the earliest end time.
	ended1, err := store.Patch(ctx, user.ID, s.ID, Patch{Status: strPtr("ended"), EndedAt: int64Ptr(1_700_000_500)})
	if err != nil {
		t.Fatal(err)
	}
	ended2, err := store.Patch(ctx, user.ID, s.ID, Patch{Status: strPtr("ended"), EndedAt: int64Ptr(1_700_000_900)})
	if err != nil {
		t.Fatal(err)
	}
	if ended1.EndedAt == nil || ended2.EndedAt == nil || *ended2.EndedAt != 1_700_000_500 {
		t.Fatalf("end times: %v %v", ended1.EndedAt, ended2.EndedAt)
	}

	// A stale "active" replay after ending must not resurrect the session.
	replay, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID:        s.ID,
		VehicleID: vehicleID,
		StartedAt: 1_700_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if replay.Status != "ended" {
		t.Fatalf("stale replay revived session: %+v", replay)
	}

	// Patching back to "active" is also ignored once a session has ended.
	reopen, err := store.Patch(ctx, user.ID, s.ID, Patch{Status: strPtr("active")})
	if err != nil {
		t.Fatal(err)
	}
	if reopen.Status != "ended" || reopen.EndedAt == nil {
		t.Fatalf("ended session was reopened: %+v", reopen)
	}
}

func TestStartingNewSessionEndsPreviousActive(t *testing.T) {
	ctx := context.Background()
	store, _, _, user, vehicleID := setup(t)

	first, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_first_0001", VehicleID: vehicleID, StartedAt: 1_700_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_second_001", VehicleID: vehicleID, StartedAt: 1_700_000_100,
	}); err != nil {
		t.Fatal(err)
	}
	old, err := store.Get(ctx, user.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != "ended" || old.EndedAt == nil {
		t.Fatalf("previous session not ended: %+v", old)
	}
}

func TestPhotoLifecycle(t *testing.T) {
	ctx := context.Background()
	store, _, _, user, vehicleID := setup(t)
	s, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_photo_001", VehicleID: vehicleID, StartedAt: 1_700_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	photo, err := store.AddPhoto(ctx, user.ID, s.ID, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if photo.URL == "" {
		t.Fatal("photo URL is empty")
	}
	got, contentType, err := store.Photo(ctx, user.ID, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "image/jpeg" || len(got) == 0 {
		t.Fatalf("photo = %d bytes, %s", len(got), contentType)
	}
	full, err := store.Get(ctx, user.ID, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Photos) != 1 {
		t.Fatalf("photos = %d, want 1", len(full.Photos))
	}
	if err := store.DeletePhoto(ctx, user.ID, photo.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Photo(ctx, user.ID, photo.ID); err == nil {
		t.Fatal("deleted photo is still readable")
	}
}

func TestNonMemberCannotRead(t *testing.T) {
	ctx := context.Background()
	store, idStore, _, _, vehicleID := setup(t)
	other, _, _, err := idStore.Signup(ctx, "别人")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrUpdate(ctx, other.ID, CreateInput{
		ID: "sess_other_001", VehicleID: vehicleID, StartedAt: 1_700_000_000,
	}); err != ErrNotFound {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

func TestRejectsBadCoordinates(t *testing.T) {
	ctx := context.Background()
	store, _, _, user, vehicleID := setup(t)
	lat, lng := 122.0, 114.0
	if _, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_bad_00001", VehicleID: vehicleID, StartedAt: 1_700_000_000,
		Latitude: &lat, Longitude: &lng,
	}); err == nil {
		t.Fatal("expected coordinate validation error")
	}
}

func TestFeeSnapshotRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, _, _, user, vehicleID := setup(t)

	fee := &Fee{
		Name:          "万象城 B2",
		FreeMinutes:   30,
		UnitMinutes:   60,
		PriceCents:    600,
		DailyCapCents: 4000,
		Note:          "夜间 10 元",
	}
	s, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_fee_000001", VehicleID: vehicleID, StartedAt: 1_700_000_000, Fee: fee,
	})
	if err != nil {
		t.Fatalf("create with fee: %v", err)
	}
	if s.Fee == nil || s.Fee.Name != "万象城 B2" || s.Fee.PriceCents != 600 {
		t.Fatalf("fee not stored: %+v", s.Fee)
	}

	list, err := store.List(ctx, user.ID, vehicleID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Fee == nil || list[0].Fee.DailyCapCents != 4000 {
		t.Fatalf("fee missing from list: %+v", list)
	}

	updated, err := store.Patch(ctx, user.ID, s.ID, Patch{Fee: &Fee{
		Name: "万象城 B2", FreeMinutes: 15, UnitMinutes: 30, PriceCents: 300,
	}})
	if err != nil {
		t.Fatalf("patch fee: %v", err)
	}
	if updated.Fee == nil || updated.Fee.FreeMinutes != 15 || updated.Fee.DailyCapCents != 0 {
		t.Fatalf("fee not patched: %+v", updated.Fee)
	}

	if _, err := store.CreateOrUpdate(ctx, user.ID, CreateInput{
		ID: "sess_fee_000002", VehicleID: vehicleID, StartedAt: 1_700_000_000,
		Fee: &Fee{Name: "", UnitMinutes: 60},
	}); err == nil {
		t.Fatal("expected empty fee name to be rejected")
	}
}

func int64Ptr(v int64) *int64 { return &v }
func strPtr(v string) *string { return &v }
