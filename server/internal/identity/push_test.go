package identity

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"parkqr/internal/platform"
)

func setupPushStore(t *testing.T) (*Store, func() string) {
	t.Helper()
	db, err := platform.Open(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	store := NewStore(db)
	ctx := context.Background()
	user, _, _, err := store.Signup(ctx, "手机")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	return store, func() string { return user.ID }
}

func TestRegisterAndDeletePushToken(t *testing.T) {
	store, userID := setupPushStore(t)
	ctx := context.Background()
	token := "ExponentPushToken[abc123]"

	platformName, err := store.RegisterPushToken(ctx, userID(), token, "Android")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if platformName != "android" {
		t.Fatalf("platform = %q, want android", platformName)
	}

	// Another user registering the same token takes it over.
	other, _, _, err := store.Signup(ctx, "另一台")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterPushToken(ctx, other.ID, token, "ios"); err != nil {
		t.Fatalf("re-register: %v", err)
	}
	deleted, err := store.DeletePushToken(ctx, userID(), token)
	if err != nil {
		t.Fatal(err)
	}
	if deleted {
		t.Fatal("old owner must not be able to delete the moved token")
	}
	deleted, err = store.DeletePushToken(ctx, other.ID, token)
	if err != nil || !deleted {
		t.Fatalf("delete by new owner = %v, %v", deleted, err)
	}
	// Second delete is an idempotent no-op.
	deleted, err = store.DeletePushToken(ctx, other.ID, token)
	if err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
}

func TestPushTokenValidation(t *testing.T) {
	store, userID := setupPushStore(t)
	ctx := context.Background()

	if _, err := store.RegisterPushToken(ctx, userID(), "not-a-token", "android"); !errors.Is(err, ErrInvalidPushToken) {
		t.Fatalf("bad token error = %v", err)
	}
	if _, err := store.RegisterPushToken(ctx, userID(), "ExponentPushToken[abc]", "web"); !errors.Is(err, ErrInvalidPushSource) {
		t.Fatalf("bad platform error = %v", err)
	}
	if _, err := store.RegisterPushToken(ctx, userID(), "ExpoPushToken[abc]", "ios"); err != nil {
		t.Fatalf("ExpoPushToken prefix should be accepted: %v", err)
	}
}

func TestUpdateMeNickname(t *testing.T) {
	store, userID := setupPushStore(t)
	ctx := context.Background()
	nickname := "新昵称"
	updated, err := store.UpdateMe(ctx, userID(), &nickname)
	if err != nil {
		t.Fatalf("update me: %v", err)
	}
	if updated.Nickname != nickname {
		t.Fatalf("nickname = %q, want %q", updated.Nickname, nickname)
	}
}
