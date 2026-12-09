package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lobov/familyquest/backend/internal/domain"
)

type EventStore interface {
	LOVITEventCursor(context.Context) (int64, error)
	AdvanceLOVITEventCursor(context.Context, int64) error
	AutoBindLOVIT(context.Context, int64, domain.LOVITEntitlement, string) error
}
type EventReader interface {
	Checker
	Events(context.Context, int64) ([]domain.LOVITEvent, error)
}

// DiscoverLOVIT consumes one service-scoped event page. Events are hints, not
// rights: fetch the current authoritative entitlement before binding a family.
// Existing bindings continue to reconcile separately even when this feed fails.
func DiscoverLOVIT(ctx context.Context, store EventStore, client EventReader, operator string) error {
	cursor, err := store.LOVITEventCursor(ctx)
	if err != nil {
		return err
	}
	list, err := client.Events(ctx, cursor)
	if err != nil {
		return err
	}
	last := cursor
	for _, event := range list {
		if event.ID <= last || event.Revision < 0 {
			return fmt.Errorf("invalid LOVIT event page")
		}
		last = event.ID
	}
	for _, event := range list {
		id, e := strconv.ParseInt(strings.TrimPrefix(event.SubjectRef, "familyquest:"), 10, 64)
		if e == nil && id > 0 && event.SubjectRef == fmt.Sprintf("familyquest:%d", id) {
			if !strings.HasPrefix(event.SubscriptionID, "sub_") || len(event.SubscriptionID) > 128 {
				return fmt.Errorf("invalid LOVIT subscription reference")
			}
			current, e := client.Check(ctx, event.SubjectRef, event.SubscriptionID)
			if e != nil {
				return e
			}
			if current.Revision < event.Revision {
				return fmt.Errorf("LOVIT entitlement revision is behind event")
			}
			if current.Access == "active" && (current.Paid || current.Lifetime) {
				if e = store.AutoBindLOVIT(ctx, id, current, operator); e != nil && !errors.Is(e, domain.ErrForbidden) {
					return e
				}
			}
		}
		if e := store.AdvanceLOVITEventCursor(ctx, event.ID); e != nil {
			return e
		}
	}
	return nil
}
