package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lobov/familyquest/backend/internal/domain"
)

func LOVITSubject(family int64) string { return "familyquest:" + strconv.FormatInt(family, 10) }

// portalAutoBindAccount is shared by the read-only checkout check and the
// transactional binding guard: an OIDC link alone is not a new account.
const portalAutoBindAccount = `select exists(select 1 from fq_platform.lovit_oidc_candidates where family_id=$1)`
const lovitHasLocalPayments = `select exists(select 1 from fq_platform.lovit_local_payment_history where family_id=$1)`

func (p *Platform) LOVITAutoBindCandidate(ctx context.Context, family int64) (bool, error) {
	var eligible bool
	err := p.root.pool.QueryRow(ctx, portalAutoBindAccount, family).Scan(&eligible)
	return eligible, err
}

// BindLOVIT is an explicit operator action, restricted to unbilled expired families.
// Existing lifetime grants and payment histories cannot be silently migrated.
func (p *Platform) BindLOVIT(ctx context.Context, family int64, subscription, operator string) error {
	return p.bindLOVIT(ctx, family, subscription, operator, false, false)
}

// BindLOVITComplimentary accepts only a verified Portal grant for this exact family.
func (p *Platform) BindLOVITComplimentary(ctx context.Context, family int64, rights domain.LOVITEntitlement, operator string) error {
	if err := rights.Validate(LOVITSubject(family), rights.SubscriptionID, time.Now()); err != nil {
		return err
	}
	if rights.Access != "active" || !rights.Lifetime {
		return domain.ErrForbidden
	}
	return p.bindLOVIT(ctx, family, rights.SubscriptionID, operator, true, false)
}

func (p *Platform) bindLOVIT(ctx context.Context, family int64, subscription, operator string, allowRegisteredPilot, requireOIDC bool) error {
	if family <= 0 || !strings.HasPrefix(subscription, "sub_") || len(subscription) > 128 || strings.TrimSpace(operator) == "" {
		return domain.ErrInvalidInput
	}
	tx, err := p.root.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)
	// Explicit operators can grant the configured worker access to this
	// family's policy. Serialize with ConfigureLOVITSync before locking any
	// family row. The automatic worker path never executes GRANT.
	if !requireOIDC {
		if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(88340219)`); err != nil {
			return err
		}
	}
	grantExplicit := func(schema string) error {
		if requireOIDC {
			return nil
		}
		return grantConfiguredLOVITFamily(ctx, tx, schema)
	}
	var schema, status, plan string
	if err = tx.QueryRow(ctx, `select schema_name,status,plan from fq_platform.families where id=$1 for update`, family).Scan(&schema, &status, &plan); err != nil {
		return err
	}
	if requireOIDC {
		var eligible bool
		if err = tx.QueryRow(ctx, portalAutoBindAccount, family).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return domain.ErrConflict
		}
	}
	var prior string
	err = tx.QueryRow(ctx, `select subscription_id from fq_platform.lovit_bindings where family_id=$1`, family).Scan(&prior)
	if err == nil {
		if prior != subscription {
			return domain.ErrConflict
		}
		// A same-subscription operator retry also repairs pre-fix bindings.
		if err = grantExplicit(schema); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var until *time.Time
	var history bool
	if err = tx.QueryRow(ctx, "select access_until from "+pgx.Identifier{schema}.Sanitize()+".service_policy where id for update").Scan(&until); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, lovitHasLocalPayments, family).Scan(&history); err != nil {
		return err
	}
	if status != "active" || until == nil || (until.After(time.Now()) && (!allowRegisteredPilot || plan != "registered")) || history {
		return domain.ErrConflict
	}
	if err = grantExplicit(schema); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `insert into fq_platform.lovit_bindings(family_id,subscription_id) values($1,$2)`, family, subscription); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "update "+pgx.Identifier{schema}.Sanitize()+".service_policy set billing_managed=true where id"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `insert into fq_platform.audit(family_id,action,operator) values($1,'bind-lovit',$2)`, family, operator); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p *Platform) LOVITBinding(ctx context.Context, family int64) (string, error) {
	var subscription string
	err := p.root.pool.QueryRow(ctx, `select subscription_id from fq_platform.lovit_bindings where family_id=$1`, family).Scan(&subscription)
	return subscription, err
}

// ApplyLOVIT projects rights into the product policy. No account, profile, PIN or
// payment is created or modified. Failure to fetch a new revision leaves the last
// purchased expiry unchanged; a network outage cannot extend access indefinitely.
func (p *Platform) ApplyLOVIT(ctx context.Context, family int64, e domain.LOVITEntitlement, operator string) error {
	if strings.TrimSpace(operator) == "" {
		return domain.ErrInvalidInput
	}
	tx, err := p.root.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)
	var schema string
	if err = tx.QueryRow(ctx, `select schema_name from fq_platform.families where id=$1 for update`, family).Scan(&schema); err != nil {
		return err
	}
	var subscription string
	var revision int64
	var priorComplimentary bool
	var priorUntil *time.Time
	if err = tx.QueryRow(ctx, `select subscription_id,revision,complimentary,access_until from fq_platform.lovit_bindings where family_id=$1 for update`, family).Scan(&subscription, &revision, &priorComplimentary, &priorUntil); err != nil {
		return err
	}
	if err = e.Validate(LOVITSubject(family), subscription, time.Now()); err != nil {
		return err
	}
	if e.Revision < revision {
		return domain.ErrConflict
	}
	active := e.Access == "active"
	complimentary := active && e.Lifetime
	// A temporary local lease keeps a centrally revocable lifetime grant from
	// becoming permanent if sync stops. The worker refreshes it with fresh evidence.
	until := time.Now().UTC()
	if complimentary {
		until = e.EvaluatedAt.UTC().Add(10 * time.Minute)
	} else if active {
		until = *e.ValidUntil
	}
	if e.Revision == revision && !(complimentary && priorComplimentary && priorUntil != nil && until.After(*priorUntil)) {
		return tx.Commit(ctx)
	}
	// Lock order matches operator payments/refunds. Never overwrite an unexpected
	// local lifetime grant or an independently received local payment.
	var oldUntil *time.Time
	var managed, history bool
	if err = tx.QueryRow(ctx, "select access_until,billing_managed from "+pgx.Identifier{schema}.Sanitize()+".service_policy where id for update").Scan(&oldUntil, &managed); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, lovitHasLocalPayments, family).Scan(&history); err != nil {
		return err
	}
	if !managed || oldUntil == nil || history {
		return domain.ErrConflict
	}
	if _, err = tx.Exec(ctx, "update "+pgx.Identifier{schema}.Sanitize()+".service_policy set access_until=$1,children_unlimited=$2,lovit_complimentary=$3 where id", until, active && e.Features["children_unlimited"], complimentary); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `update fq_platform.lovit_bindings set revision=$2,active=$3,access_until=$4,complimentary=$5,paid=$6,updated_at=now() where family_id=$1`, family, e.Revision, active, until, complimentary, active && e.Paid); err != nil {
		return err
	}
	if e.Revision > revision {
		if _, err = tx.Exec(ctx, `insert into fq_platform.audit(family_id,action,operator) values($1,'sync-lovit',$2)`, family, operator); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Platform) HasPaymentHistory(ctx context.Context, family int64) (bool, error) {
	var yes bool
	err := p.root.pool.QueryRow(ctx, `select exists(select 1 from fq_platform.payments where family_id=$1)`, family).Scan(&yes)
	return yes, err
}

// LOVITBindings pages only explicit opt-in bindings, never the family registry.
func (p *Platform) LOVITBindings(ctx context.Context, after int64) ([]domain.LOVITBinding, error) {
	rows, err := p.root.pool.Query(ctx, `select family_id,subscription_id from fq_platform.lovit_bindings where family_id>$1 order by family_id limit 100`, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LOVITBinding{}
	for rows.Next() {
		var v domain.LOVITBinding
		if err = rows.Scan(&v.FamilyID, &v.SubscriptionID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AutoBindLOVIT attaches only an explicit, verified Portal entitlement for an
// OIDC-created family with no legacy billing. Scope is checked again by ApplyLOVIT.
func (p *Platform) AutoBindLOVIT(ctx context.Context, family int64, rights domain.LOVITEntitlement, operator string) error {
	if err := rights.Validate(LOVITSubject(family), rights.SubscriptionID, time.Now()); err != nil {
		return err
	}
	if rights.Access != "active" || (!rights.Paid && !rights.Lifetime) {
		return domain.ErrForbidden
	}
	if err := p.bindLOVIT(ctx, family, rights.SubscriptionID, operator, true, true); err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, domain.ErrConflict) {
			return domain.ErrForbidden
		}
		return err
	}
	return p.ApplyLOVIT(ctx, family, rights, operator)
}
func (p *Platform) LOVITEventCursor(ctx context.Context) (int64, error) {
	var cursor int64
	err := p.root.pool.QueryRow(ctx, `select cursor from fq_platform.lovit_event_cursor where singleton`).Scan(&cursor)
	return cursor, err
}
func (p *Platform) AdvanceLOVITEventCursor(ctx context.Context, cursor int64) error {
	_, err := p.root.pool.Exec(ctx, `update fq_platform.lovit_event_cursor set cursor=greatest(cursor,$1) where singleton`, cursor)
	return err
}
