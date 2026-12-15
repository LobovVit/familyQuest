package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/lobov/familyquest/backend/internal/domain"
	"github.com/lobov/familyquest/backend/internal/lovit"
)

func TestLOVITProjectionPreservesLegacyAndSeparatesPayments(t *testing.T) {
	raw := os.Getenv("FAMILYQUEST_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("dedicated disposable database required")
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
	ids := []int64{}
	defer func() {
		for _, id := range ids {
			_, _ = root.pool.Exec(ctx, `delete from fq_platform.audit where family_id=$1`, id)
			_, _ = root.pool.Exec(ctx, `delete from fq_platform.payments where family_id=$1`, id)
			_, _ = root.pool.Exec(ctx, `delete from fq_platform.accounts where family_id=$1`, id)
			_, _ = root.pool.Exec(ctx, `delete from fq_platform.families where id=$1`, id)
			_, _ = root.pool.Exec(ctx, "drop schema "+schemaFor(id)+" cascade")
			_, _ = root.pool.Exec(ctx, "drop role "+roleFor(id))
		}
	}()
	for i := 0; i < 5; i++ {
		id, e := p.Provision(ctx, fmt.Sprint("Family", i), fmt.Sprint(i, suffix, "@example.test"), "long-password-test", "Parent", "739281", "test", false)
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	// Existing permanent grant must remain unchanged and cannot be opted into paid billing.
	if _, err = root.pool.Exec(ctx, "update "+schemaFor(ids[1])+".service_policy set access_until=null"); err != nil {
		t.Fatal(err)
	}
	if err = p.BindLOVIT(ctx, ids[1], "sub_permanent", "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("permanent migrated", err)
	}
	legacy, err := p.Subscription(ctx, ids[1])
	if err != nil || legacy.AccessUntil != nil || legacy.BillingManaged || !legacy.Access {
		t.Fatal("legacy changed", err)
	}
	payment := ManualPayment{FamilyID: ids[2], Reference: "history-" + suffix, AmountMinor: 10000, Currency: "RUB", StartsAt: time.Now().Add(-time.Minute), EndsAt: time.Now().Add(time.Hour), ChildLimit: 3, Operator: "test"}
	if err = p.RecordPayment(ctx, payment); err != nil {
		t.Fatal(err)
	}
	if err = p.BindLOVIT(ctx, ids[2], "sub_history", "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("existing payment migrated", err)
	}
	family := ids[0]
	if err = p.BindLOVIT(ctx, family, "sub_paid", "test"); err != nil {
		t.Fatal(err)
	}
	if err = p.BindLOVIT(ctx, family, "sub_paid", "test"); err != nil {
		t.Fatal("binding retry", err)
	}
	if err = p.BindLOVIT(ctx, family, "sub_other", "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("binding reassigned", err)
	}
	until := time.Now().Add(2 * time.Hour).Truncate(time.Microsecond)
	rights := lovit.Entitlement{ProductID: "familyquest", SubscriptionID: "sub_paid", SubjectRef: LOVITSubject(family), Access: "active", Paid: true, ValidUntil: &until, Revision: 1, Features: map[string]bool{"children_unlimited": true}, EvaluatedAt: time.Now()}
	if err = p.ApplyLOVIT(ctx, family, rights, "test"); err != nil {
		t.Fatal(err)
	}
	sub, err := p.Subscription(ctx, family)
	if err != nil || !sub.Paid || !sub.ChildrenUnlimited || !sub.BillingManaged || !sub.Access {
		t.Fatal("projection", sub, err)
	}
	f, err := p.Family(ctx, family)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err = f.CreateParticipant(ctx, Participant{Name: fmt.Sprint("Child", i), Role: domain.RoleChild}, "739281"); err != nil {
			t.Fatal("unlimited child count", err)
		}
	}
	wrong := rights
	wrong.SubjectRef = LOVITSubject(ids[1])
	if err = p.ApplyLOVIT(ctx, family, wrong, "test"); err == nil {
		t.Fatal("cross family")
	}
	stale := rights
	stale.Revision = 0
	if err = p.ApplyLOVIT(ctx, family, stale, "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale replay", err)
	}
	longer := until.Add(24 * time.Hour)
	same := rights
	same.ValidUntil = &longer
	if err = p.ApplyLOVIT(ctx, family, same, "test"); err != nil {
		t.Fatal(err)
	}
	sub, err = p.Subscription(ctx, family)
	if err != nil || !sub.AccessUntil.Equal(until) {
		t.Fatal("same revision extended access", err)
	}
	var count int
	if err = root.pool.QueryRow(ctx, `select count(*) from fq_platform.payments where family_id=$1`, family).Scan(&count); err != nil || count != 0 {
		t.Fatal("payment duplicated", count, err)
	}
	payment.FamilyID = family
	payment.Reference = "dual-" + suffix
	if err = p.RecordPayment(ctx, payment); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("dual billing accepted", err)
	}
	rights.Revision = 2
	rights.Access = "expired"
	rights.Paid = false
	rights.ValidUntil = nil
	if err = p.ApplyLOVIT(ctx, family, rights, "test"); err != nil {
		t.Fatal(err)
	}
	sub, err = p.Subscription(ctx, family)
	if err != nil || sub.Access || sub.Paid || sub.ActiveChildren != 4 {
		t.Fatal("revocation lost profiles or failed", sub, err)
	}
	if _, err = f.CreateParticipant(ctx, Participant{Name: "No access", Role: domain.RoleChild}, "739281"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("expired writes allowed", err)
	}
	// A current trial may be cut over only after verified complimentary rights.
	grantFamily := ids[3]
	pilot := time.Now().Add(time.Hour)
	if _, err = root.pool.Exec(ctx, "update "+schemaFor(grantFamily)+".service_policy set access_until=$1", pilot); err != nil {
		t.Fatal(err)
	}
	if err = p.BindLOVIT(ctx, grantFamily, "sub_grant", "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("ordinary binding replaced trial", err)
	}
	grant := lovit.Entitlement{ProductID: "familyquest", SubjectRef: LOVITSubject(grantFamily), SubscriptionID: "sub_grant", Access: "active", Reason: "complimentary_lifetime", Lifetime: true, Revision: 2, Features: map[string]bool{"children_unlimited": true}, EvaluatedAt: time.Now().Add(-time.Minute).Truncate(time.Microsecond)}
	offFamily := grant
	offFamily.SubjectRef = LOVITSubject(ids[1])
	if err = p.BindLOVITComplimentary(ctx, grantFamily, offFamily, "test"); err == nil {
		t.Fatal("foreign grant accepted")
	}
	if err = p.BindLOVITComplimentary(ctx, grantFamily, grant, "test"); err != nil {
		t.Fatal(err)
	}
	if err = p.ApplyLOVIT(ctx, grantFamily, grant, "test"); err != nil {
		t.Fatal(err)
	}
	first, err := p.Subscription(ctx, grantFamily)
	paid, paidErr := p.Paid(ctx, grantFamily)
	if err != nil || paidErr != nil || paid || first.Paid || !first.ComplimentaryLifetime || !first.Access || !first.ChildrenUnlimited || first.AccessUntil == nil || !first.AccessUntil.Equal(grant.EvaluatedAt.Add(10*time.Minute)) {
		t.Fatal("complimentary grant became a payment or did not project", first, paid, err, paidErr)
	}
	grant.EvaluatedAt = grant.EvaluatedAt.Add(30 * time.Second)
	if err = p.ApplyLOVIT(ctx, grantFamily, grant, "test"); err != nil {
		t.Fatal(err)
	}
	refreshed, err := p.Subscription(ctx, grantFamily)
	if err != nil || refreshed.AccessUntil == nil || !refreshed.AccessUntil.After(*first.AccessUntil) {
		t.Fatal("fresh same-revision lease not renewed", err)
	}
	revoked := grant
	revoked.Access = "suspended"
	revoked.Revision++
	if err = p.ApplyLOVIT(ctx, grantFamily, revoked, "test"); err != nil {
		t.Fatal(err)
	}
	if err = p.ApplyLOVIT(ctx, grantFamily, grant, "test"); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale grant restored on revoke", err)
	}
	revokedState, err := p.Subscription(ctx, grantFamily)
	if err != nil || revokedState.Access || revokedState.Paid || revokedState.ChildrenUnlimited || revokedState.ComplimentaryLifetime {
		t.Fatal("revocation not projected", revokedState, err)
	}
	// The event worker admits only centrally billed OIDC-created families.
	autoFamily := ids[4]
	auto := rights
	auto.SubjectRef = LOVITSubject(autoFamily)
	auto.SubscriptionID = "sub_auto"
	auto.Access = "active"
	auto.Paid = true
	auto.ValidUntil = &until
	auto.Revision = 3
	if candidate, err := p.LOVITAutoBindCandidate(ctx, autoFamily); err != nil || candidate {
		t.Fatal("password account offered paid checkout", candidate, err)
	}
	if err = p.AutoBindLOVIT(ctx, autoFamily, auto, "test"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("password account auto-bound", err)
	}
	if _, err = root.pool.Exec(ctx, `update fq_platform.accounts set email=null,password_hash=null where family_id=$1`, autoFamily); err != nil {
		t.Fatal(err)
	}
	if err = p.BindIdentity(ctx, "https://identity.example.test", "auto-"+suffix, autoFamily, "test"); err != nil {
		t.Fatal(err)
	}
	if candidate, err := p.LOVITAutoBindCandidate(ctx, autoFamily); err != nil || !candidate {
		t.Fatal("OIDC account not offered paid checkout", candidate, err)
	}
	if err = p.AutoBindLOVIT(ctx, autoFamily, auto, "test"); err != nil {
		t.Fatal(err)
	}
	if err = p.AutoBindLOVIT(ctx, autoFamily, auto, "test"); err != nil {
		t.Fatal("same event replay failed", err)
	}
	autoStatus, err := p.Subscription(ctx, autoFamily)
	if err != nil || !autoStatus.Access || !autoStatus.Paid || !autoStatus.BillingManaged || !autoStatus.ChildrenUnlimited {
		t.Fatal("paid entitlement not applied", autoStatus, err)
	}
	if _, err = root.pool.Exec(ctx, `update fq_platform.lovit_event_cursor set cursor=0 where singleton`); err != nil {
		t.Fatal(err)
	}
	defer root.pool.Exec(ctx, `update fq_platform.lovit_event_cursor set cursor=0 where singleton`)
	if err = p.AdvanceLOVITEventCursor(ctx, 120); err != nil {
		t.Fatal(err)
	}
	if err = p.AdvanceLOVITEventCursor(ctx, 119); err != nil {
		t.Fatal(err)
	}
	if cursor, e := p.LOVITEventCursor(ctx); e != nil || cursor != 120 {
		t.Fatal("event cursor rewound", cursor, e)
	}
	legacy, err = p.Subscription(ctx, ids[1])
	if err != nil || legacy.AccessUntil != nil || !legacy.Access {
		t.Fatal("other family affected", err)
	}
}
