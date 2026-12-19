package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"parkqr/internal/backup"
	"parkqr/internal/contact"
	"parkqr/internal/identity"
	"parkqr/internal/job"
	"parkqr/internal/notify"
	"parkqr/internal/parking"
	"parkqr/internal/platform"
	"parkqr/internal/qrcode"
	"parkqr/internal/vehicle"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg := platform.LoadConfig()

	db, err := platform.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open database", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	enc, err := platform.NewCipher(db, cfg.Secret)
	if err != nil {
		slog.Error("init cipher", "err", err)
		os.Exit(1)
	}

	codes := qrcode.NewStore(db, cfg.PublicBaseURL)
	identityStore := identity.NewStore(db)
	vehicleStore := vehicle.NewStore(db, codes, enc)
	notifier := notify.New(db, cfg.NotifyMode, cfg.ExpoPushURL, cfg.ExpoAccessToken)
	contactService := contact.NewService(db, codes, notifier, enc,
		cfg.BlockedIPs, cfg.BlockedCodes)

	runner := job.NewRunner(db)
	contactService.RegisterJobs(runner)

	identityHandler := identity.NewHandler(identityStore)
	vehicleHandler := vehicle.NewHandler(vehicleStore)
	contactHandler := contact.NewHandler(contactService, notifier, cfg.TrustProxy)
	parkingHandler := parking.NewHandler(parking.NewStore(db))
	backupManager := backup.NewManager(db, cfg.BackupDir, cfg.BackupKeep)
	backupHandler := backup.NewHandler(backupManager, cfg.BackupInterval)

	auth := identityStore.RequireAuth
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		platform.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Identity
	mux.HandleFunc("POST /api/v1/devices", identityHandler.Signup)
	mux.HandleFunc("GET /api/v1/me", auth(identityHandler.Me))
	mux.HandleFunc("PATCH /api/v1/me", auth(identityHandler.UpdateMe))
	mux.HandleFunc("PUT /api/v1/me/push-token", auth(identityHandler.RegisterPushToken))
	mux.HandleFunc("DELETE /api/v1/me/push-token", auth(identityHandler.DeletePushToken))

	// Vehicles and short codes
	mux.HandleFunc("GET /api/v1/vehicles", auth(vehicleHandler.List))
	mux.HandleFunc("POST /api/v1/vehicles", auth(vehicleHandler.Create))
	mux.HandleFunc("GET /api/v1/vehicles/{vehicleId}", auth(vehicleHandler.Detail))
	mux.HandleFunc("PATCH /api/v1/vehicles/{vehicleId}", auth(vehicleHandler.Update))
	mux.HandleFunc("PUT /api/v1/vehicles/{vehicleId}/phone-fallback", auth(vehicleHandler.SetPhoneFallback))
	mux.HandleFunc("GET /api/v1/vehicles/{vehicleId}/qrcodes", auth(vehicleHandler.ListCodes))
	mux.HandleFunc("POST /api/v1/vehicles/{vehicleId}/qrcodes", auth(vehicleHandler.CreateCode))
	mux.HandleFunc("POST /api/v1/vehicles/{vehicleId}/qrcodes/rotate", auth(vehicleHandler.RotateCode))
	mux.HandleFunc("PATCH /api/v1/vehicles/{vehicleId}/qrcodes/{code}", auth(vehicleHandler.SetCodeStatus))

	// Owner contact inbox
	mux.HandleFunc("GET /api/v1/requests", auth(contactHandler.OwnerList))
	mux.HandleFunc("GET /api/v1/requests/{requestId}", auth(contactHandler.OwnerGet))
	mux.HandleFunc("POST /api/v1/requests/{requestId}/reply", auth(contactHandler.Reply))
	mux.HandleFunc("POST /api/v1/requests/{requestId}/close", auth(contactHandler.Close))
	mux.HandleFunc("POST /api/v1/requests/{requestId}/location", auth(contactHandler.OwnerShareLocation))
	mux.HandleFunc("DELETE /api/v1/requests/{requestId}/location", auth(contactHandler.OwnerRevokeLocation))
	mux.HandleFunc("POST /api/v1/requests/{requestId}/location-request", auth(contactHandler.OwnerRequestLocation))
	mux.HandleFunc("GET /api/v1/notifications", auth(contactHandler.Notifications))

	// Parking sessions, photos and offline sync
	mux.HandleFunc("POST /api/v1/parking/sessions", auth(parkingHandler.Create))
	mux.HandleFunc("GET /api/v1/parking/sessions", auth(parkingHandler.List))
	mux.HandleFunc("GET /api/v1/parking/sessions/{sessionId}", auth(parkingHandler.Get))
	mux.HandleFunc("PATCH /api/v1/parking/sessions/{sessionId}", auth(parkingHandler.Patch))
	mux.HandleFunc("POST /api/v1/parking/sessions/{sessionId}/photos", auth(parkingHandler.AddPhoto))
	mux.HandleFunc("GET /api/v1/parking/photos/{photoId}", auth(parkingHandler.Photo))
	mux.HandleFunc("DELETE /api/v1/parking/photos/{photoId}", auth(parkingHandler.DeletePhoto))

	// Database backups
	mux.HandleFunc("GET /api/v1/backups", auth(backupHandler.Status))
	mux.HandleFunc("POST /api/v1/backups", auth(backupHandler.Create))

	// Public visitor API
	mux.HandleFunc("GET /api/public/v1/codes/{code}", contactHandler.PublicCode)
	mux.HandleFunc("POST /api/public/v1/codes/{code}/requests", contactHandler.Create)
	mux.HandleFunc("GET /api/public/v1/requests/{requestId}", contactHandler.PublicStatus)
	mux.HandleFunc("GET /api/public/v1/requests/{requestId}/events", contactHandler.Events)
	mux.HandleFunc("POST /api/public/v1/requests/{requestId}/nudge", contactHandler.Nudge)
	mux.HandleFunc("POST /api/public/v1/requests/{requestId}/location", contactHandler.PublicShareLocation)
	mux.HandleFunc("DELETE /api/public/v1/requests/{requestId}/location", contactHandler.PublicRevokeLocation)
	mux.HandleFunc("POST /api/public/v1/requests/{requestId}/location-request", contactHandler.PublicRequestLocation)

	// Built visitor app (and dev fallback)
	mux.Handle("/", spaHandler(cfg.VisitorDir))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner.Start(ctx)
	backupManager.Run(ctx, cfg.BackupInterval)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           platform.Recover(platform.Logging(platform.CORS(mux))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		slog.Info("parkqr listening",
			"addr", cfg.Addr,
			"public_base_url", cfg.PublicBaseURL,
			"notify_mode", cfg.NotifyMode,
			"visitor_dir", cfg.VisitorDir,
			"backup_dir", cfg.BackupDir,
			"backup_interval", cfg.BackupInterval,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("listen", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown", "err", err)
	}
}

// spaHandler serves the built visitor app. Short-code paths fall back to
// index.html so the SPA can read the code from window.location, while missing
// assets still return 404.
func spaHandler(dir string) http.Handler {
	fileServer := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		clean := filepath.Clean("/" + r.URL.Path)
		if strings.HasPrefix(clean, "/p") {
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy",
				"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
					"img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		}

		rel := strings.TrimPrefix(clean, "/")
		if rel != "" {
			full := filepath.Join(dir, filepath.FromSlash(rel))
			if info, err := os.Stat(full); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		if clean == "/" || clean == "/p" || strings.HasPrefix(clean, "/p/") {
			if _, err := os.Stat(index); err != nil {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"code":"visitor_not_built","message":"路人端尚未构建：pnpm build:visitor"}`))
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, index)
			return
		}
		http.NotFound(w, r)
	})
}
