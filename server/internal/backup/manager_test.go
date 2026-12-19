package backup

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"parkqr/internal/platform"

	_ "modernc.org/sqlite"
)

func TestSnapshotPrunesOldFiles(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := platform.Open(filepath.Join(root, "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mgr := NewManager(db, filepath.Join(root, "backups"), 2)
	var last Info
	for i := 0; i < 3; i++ {
		last, err = mgr.Snapshot(ctx)
		if err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
		if last.SizeBytes <= 0 {
			t.Fatalf("backup %d is empty", i)
		}
	}

	items, err := mgr.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("kept %d backups, want 2: %+v", len(items), items)
	}
	if items[0].Name != last.Name {
		t.Fatalf("newest backup = %s, want %s", items[0].Name, last.Name)
	}

	// The snapshot must be a usable database, not an empty file.
	copyDB, err := sql.Open("sqlite", filepath.Join(root, "backups", items[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var migrations int
	if err := copyDB.QueryRow(`SELECT COUNT(1) FROM schema_migration`).Scan(&migrations); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if migrations == 0 {
		t.Fatal("snapshot has no migrations")
	}
}

func TestListWithoutDirectory(t *testing.T) {
	items, err := NewManager(nil, filepath.Join(t.TempDir(), "missing"), 7).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d, want 0", len(items))
	}
}
