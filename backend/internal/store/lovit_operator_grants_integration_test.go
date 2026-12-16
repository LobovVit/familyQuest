package store

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lobov/familyquest/backend/internal/domain"
)

func TestLOVITOperatorBindingGrantsFamilyPolicy(t *testing.T) {
	raw := os.Getenv("FAMILYQUEST_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("disposable PostgreSQL required")
	}
	ctx := context.Background()
	root, err := Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	t.Chdir("../..")
	p := NewPlatform(root)
	if err = p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	role := "fq_sync_" + suffix
	ident := pgx.Identifier{role}.Sanitize()
	if _, err = root.pool.Exec(ctx, "create role "+ident+" login noinherit password 'disposable-role-pass'"); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	defer func() {
		_, _ = root.pool.Exec(ctx, "delete from fq_platform.lovit_sync_runtime where role_name=$1", role)
		for _, id := range ids {
			_, _ = root.pool.Exec(ctx, "delete from fq_platform.audit where family_id=$1", id)
			_, _ = root.pool.Exec(ctx, "delete from fq_platform.accounts where family_id=$1", id)
			_, _ = root.pool.Exec(ctx, "delete from fq_platform.families where id=$1", id)
			_, _ = root.pool.Exec(ctx, "drop schema "+schemaFor(id)+" cascade")
			_, _ = root.pool.Exec(ctx, "drop role "+roleFor(id))
		}
		_, _ = root.pool.Exec(ctx, "drop owned by "+ident+"; drop role "+ident)
	}()
	if err = p.ConfigureLOVITSync(ctx, role); err != nil {
		t.Fatal(err)
	}
	conn, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	conn.User = url.UserPassword(role, "disposable-role-pass")
	workerDB, err := Open(ctx, conn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer workerDB.Close()
	worker := NewPlatform(workerDB)
	if err = worker.CheckLOVITSyncRuntime(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		id, e := p.Provision(ctx, "Fixture", fmt.Sprintf("%d-%s@example.test", i, suffix), "long-password-test", "Parent", "739281", "fixture", false)
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	for i, id := range ids[:2] {
		schema := schemaFor(id)
		if ok, err := p.LOVITAutoBindCandidate(ctx, id); err != nil || ok {
			t.Fatal("not a manual-only fixture", ok, err)
		}
		if _, err = workerDB.pool.Exec(ctx, "select access_until from "+schema+".service_policy"); err == nil {
			t.Fatal("premature policy grant")
		}
		until := time.Now().UTC().Add(time.Hour)
		e := domain.LOVITEntitlement{ProductID: "familyquest", SubscriptionID: fmt.Sprint("sub_explicit_", i), SubjectRef: LOVITSubject(id), Access: "active", Paid: i == 0, ValidUntil: &until, Revision: 3, Features: map[string]bool{"children_unlimited": true}, EvaluatedAt: time.Now()}
		if i == 1 {
			e.Lifetime = true
			e.ValidUntil = nil
			e.Reason = "complimentary_lifetime"
			e.EvaluatedAt = time.Now().Add(-time.Minute).UTC().Truncate(time.Microsecond)
		}
		bind := func() error {
			if i == 0 {
				return p.BindLOVIT(ctx, id, e.SubscriptionID, "fixture")
			}
			return p.BindLOVITComplimentary(ctx, id, e, "fixture")
		}
		if err = bind(); err != nil {
			t.Fatal("bind", err)
		}
		if err = worker.ApplyLOVIT(ctx, id, e, "fixture"); err != nil {
			t.Fatal("first projection", err)
		}
		if _, err = workerDB.pool.Exec(ctx, "select pin_hash from "+schema+".participants"); err == nil {
			t.Fatal("worker can read PIN hash")
		}
		if _, err = root.pool.Exec(ctx, "revoke usage on schema "+schema+" from "+ident); err != nil {
			t.Fatal(err)
		}
		if err = bind(); err != nil {
			t.Fatal("same subscription replay", err)
		}
		if _, err = workerDB.pool.Exec(ctx, "select access_until from "+schema+".service_policy"); err != nil {
			t.Fatal("replay did not repair grant", err)
		}
		if err = worker.ApplyLOVIT(ctx, id, e, "fixture"); err != nil {
			t.Fatal("projection replay", err)
		}
		st, err := p.Subscription(ctx, id)
		if err != nil || !st.Access || !st.ChildrenUnlimited {
			t.Fatal("active entitlement not projected", err)
		}
		if st.Paid != (i == 0) || st.ComplimentaryLifetime != (i == 1) {
			t.Fatal("incorrect complimentary/paid split")
		}
		if i == 1 {
			e.EvaluatedAt = e.EvaluatedAt.Add(30 * time.Second)
			if err = worker.ApplyLOVIT(ctx, id, e, "fixture"); err != nil {
				t.Fatal("complimentary lease refresh", err)
			}
			refreshed, err := p.Subscription(ctx, id)
			if err != nil || refreshed.AccessUntil == nil || !refreshed.AccessUntil.Equal(e.EvaluatedAt.Add(10*time.Minute)) {
				t.Fatal("complimentary lease was not refreshed", err)
			}
		}
		e.Revision++
		e.Access = "expired"
		e.Paid = false
		e.Lifetime = false
		e.ValidUntil = nil
		if err = worker.ApplyLOVIT(ctx, id, e, "fixture"); err != nil {
			t.Fatal("revoke", err)
		}
		st, err = p.Subscription(ctx, id)
		if err != nil || st.Access || st.Paid {
			t.Fatal("revocation not projected", err)
		}
	}
	if _, err = workerDB.pool.Exec(ctx, "select access_until from "+schemaFor(ids[2])+".service_policy"); err == nil {
		t.Fatal("unrelated family exposed")
	}
}
