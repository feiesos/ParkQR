package platform

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration. Every value has a working default so
// that `go run ./cmd/parkqr` works without extra setup.
type Config struct {
	Addr          string
	DBPath        string
	PublicBaseURL string
	VisitorDir    string

	Secret string

	NotifyMode      string
	ExpoPushURL     string
	ExpoAccessToken string

	BackupDir      string
	BackupInterval time.Duration
	BackupKeep     int

	TrustProxy   bool
	BlockedIPs   map[string]bool
	BlockedCodes map[string]bool
}

func LoadConfig() Config {
	return Config{
		Addr:          env("PARKQR_ADDR", ":8080"),
		DBPath:        env("PARKQR_DB_PATH", "data/parkqr.db"),
		PublicBaseURL: strings.TrimRight(env("PARKQR_PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		VisitorDir:    env("PARKQR_VISITOR_DIR", "../apps/visitor/dist"),
		Secret:        os.Getenv("PARKQR_SECRET"),
		// auto sends through Expo Push when a device registered a token, and
		// falls back to the local log otherwise. log never calls Expo.
		NotifyMode:      strings.ToLower(env("PARKQR_NOTIFY_MODE", "auto")),
		ExpoPushURL:     env("PARKQR_EXPO_PUSH_URL", "https://exp.host/--/api/v2/push/send"),
		ExpoAccessToken: strings.TrimSpace(os.Getenv("PARKQR_EXPO_ACCESS_TOKEN")),
		BackupDir:       env("PARKQR_BACKUP_DIR", "data/backups"),
		// 0 disables automatic snapshots.
		BackupInterval: time.Duration(intEnv("PARKQR_BACKUP_INTERVAL_HOURS", 24)) * time.Hour,
		BackupKeep:     intEnv("PARKQR_BACKUP_KEEP", 7),
		TrustProxy:     boolEnv("PARKQR_TRUST_PROXY", false),
		BlockedIPs:     csvSet(os.Getenv("PARKQR_BLOCKED_IPS")),
		BlockedCodes:   csvSet(os.Getenv("PARKQR_BLOCKED_CODES")),
	}
}

// VisitorURL returns the public scan URL for a short code.
func (c Config) VisitorURL(code string) string {
	return c.PublicBaseURL + "/p/" + code
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func boolEnv(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func intEnv(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func csvSet(raw string) map[string]bool {
	set := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			set[v] = true
		}
	}
	return set
}
