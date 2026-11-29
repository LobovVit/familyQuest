// Provisioner runs only on the private provisioning network, with operator DB credentials.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lobov/familyquest/backend/internal/domain"
	"github.com/lobov/familyquest/backend/internal/provisioning"
	"github.com/lobov/familyquest/backend/internal/store"
)

type registrar struct {
	platform *store.Platform
	coreRole string
	pilot    *provisioning.PilotReader
}

func (r registrar) RegisterFamily(ctx context.Context, issuer, subject string, input domain.FamilyRegistration) (int64, error) {
	if r.pilot == nil {
		return r.platform.RegisterFamily(ctx, issuer, subject, input, r.coreRole)
	}
	until, err := r.pilot.Until(ctx, issuer, subject)
	if err != nil {
		return 0, err
	}
	return r.platform.RegisterFamilyWithPilot(ctx, issuer, subject, input, r.coreRole, until)
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	role := os.Getenv("CORE_DATABASE_ROLE")
	if role == "" {
		log.Fatal("CORE_DATABASE_ROLE is required")
	}
	var pilot *provisioning.PilotReader
	if origin, key := os.Getenv("LOVIT_PILOT_ORIGIN"), os.Getenv("LOVIT_PILOT_SERVICE_KEY"); origin != "" || key != "" {
		pilot, err = provisioning.NewPilotReader(origin, key)
		if err != nil {
			log.Fatal(err)
		}
	}
	handler, err := provisioning.Handler(registrar{store.NewPlatform(db), role, pilot}, os.Getenv("OIDC_ISSUER"), os.Getenv("PROVISIONER_SHARED_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8083"
	}
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	go func() {
		log.Print("private family provisioner listening")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	end, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = server.Shutdown(end)
}
