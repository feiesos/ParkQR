// Package backup keeps timestamped copies of the SQLite database. The server
// is a single file, so `VACUUM INTO` gives a consistent snapshot without
// stopping the process.
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	filePrefix = "parkqr-"
	fileSuffix = ".db"
)

// Info describes one backup file.
type Info struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"`
}

// Manager creates and lists backups. It is safe for concurrent use because
// SQLite runs with a single connection; serialising snapshots avoids piling up
// VACUUM statements behind normal queries.
type Manager struct {
	db   *sql.DB
	dir  string
	keep int
	mu   sync.Mutex
}

func NewManager(db *sql.DB, dir string, keep int) *Manager {
	if keep <= 0 {
		keep = 7
	}
	return &Manager{db: db, dir: strings.TrimSpace(dir), keep: keep}
}

func (m *Manager) Keep() int { return m.keep }

// Snapshot writes a consistent copy of the database and prunes old files.
func (m *Manager) Snapshot(ctx context.Context) (Info, error) {
	if m.dir == "" {
		return Info{}, errors.New("没有配置备份目录")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return Info{}, fmt.Errorf("创建备份目录: %w", err)
	}
	name, path := m.nextPath(time.Now())
	// VACUUM INTO takes a path expression; parameter binding is not supported
	// by every SQLite build, so escape the single quotes instead.
	if _, err := m.db.ExecContext(ctx,
		`VACUUM INTO '`+strings.ReplaceAll(path, "'", "''")+`'`); err != nil {
		_ = os.Remove(path)
		return Info{}, fmt.Errorf("写入备份: %w", err)
	}
	info, err := statInfo(m.dir, name)
	if err != nil {
		return Info{}, err
	}
	m.pruneLocked()
	return info, nil
}

// List returns backups newest first.
func (m *Manager) List() ([]Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listLocked()
}

func (m *Manager) listLocked() ([]Info, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Info{}, nil
		}
		return nil, err
	}
	type entry struct {
		info Info
		mod  time.Time
	}
	kept := make([]entry, 0, len(entries))
	for _, dirEntry := range entries {
		if dirEntry.IsDir() {
			continue
		}
		name := dirEntry.Name()
		if !strings.HasPrefix(name, filePrefix) || !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		st, err := dirEntry.Info()
		if err != nil {
			continue
		}
		kept = append(kept, entry{
			info: Info{Name: name, SizeBytes: st.Size(), CreatedAt: st.ModTime().Unix()},
			mod:  st.ModTime(),
		})
	}
	// Sort by the full modification time, not the truncated second, so several
	// snapshots taken within the same second keep their real order.
	sort.Slice(kept, func(i, j int) bool {
		if !kept[i].mod.Equal(kept[j].mod) {
			return kept[i].mod.After(kept[j].mod)
		}
		return kept[i].info.Name > kept[j].info.Name
	})
	items := make([]Info, len(kept))
	for i := range kept {
		items[i] = kept[i].info
	}
	return items, nil
}

func (m *Manager) pruneLocked() {
	items, err := m.listLocked()
	if err != nil || len(items) <= m.keep {
		return
	}
	for _, item := range items[m.keep:] {
		if err := os.Remove(filepath.Join(m.dir, item.Name)); err != nil {
			slog.Warn("prune backup", "name", item.Name, "err", err)
		}
	}
}

// Run takes a snapshot immediately and then on every interval until ctx is
// cancelled. A non-positive interval disables automatic backups.
func (m *Manager) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 || m.dir == "" {
		return
	}
	go func() {
		m.runOnce(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.runOnce(ctx)
			}
		}
	}()
}

func (m *Manager) runOnce(ctx context.Context) {
	info, err := m.Snapshot(ctx)
	if err != nil {
		slog.Warn("database backup", "err", err)
		return
	}
	slog.Info("database backup", "name", info.Name, "size", info.SizeBytes)
}

// nextPath returns a name that does not exist yet; backups made within the
// same second get a numeric suffix instead of overwriting each other.
func (m *Manager) nextPath(now time.Time) (string, string) {
	base := filePrefix + now.Format("20060102-150405")
	for i := 1; i < 100; i++ {
		name := base + fileSuffix
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", base, i, fileSuffix)
		}
		path := filepath.Join(m.dir, name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return name, path
		}
	}
	// Extremely unlikely: fall back to nanoseconds.
	name := fmt.Sprintf("%s-%d%s", base, now.UnixNano(), fileSuffix)
	return name, filepath.Join(m.dir, name)
}

func statInfo(dir, name string) (Info, error) {
	full := filepath.Join(dir, name)
	info, err := os.Stat(full)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Name:      name,
		SizeBytes: info.Size(),
		CreatedAt: info.ModTime().Unix(),
	}, nil
}
