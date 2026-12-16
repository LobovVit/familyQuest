// Operator manages the product registry through stdin, never command-line secrets.
// Оператор управляет реестром пилота через stdin, без секретов в аргументах.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/lobov/familyquest/backend/internal/lovit"
	"github.com/lobov/familyquest/backend/internal/store"
	"io"
	"os"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: operator bind-lovit|bind-lovit-complimentary|sync-lovit|migrate|notification-status|provision|claim-legacy|registry|payment|refund|suspend|resume|reset-account|bind-identity|grant-runtime|grant-core|grant-access|grant-lovit-sync < input.json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, e := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		return e
	}
	defer db.Close()
	p := store.NewPlatform(db)
	cmd := os.Args[1]
	if cmd == "migrate" {
		if e = p.Migrate(ctx); e != nil {
			return e
		}
		return p.MigrateFamilies(ctx)
	}
	decode := func(v any) error {
		d := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20))
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			return err
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return fmt.Errorf("expected exactly one JSON document")
		}
		return nil
	}
	switch cmd {
	case "bind-lovit", "bind-lovit-complimentary", "sync-lovit":
		var in struct {
			FamilyID                 int64
			SubscriptionID, Operator string
		}
		if e = decode(&in); e != nil {
			return e
		}
		if cmd == "bind-lovit" {
			return p.BindLOVIT(ctx, in.FamilyID, in.SubscriptionID, in.Operator)
		}
		subscription := in.SubscriptionID
		if cmd == "sync-lovit" {
			var err error
			subscription, err = p.LOVITBinding(ctx, in.FamilyID)
			if err != nil {
				return err
			}
		}
		client, err := lovit.New(os.Getenv("LOVIT_ORIGIN"), os.Getenv("LOVIT_ENTITLEMENT_TOKEN"))
		if err != nil {
			return err
		}
		rights, err := client.Check(ctx, store.LOVITSubject(in.FamilyID), subscription)
		if err != nil {
			return err
		}
		if cmd == "bind-lovit-complimentary" {
			if err := p.BindLOVITComplimentary(ctx, in.FamilyID, rights, in.Operator); err != nil {
				return err
			}
		}
		return p.ApplyLOVIT(ctx, in.FamilyID, rights, in.Operator)

	case "notification-status":
		var in struct{ FamilyID int64 }
		if e = decode(&in); e != nil {
			return e
		}
		if in.FamilyID <= 0 {
			return fmt.Errorf("positive familyId required")
		}
		repo, e := p.Family(ctx, in.FamilyID)
		if e != nil {
			return e
		}
		v, e := repo.NotificationStatus(ctx)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(v)
	case "bind-identity":
		var in struct {
			Issuer, Subject, Operator string
			FamilyID                  int64
		}
		if e = decode(&in); e != nil {
			return e
		}
		return p.BindIdentity(ctx, in.Issuer, in.Subject, in.FamilyID, in.Operator)
	case "provision", "claim-legacy":
		var in struct{ Name, Email, Password, Parent, PIN, Operator string }
		if e = decode(&in); e != nil {
			return e
		}
		id, e := p.Provision(ctx, in.Name, in.Email, in.Password, in.Parent, in.PIN, in.Operator, cmd == "claim-legacy")
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]int64{"familyId": id})
	case "registry":
		var in struct{ Offset int }
		if e = decode(&in); e != nil {
			return e
		}
		if in.Offset < 0 {
			return fmt.Errorf("offset must be nonnegative")
		}
		v, e := p.Registry(ctx, in.Offset)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(v)
	case "grant-runtime", "grant-core", "grant-access", "grant-lovit-sync":
		var in struct{ Role string }
		if e = decode(&in); e != nil {
			return e
		}
		if cmd == "grant-core" {
			return p.ConfigureCore(ctx, in.Role)
		}
		if cmd == "grant-access" {
			return p.ConfigureAccess(ctx, in.Role)
		}
		if cmd == "grant-lovit-sync" {
			return p.ConfigureLOVITSync(ctx, in.Role)
		}
		return p.ConfigureRuntime(ctx, in.Role)
	case "reset-account":
		var in struct{ Email, Password, Operator string }
		if e = decode(&in); e != nil {
			return e
		}
		return p.ResetAccount(ctx, in.Email, in.Password, in.Operator)
	case "refund":
		var in struct{ Reference, Operator string }
		if e = decode(&in); e != nil {
			return e
		}
		return p.RefundPayment(ctx, in.Reference, in.Operator)
	case "payment":
		var in store.ManualPayment
		if e = decode(&in); e != nil {
			return e
		}
		return p.RecordPayment(ctx, in)
	case "suspend", "resume":
		var in struct {
			FamilyID int64
			Operator string
		}
		if e = decode(&in); e != nil {
			return e
		}
		return p.Suspend(ctx, in.FamilyID, cmd == "suspend", in.Operator)
	}
	return fmt.Errorf("unknown command")
}
