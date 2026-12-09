package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/lobov/familyquest/backend/internal/domain"
)

type Store struct {
	pool     *pgxpool.Pool
	db       sqlDB
	familyID int64
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool, db: pool}, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `select pg_advisory_lock(192837465)`); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, `select pg_advisory_unlock(192837465)`); err != nil {
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	if _, err := conn.Exec(ctx, `create table if not exists schema_migrations (version text primary key, applied_at timestamptz not null default now())`); err != nil {
		return err
	}
	entries, err := os.ReadDir("migrations")
	if err != nil {
		if entries, err = os.ReadDir(filepath.Join("backend", "migrations")); err != nil {
			return err
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		var applied bool
		if err := conn.QueryRow(ctx, `select exists(select 1 from schema_migrations where version=$1)`, entry.Name()).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		path := filepath.Join("migrations", entry.Name())
		if _, err := os.Stat(path); err != nil {
			path = filepath.Join("backend", "migrations", entry.Name())
		}
		sql, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations(version) values($1)`, entry.Name()); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListParticipants(ctx context.Context) ([]Participant, error) {
	rows, err := s.db.Query(ctx, `select id, name, role, active, created_at, coalesce(pin_hash,'')='' and pin_code is null from participants where active = true order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	participants := make([]Participant, 0)
	for rows.Next() {
		var p Participant
		if err := rows.Scan(&p.ID, &p.Name, &p.Role, &p.Active, &p.CreatedAt, &p.NeedsPIN); err != nil {
			return nil, err
		}
		p.FamilyID = s.familyID
		participants = append(participants, p)
	}
	return participants, rows.Err()
}

func (s *Store) GetParticipant(ctx context.Context, id int64) (Participant, error) {
	var p Participant
	err := s.db.QueryRow(ctx, `select id,name,role,active,created_at,session_version from participants where id=$1 and active=true`, id).Scan(&p.ID, &p.Name, &p.Role, &p.Active, &p.CreatedAt, &p.SessionVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, domain.ErrUnauthorized
	}
	p.FamilyID = s.familyID
	return p, err
}

func (s *Store) CreateParticipant(ctx context.Context, participant Participant, pin string) (Participant, error) {
	if participant.Role == "" {
		participant.Role = "child"
	}
	if err := domain.ValidatePIN(pin); err != nil {
		participant.FamilyID = s.familyID
		return participant, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		participant.FamilyID = s.familyID
		return participant, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return participant, err
	}
	defer rollback(tx)
	var limit int
	var unlimited bool
	var until *time.Time
	if err = tx.QueryRow(ctx, `select child_limit,access_until,children_unlimited from service_policy where id for update`).Scan(&limit, &until, &unlimited); err != nil {
		return participant, err
	}
	if s.familyID > 0 && until != nil && !time.Now().Before(*until) {
		return participant, domain.ErrForbidden
	}
	if participant.Role == domain.RoleChild {
		var count int
		if err = tx.QueryRow(ctx, `select count(*) from participants where active and role='child'`).Scan(&count); err != nil {
			return participant, err
		}
		if !unlimited && count >= limit {
			return participant, domain.ErrConflict
		}
	}
	err = tx.QueryRow(ctx, `
		insert into participants (name, role, pin_code, pin_hash, active)
		values ($1, $2, null, $3, true)
		on conflict (name) do nothing
		returning id, name, role, active, created_at
	`, participant.Name, participant.Role, string(hash)).Scan(&participant.ID, &participant.Name, &participant.Role, &participant.Active, &participant.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return participant, domain.ErrConflict
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	participant.FamilyID = s.familyID
	return participant, err
}

func (s *Store) DeleteParticipant(ctx context.Context, participantID int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `lock table participants in share row exclusive mode`); err != nil {
		return err
	}
	var owner *int64
	if err := tx.QueryRow(ctx, `select owner_participant_id from service_policy where id`).Scan(&owner); err != nil {
		return err
	}
	if owner != nil && *owner == participantID {
		return domain.ErrConflict
	}
	var lastParent bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from participants where id=$1 and active and role='parent') and (select count(*) from participants where active and role='parent')=1`, participantID).Scan(&lastParent); err != nil {
		return err
	}
	if lastParent {
		return domain.ErrConflict
	}

	tag, err := tx.Exec(ctx, `
		update participants
		set active = false
		where id = $1
	`, participantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `update assignments set active = false where participant_id = $1`, participantID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `update reward_participants set active = false where participant_id = $1`, participantID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) RenameParticipant(ctx context.Context, id int64, name string) (Participant, error) {
	p := Participant{FamilyID: s.familyID}
	err := s.db.QueryRow(ctx, `update participants set name=$2 where id=$1 and active returning id,name,role,active,created_at,coalesce(pin_hash,'')='' and pin_code is null`, id, name).Scan(&p.ID, &p.Name, &p.Role, &p.Active, &p.CreatedAt, &p.NeedsPIN)
	if errors.Is(err, pgx.ErrNoRows) {
		return Participant{}, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return Participant{}, domain.ErrConflict
	}
	return p, err
}

func (s *Store) UpdateParticipantPIN(ctx context.Context, participantID int64, pin string) (Participant, error) {
	var participant Participant
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		participant.FamilyID = s.familyID
		return participant, err
	}
	err = s.db.QueryRow(ctx, `
		update participants
		set pin_code = null, pin_hash = $2, session_version = session_version + 1
		where id = $1 and active = true
		returning id, name, role, active, created_at, session_version
	`, participantID, string(hash)).Scan(&participant.ID, &participant.Name, &participant.Role, &participant.Active, &participant.CreatedAt, &participant.SessionVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Participant{}, ErrNotFound
	}
	participant.FamilyID = s.familyID
	return participant, err
}

func (s *Store) VerifyParticipantPIN(ctx context.Context, participantID int64, pin string) (Participant, error) {
	var participant Participant
	var legacy, hash *string
	err := s.db.QueryRow(ctx, `
		select id, name, role, active, created_at, pin_code, coalesce(pin_hash, ''), session_version
		from participants
		where id = $1 and active = true
	`, participantID).Scan(&participant.ID, &participant.Name, &participant.Role, &participant.Active, &participant.CreatedAt, &legacy, &hash, &participant.SessionVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Participant{}, ErrInvalidPIN
	}
	if err != nil {
		return Participant{}, err
	}
	valid := hash != nil && bcrypt.CompareHashAndPassword([]byte(*hash), []byte(pin)) == nil
	if !valid && (hash == nil || *hash == "") && legacy != nil && *legacy == pin {
		newHash, hashErr := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
		if hashErr != nil {
			return Participant{}, hashErr
		}
		if _, hashErr = s.db.Exec(ctx, `update participants set pin_hash=$2, pin_code=null where id=$1 and pin_code=$3 and coalesce(pin_hash,'')=''`, participantID, string(newHash), pin); hashErr != nil {
			return Participant{}, hashErr
		}
		valid = true
	}
	if !valid {
		return Participant{}, domain.ErrInvalidPIN
	}
	participant.FamilyID = s.familyID
	return participant, nil
}

func (s *Store) TaskOwner(ctx context.Context, taskID int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `select a.participant_id from tasks t join assignments a on a.id=t.assignment_id where t.id=$1`, taskID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return id, err
}

func (s *Store) ListChores(ctx context.Context) ([]Chore, error) {
	rows, err := s.db.Query(ctx, `select id, title, description, schedule, time_window, benefit_type, execution_mode, base_value, active, created_at, coalesce(once_date::text, '') from chores where active = true order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	chores := make([]Chore, 0)
	for rows.Next() {
		var c Chore
		if err := rows.Scan(&c.ID, &c.Title, &c.Description, &c.Schedule, &c.TimeWindow, &c.BenefitType, &c.ExecutionMode, &c.BaseValue, &c.Active, &c.CreatedAt, &c.OnceDate); err != nil {
			return nil, err
		}
		chores = append(chores, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(chores) == 0 {
		return chores, nil
	}
	if err := s.loadChoreParticipants(ctx, chores); err != nil {
		return nil, err
	}
	return chores, nil
}

func (s *Store) CreateChore(ctx context.Context, chore Chore) (Chore, error) {
	chore, err := domain.NormalizeChore(chore)
	if err != nil {
		return chore, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return chore, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		insert into chores (title, description, schedule, time_window, benefit_type, execution_mode, base_value, once_date)
		values ($1, $2, $3, $4, $5, $6, $7, nullif($8, '')::date)
		returning id, title, description, schedule, time_window, benefit_type, execution_mode, base_value, active, created_at, coalesce(once_date::text, '')
	`, chore.Title, chore.Description, chore.Schedule, chore.TimeWindow, chore.BenefitType, chore.ExecutionMode, chore.BaseValue, chore.OnceDate).
		Scan(&chore.ID, &chore.Title, &chore.Description, &chore.Schedule, &chore.TimeWindow, &chore.BenefitType, &chore.ExecutionMode, &chore.BaseValue, &chore.Active, &chore.CreatedAt, &chore.OnceDate)
	if err != nil {
		return chore, err
	}
	if err := syncChoreParticipants(ctx, tx, chore.ID, chore.ParticipantIDs); err != nil {
		return chore, err
	}
	if err := tx.Commit(ctx); err != nil {
		return chore, err
	}
	chores, err := s.ListChores(ctx)
	if err != nil {
		return chore, err
	}
	for _, item := range chores {
		if item.ID == chore.ID {
			return item, nil
		}
	}
	return chore, nil
}

func (s *Store) UpdateChore(ctx context.Context, chore Chore) (Chore, error) {
	chore, err := domain.NormalizeChore(chore)
	if err != nil {
		return chore, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return chore, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		update chores
		set title = $2,
		    description = $3,
		    schedule = $4,
		    once_date = case when $4 = 'once' then once_date else null end,
		    time_window = $5,
		    benefit_type = $6,
		    execution_mode = $7,
		    base_value = $8,
		    active = true
		where id = $1
		returning id, title, description, schedule, time_window, benefit_type, execution_mode, base_value, active, created_at, coalesce(once_date::text, '')
	`, chore.ID, chore.Title, chore.Description, chore.Schedule, chore.TimeWindow, chore.BenefitType, chore.ExecutionMode, chore.BaseValue).
		Scan(&chore.ID, &chore.Title, &chore.Description, &chore.Schedule, &chore.TimeWindow, &chore.BenefitType, &chore.ExecutionMode, &chore.BaseValue, &chore.Active, &chore.CreatedAt, &chore.OnceDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Chore{}, ErrNotFound
	}
	if err != nil {
		return chore, err
	}
	if err := syncChoreParticipants(ctx, tx, chore.ID, chore.ParticipantIDs); err != nil {
		return chore, err
	}
	if err := tx.Commit(ctx); err != nil {
		return chore, err
	}
	chores, err := s.ListChores(ctx)
	if err != nil {
		return chore, err
	}
	for _, item := range chores {
		if item.ID == chore.ID {
			return item, nil
		}
	}
	return chore, nil
}

func (s *Store) ListAssignments(ctx context.Context) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, `
		select a.id, a.chore_id, a.participant_id, c.title, p.name, c.schedule, c.time_window, c.benefit_type, c.execution_mode, c.base_value, a.created_at
		from assignments a
		join chores c on c.id = a.chore_id
		join participants p on p.id = a.participant_id
		where a.active = true and c.active = true and p.active = true
		order by a.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	assignments := make([]Assignment, 0)
	for rows.Next() {
		var a Assignment
		if err := rows.Scan(&a.ID, &a.ChoreID, &a.ParticipantID, &a.ChoreTitle, &a.PersonName, &a.Schedule, &a.TimeWindow, &a.BenefitType, &a.ExecutionMode, &a.BaseValue, &a.CreatedAt); err != nil {
			return nil, err
		}
		assignments = append(assignments, a)
	}
	return assignments, rows.Err()
}

func (s *Store) CreateAssignment(ctx context.Context, choreID, participantID int64) (Assignment, error) {
	var assignment Assignment
	err := s.db.QueryRow(ctx, `
		insert into assignments (chore_id, participant_id)
		values ($1, $2)
		on conflict (chore_id, participant_id) do update set active = true
		returning id, chore_id, participant_id, created_at
	`, choreID, participantID).Scan(&assignment.ID, &assignment.ChoreID, &assignment.ParticipantID, &assignment.CreatedAt)
	if err != nil {
		return assignment, err
	}
	assignments, err := s.ListAssignments(ctx)
	if err != nil {
		return assignment, err
	}
	for _, item := range assignments {
		if item.ID == assignment.ID {
			return item, nil
		}
	}
	return assignment, nil
}

func (s *Store) loadChoreParticipants(ctx context.Context, chores []Chore) error {
	choreByID := make(map[int64]*Chore, len(chores))
	ids := make([]int64, 0, len(chores))
	for index := range chores {
		chores[index].ParticipantIDs = []int64{}
		chores[index].ParticipantNames = []string{}
		choreByID[chores[index].ID] = &chores[index]
		ids = append(ids, chores[index].ID)
	}

	rows, err := s.db.Query(ctx, `
		select a.chore_id, p.id, p.name
		from assignments a
		join participants p on p.id = a.participant_id
		where a.active = true and p.active = true and a.chore_id = any($1)
		order by a.chore_id, p.id
	`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var choreID int64
		var participantID int64
		var name string
		if err := rows.Scan(&choreID, &participantID, &name); err != nil {
			return err
		}
		chore := choreByID[choreID]
		if chore == nil {
			continue
		}
		chore.ParticipantIDs = append(chore.ParticipantIDs, participantID)
		chore.ParticipantNames = append(chore.ParticipantNames, name)
	}
	return rows.Err()
}

func syncChoreParticipants(ctx context.Context, tx pgx.Tx, choreID int64, participantIDs []int64) error {
	_, err := tx.Exec(ctx, `update assignments set active = false where chore_id = $1`, choreID)
	if err != nil {
		return err
	}
	for _, participantID := range participantIDs {
		if participantID == 0 {
			continue
		}
		_, err := tx.Exec(ctx, `
			insert into assignments (chore_id, participant_id)
			values ($1, $2)
			on conflict (chore_id, participant_id) do update set active = true
		`, choreID, participantID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EnsureTasksForDate(ctx context.Context, dueDate time.Time) error {
	if s.familyID > 0 {
		if e := s.CheckWriteAccess(ctx); e != nil {
			if errors.Is(e, domain.ErrForbidden) {
				return nil
			}
			return e
		}
	}

	weekStart, _ := periodBounds("week", dueDate)
	monthStart, _ := periodBounds("month", dueDate)
	_, err := s.db.Exec(ctx, `
		insert into tasks (assignment_id, due_date)
		select a.id,
		       case
		         when c.schedule = 'once' then coalesce(c.once_date, a.created_at::date)
 when c.schedule = 'weekly' then $2::date
		         when c.schedule = 'monthly' then $3::date
		         else $1::date
		       end
		from assignments a
		join chores c on c.id = a.chore_id
 join participants p on p.id=a.participant_id
		where p.active = true and a.active = true
 and p.active = true
		  and c.active = true
		  and c.schedule in ('once', 'daily', 'weekly', 'monthly')
		on conflict (assignment_id, due_date) do nothing
	`, dueDate.Format("2006-01-02"), weekStart.Format("2006-01-02"), monthStart.Format("2006-01-02"))
	return err
}

func (s *Store) ListTasks(ctx context.Context, dueDate time.Time) ([]Task, error) {
	if err := s.EnsureTasksForDate(ctx, dueDate); err != nil {
		return nil, err
	}
	weekStart, _ := periodBounds("week", dueDate)
	monthStart, _ := periodBounds("month", dueDate)
	rows, err := s.db.Query(ctx, `
		select t.id, t.assignment_id, a.chore_id, a.participant_id, c.title, c.description, p.name, t.due_date::text,
		       c.schedule, c.time_window, c.benefit_type, c.execution_mode, t.status, t.completed_at, t.confirmed_at,
		       coalesce(avg(conf.rating), 0)::float,
		       coalesce(round((c.base_value * coalesce(avg(conf.rating), 0) / 5.0)::numeric, 2), 0)::float
		from tasks t
		join assignments a on a.id = t.assignment_id
		join chores c on c.id = a.chore_id
		join participants p on p.id = a.participant_id
		left join confirmations conf on conf.task_id = t.id
		where (
		    (c.schedule = 'once' and ((t.due_date <= $1::date and t.status in ('pending', 'needs_work', 'completed')) or (c.once_date is not null and t.due_date = $1::date)))
 or (c.schedule = 'daily' and t.due_date = $1::date)
		    or (c.schedule = 'weekly' and t.due_date = $2::date and t.status in ('pending', 'needs_work', 'completed'))
		    or (c.schedule = 'monthly' and t.due_date = $3::date and t.status in ('pending', 'needs_work', 'completed'))
		  )
		  and a.active = true
 and p.active = true
		  and c.active = true
		group by t.id, a.chore_id, a.participant_id, c.title, c.description, p.name, c.schedule, c.time_window, c.benefit_type, c.execution_mode, c.base_value
		order by
		  case c.schedule when 'daily' then 1 when 'weekly' then 2 when 'monthly' then 3 else 4 end,
		  case c.time_window when 'morning' then 1 when 'day' then 2 when 'evening' then 3 else 4 end,
		  a.participant_id,
		  c.title
	`, dueDate.Format("2006-01-02"), weekStart.Format("2006-01-02"), monthStart.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := make([]Task, 0)
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.AssignmentID, &t.ChoreID, &t.ParticipantID, &t.ChoreTitle, &t.ChoreDescription, &t.PersonName, &t.DueDate, &t.Schedule, &t.TimeWindow, &t.BenefitType, &t.ExecutionMode, &t.Status, &t.CompletedAt, &t.ConfirmedAt, &t.AverageRating, &t.Reward); err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func (s *Store) ListWeekPlan(ctx context.Context, at time.Time) ([]WeekPlanItem, error) {
	start, end := periodBounds("week", at)
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		if err := s.EnsureTasksForDate(ctx, day); err != nil {
			return nil, err
		}
	}

	rows, err := s.db.Query(ctx, `
		with daily_weekly as (
			select a.id as assignment_id,
			       a.chore_id,
			       a.participant_id,
			       c.title,
			       p.name,
			       c.schedule,
			       c.time_window,
			       c.benefit_type,
			       c.execution_mode,
			       case when c.schedule = 'daily' then 7 else 1 end::int as planned_count,
			       count(t.id) filter (where t.status <> 'pending')::int as done_count,
			       count(t.id) filter (where t.status = 'confirmed')::int as confirmed_count
			from assignments a
			join chores c on c.id = a.chore_id
			join participants p on p.id = a.participant_id
			left join tasks t on t.assignment_id = a.id
			  and t.due_date >= $1::date
			  and t.due_date < $2::date
			where a.active = true
 and p.active = true
			  and c.active = true
			  and c.schedule in ('daily', 'weekly')
			group by a.id, a.chore_id, a.participant_id, c.title, p.name, c.schedule, c.time_window, c.benefit_type, c.execution_mode
		),
		monthly_done as (
			select a.id as assignment_id,
			       a.chore_id,
			       a.participant_id,
			       c.title,
			       p.name,
			       c.schedule,
			       c.time_window,
			       c.benefit_type,
			       c.execution_mode,
			       1::int as planned_count,
			       count(t.id) filter (where t.status <> 'pending')::int as done_count,
			       count(t.id) filter (where t.status = 'confirmed')::int as confirmed_count
			from assignments a
			join chores c on c.id = a.chore_id
			join participants p on p.id = a.participant_id
			join tasks t on t.assignment_id = a.id
			  and t.completed_at >= $1::date
			  and t.completed_at < $2::date
			where a.active = true
 and p.active = true
			  and c.active = true
			  and c.schedule = 'monthly'
			group by a.id, a.chore_id, a.participant_id, c.title, p.name, c.schedule, c.time_window, c.benefit_type, c.execution_mode
		)
		select assignment_id, chore_id, participant_id, title, name, schedule, time_window, benefit_type, execution_mode,
		       planned_count, done_count, confirmed_count
		from (
			select * from daily_weekly
			union all
			select * from monthly_done
		) plan
		order by
		  case schedule when 'daily' then 1 when 'weekly' then 2 when 'monthly' then 3 else 4 end,
		  case time_window when 'morning' then 1 when 'day' then 2 when 'evening' then 3 else 4 end,
		  participant_id,
		  title
	`, start.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WeekPlanItem, 0)
	for rows.Next() {
		var item WeekPlanItem
		if err := rows.Scan(&item.AssignmentID, &item.ChoreID, &item.ParticipantID, &item.ChoreTitle, &item.PersonName, &item.Schedule, &item.TimeWindow, &item.BenefitType, &item.ExecutionMode, &item.PlannedCount, &item.DoneCount, &item.ConfirmedCount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) CompleteTask(ctx context.Context, taskID, participantID int64) (Task, error) {
	var dueDate time.Time
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		update tasks
		set status = 'completed', completed_by = $2, completed_at = now()
		where id = $1 and status in ('pending', 'needs_work')
 and exists (select 1 from assignments a join participants p on p.id=a.participant_id where a.id=tasks.assignment_id and a.participant_id=$2 and a.active and p.active)
		returning due_date
	`, taskID, participantID).Scan(&dueDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	// The event and business state commit together, including completions through MCP.
	_, err = tx.Exec(ctx, `insert into notification_outbox(task_id,recipient_ref,subscription_id,issuer,subject,parent_id,binding_id)
 select $1,r.recipient_ref,r.subscription_id,r.issuer,r.subject,r.parent_id,r.binding_id from notification_recipients r
 join participants p on p.id=r.parent_id where r.enabled and p.active and p.role='parent'`, taskID)
	if err != nil {
		return Task{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, taskID, dueDate)
}

func (s *Store) ConfirmTask(ctx context.Context, taskID, participantID int64, rating int, comment string) (Task, error) {
	if rating < 1 || rating > 5 {
		return Task{}, ErrInvalidRating
	}
	var dueDate time.Time
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `select due_date from tasks where id = $1 and status in ('completed', 'confirmed') for update`, taskID).Scan(&dueDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	_, err = tx.Exec(ctx, `
		insert into confirmations (task_id, participant_id, rating, comment)
		values ($1, $2, $3, $4)
		on conflict (task_id, participant_id)
		do update set rating = excluded.rating, comment = excluded.comment, created_at = now()
	`, taskID, participantID, rating, comment)
	if err != nil {
		return Task{}, err
	}
	_, err = tx.Exec(ctx, `
		update tasks
		set status = 'confirmed', confirmed_at = now()
		where id = $1 and status in ('completed', 'confirmed')
	`, taskID)
	if err != nil {
		return Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, taskID, dueDate)
}

func (s *Store) RateBehavior(ctx context.Context, ratedDate time.Time, raterID, targetID int64, rating int, comment string) (BehaviorRating, error) {
	if rating < 1 || rating > 5 {
		return BehaviorRating{}, ErrInvalidRating
	}
	var behavior BehaviorRating
	err := s.db.QueryRow(ctx, `
		insert into behavior_ratings (rated_date, rater_participant_id, target_participant_id, rating, comment)
		values ($1::date, $2, $3, $4, $5)
		on conflict (rated_date, rater_participant_id, target_participant_id)
		do update set rating = excluded.rating, comment = excluded.comment, created_at = now()
		returning id, rated_date::text, rater_participant_id, target_participant_id, rating, comment, created_at
	`, ratedDate.Format("2006-01-02"), raterID, targetID, rating, comment).
		Scan(&behavior.ID, &behavior.RatedDate, &behavior.RaterParticipantID, &behavior.TargetParticipantID, &behavior.Rating, &behavior.Comment, &behavior.CreatedAt)
	return behavior, err
}

func (s *Store) ListBehaviorRatings(ctx context.Context, ratedDate time.Time) ([]BehaviorRating, error) {
	rows, err := s.db.Query(ctx, `
		select id, rated_date::text, rater_participant_id, target_participant_id, rating, comment, created_at
		from behavior_ratings
		where rated_date = $1::date
		order by id
	`, ratedDate.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ratings := make([]BehaviorRating, 0)
	for rows.Next() {
		var rating BehaviorRating
		if err := rows.Scan(&rating.ID, &rating.RatedDate, &rating.RaterParticipantID, &rating.TargetParticipantID, &rating.Rating, &rating.Comment, &rating.CreatedAt); err != nil {
			return nil, err
		}
		ratings = append(ratings, rating)
	}
	return ratings, rows.Err()
}

func (s *Store) GetTask(ctx context.Context, taskID int64, _ time.Time) (Task, error) {
	var task Task
	err := s.db.QueryRow(ctx, `
 select t.id, t.assignment_id, a.chore_id, a.participant_id, c.title, c.description, p.name, t.due_date::text,
 c.schedule, c.time_window, c.benefit_type, c.execution_mode, t.status, t.completed_at, t.confirmed_at,
 coalesce(avg(conf.rating),0)::float,
 coalesce(round((c.base_value * coalesce(avg(conf.rating),0) / 5.0)::numeric,2),0)::float
 from tasks t join assignments a on a.id=t.assignment_id join chores c on c.id=a.chore_id
 join participants p on p.id=a.participant_id left join confirmations conf on conf.task_id=t.id
 where t.id=$1
 group by t.id,a.chore_id,a.participant_id,c.id,p.name`, taskID).Scan(
		&task.ID, &task.AssignmentID, &task.ChoreID, &task.ParticipantID, &task.ChoreTitle, &task.ChoreDescription, &task.PersonName, &task.DueDate,
		&task.Schedule, &task.TimeWindow, &task.BenefitType, &task.ExecutionMode, &task.Status, &task.CompletedAt, &task.ConfirmedAt, &task.AverageRating, &task.Reward)
	if errors.Is(err, pgx.ErrNoRows) {
		return task, ErrNotFound
	}
	return task, err
}

func (s *Store) Leaderboard(ctx context.Context, period string, at time.Time) ([]LeaderboardEntry, error) {
	start, end := periodBounds(period, at)
	rows, err := s.db.Query(ctx, `
		select p.id, p.name,
		       coalesce(activity.tasks_done, 0)::int as tasks_done,
		       coalesce(planned.tasks_assigned, 0)::int as tasks_assigned,
		       (coalesce(activity.reward, 0)+coalesce(bonus.stars,0))::float as reward,
		       coalesce(activity.average_rating, 0)::float as average_rating,
		       coalesce(behavior.behavior_rating, 0)::float as behavior_rating,
		       coalesce(behavior.behavior_count, 0)::int as behavior_count,
		       (coalesce(behavior.behavior_smiles, 0)+coalesce(bonus.smiles,0))::int as behavior_smiles
		from participants p
		left join lateral (
			select count(*)::int as tasks_assigned
			from assignments a
			join chores c on c.id = a.chore_id and c.active = true
			cross join generate_series($1::date, ($2::date - interval '1 day')::date, interval '1 day') as days(day)
			where a.participant_id = p.id
			  and a.active = true
			  and (
				c.schedule = 'daily'
 or (c.schedule = 'once' and days.day::date = coalesce(c.once_date, a.created_at::date))
				or (c.schedule = 'weekly' and extract(isodow from days.day) = 1)
				or (c.schedule = 'monthly' and extract(day from days.day) = 1)
			  )
		) planned on true
		left join lateral (
			select count(t.id) filter (where t.status <> 'pending')::int as tasks_done,
			       coalesce(round(sum(c.base_value * ratings.avg_rating / 5.0) filter (where t.status = 'confirmed')::numeric, 2), 0)::float as reward,
			       coalesce(round(avg(ratings.avg_rating) filter (where t.status = 'confirmed')::numeric, 2), 0)::float as average_rating
			from assignments a
			join chores c on c.id = a.chore_id and c.active = true
			join tasks t on t.assignment_id = a.id and t.due_date >= $1::date and t.due_date < $2::date
			left join lateral (
				select avg(rating)::float as avg_rating
				from confirmations
				where task_id = t.id
			) ratings on true
			where a.participant_id = p.id
			  and a.active = true
		) activity on true
		left join lateral (
			select round(avg(rating)::numeric, 2)::float as behavior_rating,
			       count(*)::int as behavior_count,
			       coalesce(sum(rating), 0)::int as behavior_smiles
			from behavior_ratings
			where target_participant_id = p.id
			  and rated_date >= $1::date
			  and rated_date < $2::date
		) behavior on true
        left join lateral (select sum(stars) as stars,sum(smiles) as smiles from activity_rewards where participant_id=p.id and earned_date >= $1::date and earned_date < $2::date) bonus on true
		where p.active = true
		order by reward desc, behavior_rating desc, tasks_done desc, tasks_assigned desc, p.id
	`, start.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	for rows.Next() {
		var entry LeaderboardEntry
		if err := rows.Scan(&entry.ParticipantID, &entry.Name, &entry.TasksDone, &entry.TasksAssigned, &entry.Reward, &entry.AverageRating, &entry.BehaviorRating, &entry.BehaviorCount, &entry.BehaviorSmiles); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) ListRewards(ctx context.Context) ([]Reward, error) {
	rows, err := s.db.Query(ctx, `
		select id, title, description, period, reward_type, star_cost, smile_cost, active, created_at
		from rewards
		where active = true
		order by period, reward_type, id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rewards := make([]Reward, 0)
	for rows.Next() {
		var reward Reward
		if err := rows.Scan(&reward.ID, &reward.Title, &reward.Description, &reward.Period, &reward.RewardType, &reward.StarCost, &reward.SmileCost, &reward.Active, &reward.CreatedAt); err != nil {
			return nil, err
		}
		rewards = append(rewards, reward)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(rewards) == 0 {
		return rewards, nil
	}
	if err := s.loadRewardParticipants(ctx, rewards); err != nil {
		return nil, err
	}
	return rewards, nil
}

func (s *Store) CreateReward(ctx context.Context, reward Reward) (Reward, error) {
	reward, err := domain.NormalizeReward(reward)
	if err != nil {
		return reward, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return reward, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		insert into rewards (title, description, period, reward_type, star_cost, smile_cost)
		values ($1, $2, $3, $4, $5, $6)
		returning id, title, description, period, reward_type, star_cost, smile_cost, active, created_at
	`, reward.Title, reward.Description, reward.Period, reward.RewardType, reward.StarCost, reward.SmileCost).
		Scan(&reward.ID, &reward.Title, &reward.Description, &reward.Period, &reward.RewardType, &reward.StarCost, &reward.SmileCost, &reward.Active, &reward.CreatedAt)
	if err != nil {
		return reward, err
	}
	if err := syncRewardParticipants(ctx, tx, reward.ID, reward.ParticipantIDs); err != nil {
		return reward, err
	}
	if err := tx.Commit(ctx); err != nil {
		return reward, err
	}
	rewards, err := s.ListRewards(ctx)
	if err != nil {
		return reward, err
	}
	for _, item := range rewards {
		if item.ID == reward.ID {
			return item, nil
		}
	}
	return reward, nil
}

func (s *Store) DeleteReward(ctx context.Context, rewardID int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `update rewards set active = false where id = $1`, rewardID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err = tx.Exec(ctx, `update reward_participants set active = false where reward_id = $1`, rewardID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) loadRewardParticipants(ctx context.Context, rewards []Reward) error {
	rewardByID := make(map[int64]*Reward, len(rewards))
	ids := make([]int64, 0, len(rewards))
	for index := range rewards {
		rewards[index].ParticipantIDs = []int64{}
		rewards[index].ParticipantNames = []string{}
		rewardByID[rewards[index].ID] = &rewards[index]
		ids = append(ids, rewards[index].ID)
	}
	rows, err := s.db.Query(ctx, `
		select rp.reward_id, p.id, p.name
		from reward_participants rp
		join participants p on p.id = rp.participant_id
		where rp.active = true and p.active = true and rp.reward_id = any($1)
		order by rp.reward_id, p.id
	`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rewardID int64
		var participantID int64
		var name string
		if err := rows.Scan(&rewardID, &participantID, &name); err != nil {
			return err
		}
		reward := rewardByID[rewardID]
		if reward == nil {
			continue
		}
		reward.ParticipantIDs = append(reward.ParticipantIDs, participantID)
		reward.ParticipantNames = append(reward.ParticipantNames, name)
	}
	return rows.Err()
}

func syncRewardParticipants(ctx context.Context, tx pgx.Tx, rewardID int64, participantIDs []int64) error {
	_, err := tx.Exec(ctx, `update reward_participants set active = false where reward_id = $1`, rewardID)
	if err != nil {
		return err
	}
	for _, participantID := range participantIDs {
		if participantID == 0 {
			continue
		}
		_, err := tx.Exec(ctx, `
			insert into reward_participants (reward_id, participant_id)
			values ($1, $2)
			on conflict (reward_id, participant_id) do update set active = true
		`, rewardID, participantID)
		if err != nil {
			return err
		}
	}
	return nil
}

func periodBounds(period string, at time.Time) (time.Time, time.Time) {
	year, month, day := at.Date()
	location := at.Location()
	if period == "day" {
		start := time.Date(year, month, day, 0, 0, 0, 0, location)
		return start, start.AddDate(0, 0, 1)
	}
	if period == "month" {
		start := time.Date(year, month, 1, 0, 0, 0, 0, location)
		return start, start.AddDate(0, 1, 0)
	}
	current := time.Date(year, month, day, 0, 0, 0, 0, location)
	weekday := int(current.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	start := current.AddDate(0, 0, -(weekday - 1))
	return start, start.AddDate(0, 0, 7)
}

var (
	ErrNotFound      = domain.ErrNotFound
	ErrInvalidRating = domain.ErrInvalidRating
	ErrInvalidPIN    = domain.ErrInvalidPIN
)
