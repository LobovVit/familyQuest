package application

import (
	"context"
	"errors"
	"github.com/lobov/familyquest/backend/internal/domain"
	"testing"
)

type testLOVITEvents struct {
	cursor   int64
	events   []domain.LOVITEvent
	rights   domain.LOVITEntitlement
	checkErr error
	bindings []int64
}

func (f *testLOVITEvents) LOVITEventCursor(context.Context) (int64, error) { return f.cursor, nil }
func (f *testLOVITEvents) AdvanceLOVITEventCursor(_ context.Context, id int64) error {
	f.cursor = id
	return nil
}
func (f *testLOVITEvents) AutoBindLOVIT(_ context.Context, id int64, _ domain.LOVITEntitlement, _ string) error {
	f.bindings = append(f.bindings, id)
	return nil
}
func (f *testLOVITEvents) Events(_ context.Context, after int64) ([]domain.LOVITEvent, error) {
	var out []domain.LOVITEvent
	for _, e := range f.events {
		if e.ID > after {
			out = append(out, e)
		}
	}
	return out, nil
}
func (f *testLOVITEvents) Check(_ context.Context, ref, sub string) (domain.LOVITEntitlement, error) {
	if ref != "familyquest:7" || sub != "sub_test" {
		return domain.LOVITEntitlement{}, errors.New("bad scope")
	}
	return f.rights, f.checkErr
}
func TestDiscoverLOVITRetriesAndOnlyBindsCurrentAccess(t *testing.T) {
	ctx := context.Background()
	f := &testLOVITEvents{events: []domain.LOVITEvent{
		{ID: 1, SubscriptionID: "sub_test", SubjectRef: "other:7", Revision: 0},
		{ID: 2, SubscriptionID: "sub_test", SubjectRef: "familyquest:7", Revision: 1},
	}, rights: domain.LOVITEntitlement{Access: "active", Paid: true, Revision: 1}, checkErr: errors.New("offline")}
	if e := DiscoverLOVIT(ctx, f, f, "test"); e == nil || f.cursor != 1 || len(f.bindings) != 0 {
		t.Fatal("cursor ignored failure", e, f.cursor, f.bindings)
	}
	f.checkErr = nil
	if e := DiscoverLOVIT(ctx, f, f, "test"); e != nil || f.cursor != 2 || len(f.bindings) != 1 || f.bindings[0] != 7 {
		t.Fatal("did not apply paid access exactly once", e, f.cursor, f.bindings)
	}
	if e := DiscoverLOVIT(ctx, f, f, "test"); e != nil || len(f.bindings) != 1 {
		t.Fatal("duplicate replay", e)
	}
	f.events = append(f.events, domain.LOVITEvent{ID: 3, SubscriptionID: "sub_test", SubjectRef: "familyquest:7", Revision: 2})
	f.rights = domain.LOVITEntitlement{Access: "active", Reason: "registration_pilot", Revision: 2}
	if e := DiscoverLOVIT(ctx, f, f, "test"); e != nil || f.cursor != 3 || len(f.bindings) != 1 {
		t.Fatal("trial bound as payment", e)
	}
}
