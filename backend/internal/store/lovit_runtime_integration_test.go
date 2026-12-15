package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lobov/familyquest/backend/internal/application"
	"github.com/lobov/familyquest/backend/internal/domain"
	"github.com/lobov/familyquest/backend/internal/lovit"
)

func TestLOVITWorkerLeastPrivilegeIncludesFutureFamilies(t *testing.T) {
	raw := os.Getenv("FAMILYQUEST_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("disposable PostgreSQL required")
	}
	ctx := context.Background()
	db, err := Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Chdir("../..")
	p := NewPlatform(db)
	if err = p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.CheckLOVITSyncRuntime(ctx); err == nil {
		t.Fatal("bootstrap role accepted as worker")
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	core, syncRole, accessRole := "fq_core_"+suffix, "fq_sync_"+suffix, "fq_access_"+suffix
	for _, role := range []string{core, syncRole, accessRole} {
		if _, err = db.pool.Exec(ctx, "create role "+pgx.Identifier{role}.Sanitize()+" login noinherit password 'disposable-role-pass'"); err != nil {
			t.Fatal(err)
		}
	}
	var family int64
	defer func() {
		_, _ = db.pool.Exec(ctx, `delete from fq_platform.lovit_sync_runtime where role_name=$1`, syncRole)
		_, _ = db.pool.Exec(ctx, `update fq_platform.lovit_event_cursor set cursor=0 where singleton and cursor=1`)
		if family != 0 {
			_, _ = db.pool.Exec(ctx, `delete from fq_platform.audit where family_id=$1`, family)
			_, _ = db.pool.Exec(ctx, `delete from fq_platform.accounts where family_id=$1`, family)
			_, _ = db.pool.Exec(ctx, `delete from fq_platform.families where id=$1`, family)
			_, _ = db.pool.Exec(ctx, "drop schema "+pgx.Identifier{schemaFor(family)}.Sanitize()+" cascade")
			_, _ = db.pool.Exec(ctx, "drop role "+pgx.Identifier{roleFor(family)}.Sanitize())
		}
		for _, role := range []string{syncRole, core, accessRole} {
			name := pgx.Identifier{role}.Sanitize()
			_, _ = db.pool.Exec(ctx, "drop owned by "+name+"; drop role "+name)
		}
	}()
	if err = p.ConfigureCore(ctx, core); err != nil {
		t.Fatal(err)
	}
	if err = p.ConfigureAccess(ctx, accessRole); err != nil {
		t.Fatal(err)
	}
	if err = p.ConfigureLOVITSync(ctx, syncRole); err != nil {
		t.Fatal(err)
	}
	if err = p.ConfigureLOVITSync(ctx, syncRole); err != nil {
		t.Fatal("repeat grant:", err)
	}
	family, err = p.RegisterFamily(ctx, "https://id.example.test", "worker-"+suffix, domain.FamilyRegistration{Name: "Тестовая", ParentName: "Мама", PIN: "739281"}, core)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(accessRole, "disposable-role-pass")
	accessDB, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer accessDB.Close()
	if eligible, err := NewPlatform(accessDB).LOVITAutoBindCandidate(ctx, family); err != nil || !eligible {
		t.Fatal("read-only Access eligibility", eligible, err)
	}
	u.User = url.UserPassword(syncRole, "disposable-role-pass")
	workerDB, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer workerDB.Close()
	worker := NewPlatform(workerDB)
	if err = worker.CheckLOVITSyncRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = worker.LOVITEventCursor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.AdvanceLOVITEventCursor(ctx, 0); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(time.Hour)
	e := domain.LOVITEntitlement{ProductID: "familyquest", SubscriptionID: "sub_least_privilege", SubjectRef: LOVITSubject(family), Access: "active", Paid: true, ValidUntil: &until, Revision: 3, Features: map[string]bool{"children_unlimited": true}, EvaluatedAt: time.Now()}
	var revoked atomic.Bool
	key := strings.Repeat("fixture", 6)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/events":
			list := []domain.LOVITEvent{}
			if r.Method != "GET" {
				w.WriteHeader(405)
				return
			}
			if r.URL.Query().Get("after") == "0" {
				list = append(list, domain.LOVITEvent{ID: 1, SubscriptionID: e.SubscriptionID, Revision: e.Revision, SubjectRef: e.SubjectRef})
			}
			_ = json.NewEncoder(w).Encode(list)
		case "/v1/entitlements/check":
			var in struct {
				SubjectRef string `json:"subjectRef"`
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.SubjectRef != e.SubjectRef {
				w.WriteHeader(400)
				return
			}
			value := e
			if revoked.Load() {
				value.Revision++
				value.Access = "expired"
				value.Paid = false
				value.ValidUntil = nil
			}
			_ = json.NewEncoder(w).Encode(value)
		default:
			w.WriteHeader(404)
		}
	}))
	defer source.Close()
	reader, err := lovit.New(source.URL, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = application.DiscoverLOVIT(ctx, worker, reader, "fixture"); err != nil {
		t.Fatal("paid projection:", err)
	}
	if err = application.DiscoverLOVIT(ctx, worker, reader, "fixture"); err != nil {
		t.Fatal("event replay", err)
	}

	bindings, err := worker.LOVITBindings(ctx, 0)
	if err != nil || len(bindings) == 0 {
		t.Fatal("binding scan", len(bindings), err)
	}
	sub, err := p.Subscription(ctx, family)
	if err != nil || !sub.Access || !sub.Paid || !sub.ChildrenUnlimited {
		t.Fatal("paid access", sub, err)
	}
	revoked.Store(true)
	if count, err := application.SyncPass(ctx, worker, reader, "fixture"); err != nil || count != 1 {
		t.Fatal("revoke", count, err)
	}

	sub, err = p.Subscription(ctx, family)
	if err != nil || sub.Access || sub.Paid || sub.ActiveChildren != 1 {
		t.Fatal("revocation or child lost", sub, err)
	}
	for _, statement := range []string{
		"select password_hash from fq_platform.accounts",
		"select subject from fq_platform.identities",
		"select amount_minor from fq_platform.payments",
		"select pin_hash from " + pgx.Identifier{schemaFor(family)}.Sanitize() + ".participants",
		"update fq_platform.families set status='suspended'",
		"update " + pgx.Identifier{schemaFor(family)}.Sanitize() + ".service_policy set owner_participant_id=0",
		"delete from fq_platform.lovit_bindings",
	} {
		if _, err := workerDB.pool.Exec(ctx, statement); err == nil {
			t.Fatal("worker can run:", statement)
		}
	}
}
