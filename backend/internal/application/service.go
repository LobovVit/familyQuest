package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lobov/familyquest/backend/internal/domain"
)

// Repository is the persistence port consumed by application use cases.
type Repository interface {
	HelperRepository
	NotificationRepository
	MCPRepository
	DeviceRepository
	LearningRepository
	FamilyRepository
	ProfileRepository
	WriteAccessRepository
	Ping(context.Context) error
	GetParticipant(context.Context, int64) (domain.Participant, error)
	ListParticipants(context.Context) ([]domain.Participant, error)
	CreateParticipant(context.Context, domain.Participant, string) (domain.Participant, error)
	DeleteParticipant(context.Context, int64) error
	RenameParticipant(context.Context, int64, string) (domain.Participant, error)
	UpdateParticipantPIN(context.Context, int64, string) (domain.Participant, error)
	VerifyParticipantPIN(context.Context, int64, string) (domain.Participant, error)
	ListChores(context.Context) ([]domain.Chore, error)
	CreateChore(context.Context, domain.Chore) (domain.Chore, error)
	UpdateChore(context.Context, domain.Chore) (domain.Chore, error)
	ListAssignments(context.Context) ([]domain.Assignment, error)
	CreateAssignment(context.Context, int64, int64) (domain.Assignment, error)
	ListTasks(context.Context, time.Time) ([]domain.Task, error)
	ListWeekPlan(context.Context, time.Time) ([]domain.WeekPlanItem, error)
	TaskOwner(context.Context, int64) (int64, error)
	CompleteTask(context.Context, int64, int64) (domain.Task, error)
	ConfirmTask(context.Context, int64, int64, int, string) (domain.Task, error)
	Leaderboard(context.Context, string, time.Time) ([]domain.LeaderboardEntry, error)
	ListBehaviorRatings(context.Context, time.Time) ([]domain.BehaviorRating, error)
	RateBehavior(context.Context, time.Time, int64, int64, int, string) (domain.BehaviorRating, error)
	ListRewards(context.Context) ([]domain.Reward, error)
	CreateReward(context.Context, domain.Reward) (domain.Reward, error)
	DeleteReward(context.Context, int64) error
	ExportBackup(context.Context) (BackupData, error)
	ImportBackup(context.Context, BackupData) error
}

// Tokens is the authentication port consumed by use cases.
type Tokens interface {
	Issue(domain.Participant) (string, error)
	IssueConfirmation(domain.Principal) (string, error)
	Parse(string) (domain.Principal, error)
}

type Service struct {
	familyID int64
	repo     Repository
	tokens   Tokens
	now      func() time.Time
}

func New(repo Repository, tokens Tokens) *Service {
	return &Service{repo: repo, tokens: tokens, now: time.Now}
}
func (s *Service) Ready(c context.Context) error { return s.repo.Ping(c) }
func (s *Service) Authenticate(c context.Context, id int64, pin string) (domain.Participant, string, error) {
	if err := domain.ValidatePIN(pin); err != nil {
		return domain.Participant{}, "", err
	}
	p, err := s.repo.VerifyParticipantPIN(c, id, pin)
	if err != nil {
		return p, "", err
	}
	p.FamilyID = s.familyID
	t, err := s.tokens.Issue(p)
	return p, t, err
}
func (s *Service) ParseToken(c context.Context, token string) (domain.Principal, error) {
	p, err := s.tokens.Parse(token)
	if err != nil {
		return domain.Principal{}, err
	}
	if p.ConfirmedUntil != 0 || p.FamilyID != s.familyID {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	participant, err := s.repo.GetParticipant(c, p.ParticipantID)
	if err != nil {
		return domain.Principal{}, err
	}
	if !participant.Active || participant.Role != p.Role || participant.SessionVersion != p.SessionVersion {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	if p.MCPGrantID != "" {
		g, err := s.repo.MCPGrant(c, p.MCPGrantID, p.ParticipantID, p.SessionVersion, s.now())
		if err != nil {
			return domain.Principal{}, err
		}
		p.MCPReadOnly = g.ReadOnly
	}
	return p, nil
}
func (s *Service) ListParticipants(c context.Context) ([]domain.Participant, error) {
	return s.repo.ListParticipants(c)
}
func (s *Service) CreateParticipant(c context.Context, actor domain.Principal, p domain.Participant, pin string) (domain.Participant, error) {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return domain.Participant{}, err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Participant{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return p, domain.ErrForbidden
	}

	if e := domain.ValidatePIN(pin); e != nil {
		return p, e
	}
	if p.Role == "" {
		p.Role = domain.RoleChild
	}
	if e := domain.ValidateRole(p.Role); e != nil {
		return p, e
	}
	if s.familyID > 0 && p.Role == domain.RoleSchool {
		return p, domain.ErrInvalidRole
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, domain.ErrInvalidInput
	}
	return s.repo.CreateParticipant(c, p, pin)
}
func (s *Service) DeleteParticipant(c context.Context, actor domain.Principal, id int64) error {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.ErrForbidden
	}
	if !actor.IsParent() {
		return domain.ErrForbidden
	}

	return s.repo.DeleteParticipant(c, id)
}

// Names are local profile settings, not paid features. Scope and role still apply.
func (s *Service) RenameParticipant(c context.Context, actor domain.Principal, id int64, name string) (domain.Participant, error) {
	if (s.familyID > 0 && actor.FamilyID != s.familyID) || !actor.IsParent() || actor.MCPGrantID != "" {
		return domain.Participant{}, domain.ErrForbidden
	}
	name = strings.TrimSpace(name)
	if id <= 0 || domain.ValidateFamilyName(name) != nil {
		return domain.Participant{}, domain.ErrInvalidInput
	}
	return s.repo.RenameParticipant(c, id, name)
}
func (s *Service) UpdateParticipantPIN(c context.Context, actor domain.Principal, id int64, pin, proof string) (domain.Participant, error) {
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Participant{}, domain.ErrForbidden
	}
	if err := s.CheckConfirmation(c, actor, proof); err != nil {
		return domain.Participant{}, err
	}
	if !actor.IsParent() {
		return domain.Participant{}, domain.ErrForbidden
	}

	if e := domain.ValidatePIN(pin); e != nil {
		return domain.Participant{}, e
	}
	return s.repo.UpdateParticipantPIN(c, id, pin)
}
func (s *Service) ListChores(c context.Context) ([]domain.Chore, error) { return s.repo.ListChores(c) }
func (s *Service) CreateChore(c context.Context, actor domain.Principal, v domain.Chore) (domain.Chore, error) {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return domain.Chore{}, err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Chore{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return v, domain.ErrForbidden
	}

	v, err := domain.NormalizeChore(v)
	if err != nil {
		return v, err
	}
	return s.repo.CreateChore(c, v)
}
func (s *Service) UpdateChore(c context.Context, actor domain.Principal, v domain.Chore) (domain.Chore, error) {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return domain.Chore{}, err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Chore{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return v, domain.ErrForbidden
	}

	v, err := domain.NormalizeChore(v)
	if err != nil {
		return v, err
	}
	return s.repo.UpdateChore(c, v)
}
func (s *Service) ListAssignments(c context.Context) ([]domain.Assignment, error) {
	return s.repo.ListAssignments(c)
}
func (s *Service) CreateAssignment(c context.Context, actor domain.Principal, a, b int64) (domain.Assignment, error) {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return domain.Assignment{}, err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Assignment{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return domain.Assignment{}, domain.ErrForbidden
	}

	if a <= 0 || b <= 0 {
		return domain.Assignment{}, domain.ErrInvalidInput
	}
	return s.repo.CreateAssignment(c, a, b)
}
func (s *Service) ListTasks(c context.Context, d time.Time) ([]domain.Task, error) {
	return s.repo.ListTasks(c, d)
}
func (s *Service) ListWeekPlan(c context.Context, d time.Time) ([]domain.WeekPlanItem, error) {
	return s.repo.ListWeekPlan(c, d)
}
func (s *Service) CompleteTask(c context.Context, p domain.Principal, id int64) (domain.Task, error) {
	if err := s.writable(c, p, taskCompletion); err != nil {
		return domain.Task{}, err
	}
	if s.familyID > 0 && p.FamilyID != s.familyID {
		return domain.Task{}, domain.ErrForbidden
	}
	owner, e := s.repo.TaskOwner(c, id)
	if e != nil {
		return domain.Task{}, e
	}
	if !domain.CanComplete(p, owner) {
		return domain.Task{}, domain.ErrForbidden
	}
	return s.repo.CompleteTask(c, id, p.ParticipantID)
}
func (s *Service) ConfirmTask(c context.Context, p domain.Principal, id int64, r int, comment string) (domain.Task, error) {
	if err := s.writable(c, p, taskConfirmation); err != nil {
		return domain.Task{}, err
	}
	if s.familyID > 0 && p.FamilyID != s.familyID {
		return domain.Task{}, domain.ErrForbidden
	}
	if !p.IsParent() {
		return domain.Task{}, domain.ErrForbidden
	}
	if err := domain.ValidateRating(r); err != nil {
		return domain.Task{}, err
	}
	owner, err := s.repo.TaskOwner(c, id)
	if err != nil {
		return domain.Task{}, err
	}
	if owner == p.ParticipantID {
		return domain.Task{}, domain.ErrForbidden
	}
	return s.repo.ConfirmTask(c, id, p.ParticipantID, r, comment)
}
func (s *Service) Leaderboard(c context.Context, p string, d time.Time) ([]domain.LeaderboardEntry, error) {
	return s.repo.Leaderboard(c, p, d)
}
func (s *Service) ListBehaviorRatings(c context.Context, d time.Time) ([]domain.BehaviorRating, error) {
	return s.repo.ListBehaviorRatings(c, d)
}
func (s *Service) RateBehavior(c context.Context, p domain.Principal, d time.Time, target int64, r int, comment string) (domain.BehaviorRating, error) {
	if err := s.writable(c, p, interactiveMutation); err != nil {
		return domain.BehaviorRating{}, err
	}
	if s.familyID > 0 && p.FamilyID != s.familyID {
		return domain.BehaviorRating{}, domain.ErrForbidden
	}
	if p.ParticipantID <= 0 || (!p.IsParent() && p.Role != domain.RoleChild) {
		return domain.BehaviorRating{}, domain.ErrForbidden
	}
	if err := domain.ValidateRating(r); err != nil {
		return domain.BehaviorRating{}, err
	}
	if target <= 0 || target == p.ParticipantID {
		return domain.BehaviorRating{}, domain.ErrInvalidInput
	}
	if _, err := s.repo.GetParticipant(c, target); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			return domain.BehaviorRating{}, domain.ErrNotFound
		}
		return domain.BehaviorRating{}, err
	}
	return s.repo.RateBehavior(c, d, p.ParticipantID, target, r, comment)
}
func (s *Service) ListRewards(c context.Context) ([]domain.Reward, error) {
	return s.repo.ListRewards(c)
}
func (s *Service) CreateReward(c context.Context, actor domain.Principal, v domain.Reward) (domain.Reward, error) {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return domain.Reward{}, err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.Reward{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return v, domain.ErrForbidden
	}

	v, err := domain.NormalizeReward(v)
	if err != nil {
		return v, err
	}
	return s.repo.CreateReward(c, v)
}
func (s *Service) DeleteReward(c context.Context, actor domain.Principal, id int64) error {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.ErrForbidden
	}
	if !actor.IsParent() {
		return domain.ErrForbidden
	}
	return s.repo.DeleteReward(c, id)
}
func (s *Service) ExportBackup(c context.Context, actor domain.Principal) (BackupData, error) {
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return BackupData{}, domain.ErrForbidden
	}
	if !actor.IsParent() {
		return BackupData{}, domain.ErrForbidden
	}
	return s.repo.ExportBackup(c)
}
func (s *Service) ImportBackup(c context.Context, actor domain.Principal, b BackupData, proof string) error {
	if err := s.writable(c, actor, interactiveMutation); err != nil {
		return err
	}
	if s.familyID > 0 && actor.FamilyID != s.familyID {
		return domain.ErrForbidden
	}
	if err := s.CheckConfirmation(c, actor, proof); err != nil {
		return err
	}
	if !actor.IsParent() {
		return domain.ErrForbidden
	}
	if err := b.Validate(); err != nil {
		return err
	}
	return s.repo.ImportBackup(c, b)
}

// NewForFamily constructs a service with a family-bound repository and tokens.
// NewForFamily создаёт сервис с репозиторием и токенами выбранной семьи.
func NewForFamily(repo Repository, tokens Tokens, id int64) *Service {
	s := New(repo, tokens)
	s.familyID = id
	return s
}

// AccountSession is called only after the platform validates adult credentials.
// AccountSession вызывается только после проверки аккаунта взрослого платформой.
func (s *Service) AccountSession(ctx context.Context, id int64) (LoginResult, error) {
	p, e := s.repo.GetParticipant(ctx, id)
	if e != nil {
		return LoginResult{}, e
	}
	if !p.Active || p.Role != domain.RoleParent {
		return LoginResult{}, domain.ErrUnauthorized
	}
	p.FamilyID = s.familyID
	t, e := s.tokens.Issue(p)
	return LoginResult{Participant: p, Token: t}, e
}
