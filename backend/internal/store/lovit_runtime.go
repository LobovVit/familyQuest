package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/lobov/familyquest/backend/internal/domain"
)

func grantLOVITFamily(ctx context.Context, tx pgx.Tx, schema, role string) error {
	if !strings.HasPrefix(schema, "fq_family_") {
		return domain.ErrForbidden
	}
	sch, recipient := pgx.Identifier{schema}.Sanitize(), pgx.Identifier{role}.Sanitize()
	_, err := tx.Exec(ctx, "grant usage on schema "+sch+" to "+recipient+
		"; grant select(id,access_until,billing_managed), update(access_until,children_unlimited,billing_managed,lovit_complimentary) on "+
		sch+".service_policy to "+recipient)
	return err
}

// The caller must hold the family-DDL lock shared by role setup, OIDC
// provisioning, and explicit operator bindings. Grant only the selected
// family's policy columns; never grant a schema-wide role.
func grantConfiguredLOVITFamily(ctx context.Context, tx pgx.Tx, schema string) error {
	var role string
	err := tx.QueryRow(ctx, `select role_name::text from fq_platform.lovit_sync_runtime where singleton`).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return grantLOVITFamily(ctx, tx, schema, role)
}

func (p *Platform) ConfigureLOVITSync(ctx context.Context, role string) error {
	if strings.TrimSpace(role) != role || role == "" {
		return domain.ErrInvalidInput
	}
	tx, err := p.root.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(88340219)`); err != nil {
		return err
	}
	var safe bool
	err = tx.QueryRow(ctx, `select rolcanlogin and not rolsuper and not rolcreaterole and not rolcreatedb and not rolbypassrls and not rolinherit and not rolreplication
 and not exists(select 1 from pg_auth_members where member=pg_roles.oid)
 and not exists(select 1 from pg_class where relowner=pg_roles.oid)
 from pg_roles where rolname=$1`, role).Scan(&safe)
	if err != nil || !safe {
		return fmt.Errorf("LOVIT sync requires a dedicated NOINHERIT login without administrative rights or role memberships")
	}
	var current string
	err = tx.QueryRow(ctx, `select role_name::text from fq_platform.lovit_sync_runtime where singleton`).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && current != role {
		return domain.ErrConflict
	}
	name := pgx.Identifier{role}.Sanitize()
	grants := []string{
		"grant usage on schema fq_platform",
		"grant select on fq_platform.lovit_oidc_candidates,fq_platform.lovit_local_payment_history",
		"grant select(singleton,role_name) on fq_platform.lovit_sync_runtime",
		"grant select(id,schema_name,status,plan),update(lovit_lock) on fq_platform.families",
		"grant select(family_id,subscription_id,revision,complimentary,access_until),insert(family_id,subscription_id),update(revision,active,access_until,complimentary,paid,updated_at) on fq_platform.lovit_bindings",
		"grant select(singleton,cursor),update(cursor) on fq_platform.lovit_event_cursor",
		"grant insert(family_id,action,operator) on fq_platform.audit",
		"grant usage on sequence fq_platform.audit_id_seq",
	}
	for _, statement := range grants {
		if _, err = tx.Exec(ctx, statement+" to "+name); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `select f.schema_name from fq_platform.families f
  where exists(select 1 from fq_platform.lovit_oidc_candidates c where c.family_id=f.id)
     or exists(select 1 from fq_platform.lovit_bindings b where b.family_id=f.id)`)
	if err != nil {
		return err
	}
	var schemas []string
	for rows.Next() {
		var schema string
		if err = rows.Scan(&schema); err != nil {
			rows.Close()
			return err
		}
		schemas = append(schemas, schema)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, schema := range schemas {
		if err = grantLOVITFamily(ctx, tx, schema, role); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `insert into fq_platform.lovit_sync_runtime(singleton,role_name) values(true,$1) on conflict do nothing`, role); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Platform) CheckLOVITSyncRuntime(ctx context.Context) error {
	var safe bool
	err := p.root.pool.QueryRow(ctx, `select exists(select 1 from fq_platform.lovit_sync_runtime where singleton and role_name=current_user)
 and not exists(select 1 from pg_roles r where r.rolname=current_user and (r.rolsuper or r.rolcreaterole or r.rolcreatedb or r.rolbypassrls or r.rolinherit or r.rolreplication
 or exists(select 1 from pg_auth_members where member=r.oid)))
 and not has_any_column_privilege(current_user,'fq_platform.accounts','SELECT,INSERT,UPDATE,REFERENCES')
 and not has_any_column_privilege(current_user,'fq_platform.payments','SELECT,INSERT,UPDATE,REFERENCES')
 and not has_any_column_privilege(current_user,'fq_platform.identities','SELECT,INSERT,UPDATE,REFERENCES')`).Scan(&safe)
	if err != nil {
		return err
	}
	if !safe {
		return domain.ErrForbidden
	}
	return nil
}
