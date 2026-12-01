// Access is the public API gateway; the application origin stays private.
// Access — публичный шлюз API; основное приложение остаётся закрытым.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lobov/familyquest/backend/internal/access"
	"github.com/lobov/familyquest/backend/internal/buildinfo"
	"github.com/lobov/familyquest/backend/internal/httpapi"
	"github.com/lobov/familyquest/backend/internal/identity"
	"github.com/lobov/familyquest/backend/internal/provisioning"
	"github.com/lobov/familyquest/backend/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, e := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	catalog := store.NewPlatform(db)
	if e = catalog.CheckAccessRuntime(ctx); e != nil {
		log.Fatal(e)
	}
	gateway, e := access.New(catalog, os.Getenv("CORE_ORIGIN"), os.Getenv("ACCESS_SHARED_SECRET"), os.Getenv("CORS_ORIGIN"))
	if e != nil {
		log.Fatal(e)
	}
	if os.Getenv("OIDC_ISSUER") != "" || os.Getenv("OIDC_CLIENT_ID") != "" || os.Getenv("OIDC_CLIENT_SECRET") != "" || os.Getenv("OIDC_REDIRECT_URL") != "" {
		login, err := identity.New(ctx, identity.Config{Issuer: os.Getenv("OIDC_ISSUER"), ClientID: os.Getenv("OIDC_CLIENT_ID"), ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"), RedirectURL: os.Getenv("OIDC_REDIRECT_URL")})
		if err != nil {
			log.Fatal("configure OIDC: ", err)
		}
		if raw := os.Getenv("LOGIN_PORTAL_URL"); raw != "" {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
				log.Fatal("LOGIN_PORTAL_URL must be an HTTPS URL")
			}
			gateway.LoginPortalURL = raw
		}
		gateway.SSO = access.NewSSO(login, catalog)
		if path := os.Getenv("SSO_SESSION_FILE"); path != "" {
			sessions, err := identity.NewPersistentSessions(path)
			if err != nil {
				log.Fatal("SSO session storage: ", err)
			}
			gateway.SSO.Sessions = sessions
		}
	}
	if os.Getenv("PROVISIONER_ORIGIN") != "" || os.Getenv("PROVISIONER_SHARED_SECRET") != "" {
		if gateway.SSO == nil {
			log.Fatal("self registration requires OIDC")
		}
		if os.Getenv("PROVISIONER_SHARED_SECRET") == os.Getenv("ACCESS_SHARED_SECRET") {
			log.Fatal("provisioner requires a separate service secret")
		}
		client, e := provisioning.NewClient(os.Getenv("PROVISIONER_ORIGIN"), os.Getenv("PROVISIONER_SHARED_SECRET"))
		if e != nil {
			log.Fatal(e)
		}
		if origin, key := os.Getenv("LOVIT_PILOT_ORIGIN"), os.Getenv("LOVIT_PILOT_SERVICE_KEY"); origin != "" || key != "" {
			client.Pilot, e = provisioning.NewPilotReader(origin, key)
			if e != nil {
				log.Fatal(e)
			}
		}
		gateway.Registrar = client
	}
	if key := os.Getenv("LOVIT_READ_TOKEN"); key != "" {
		if gateway.SSO == nil {
			log.Fatal("LOVIT_READ_TOKEN requires OIDC")
		}
		gateway.Portal, e = access.NewPortalReader(catalog, os.Getenv("OIDC_ISSUER"), key)
		if e != nil {
			log.Fatal(e)
		}
	}
	if os.Getenv("TELEGRAM_ENABLED") == "true" {
		if gateway.SSO == nil {
			log.Fatal("Telegram Mini App requires OIDC Access mode")
		}
		portal, err := access.NewTelegramPortal(os.Getenv("TELEGRAM_PORTAL_ORIGIN"), os.Getenv("TELEGRAM_SERVICE_KEY"))
		if err != nil {
			log.Fatal(err)
		}
		accountURL := strings.TrimRight(os.Getenv("TELEGRAM_PORTAL_ORIGIN"), "/") + "/telegram"
		gateway.Telegram = access.NewTelegram(portal, catalog, os.Getenv("OIDC_ISSUER"), accountURL, gateway.SSO.Login.Secure())
		gateway.Telegram.Notifications = access.NewTelegramNotifications()
	}
	var outboxDone chan struct{}
	reportOutbox := func(value access.TelegramOutboxHeartbeat) {
		if err := access.WriteTelegramOutboxHeartbeat(access.TelegramOutboxHeartbeatPath, value); err != nil {
			log.Print("telegram outbox heartbeat unavailable")
		}
	}
	reportOutbox(access.TelegramOutboxHeartbeat{CheckedAt: time.Now().UTC(), State: "disabled"})
	if os.Getenv("TELEGRAM_OUTBOX_ENABLED") == "true" {
		if gateway.Telegram == nil || gateway.Telegram.Notifications == nil {
			log.Fatal("Telegram outbox requires Telegram Access mode")
		}
		outboxDone = make(chan struct{})
		go func() { defer close(outboxDone); gateway.RunTelegramOutbox(ctx, catalog, reportOutbox) }()
	}
	info := httpapi.VersionInfo{Version: buildinfo.Version, Commit: buildinfo.Commit, BuiltAt: buildinfo.BuiltAt, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	gateway.Version = &info
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/access/version" && r.Method == http.MethodGet {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(info)
			return
		}
		if r.URL.Path == "/api/health" && r.Method == http.MethodGet {
			c, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if db.Ping(c) != nil {
				http.Error(w, "unavailable", 503)
				return
			}
		}
		gateway.ServeHTTP(w, r)
	})
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8082"
	}
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	go func() {
		log.Printf("access version=%s commit=%s listening on %s", buildinfo.Version, buildinfo.Commit, addr)
		if e := server.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Fatal(e)
		}
	}()
	<-ctx.Done()
	end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(end)
	if outboxDone != nil {
		select {
		case <-outboxDone:
		case <-end.Done():
		}
	}
}
