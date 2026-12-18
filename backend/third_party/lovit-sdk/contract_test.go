package sdk

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The Python adapter consumes the exact same vectors as the Go core policy.
func TestCommonAccessContract(t *testing.T) {
	var corpus struct {
		Now   time.Time
		Base  map[string]any
		Cases []struct {
			Name, Want string
			Set        map[string]any
			Drop       []string
		}
	}
	raw, err := os.ReadFile("testdata/access.json")
	if err != nil || json.Unmarshal(raw, &corpus) != nil || corpus.Now.IsZero() || len(corpus.Cases) == 0 {
		t.Fatal("invalid contract fixture", err)
	}
	for _, c := range corpus.Cases {
		t.Run(c.Name, func(t *testing.T) {
			v := map[string]any{}
			for k, x := range corpus.Base {
				v[k] = x
			}
			for k, x := range c.Set {
				v[k] = x
			}
			for _, k := range c.Drop {
				delete(v, k)
			}
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ParseEntitlement(b, "lovit-health", "lovit-health:fixture", corpus.Now)
			state := a.State
			if err != nil {
				state = "invalid"
			}
			if state != c.Want || a.Writable != (state == "active") {
				t.Fatalf("expected %s, got %+v, %v", c.Want, a, err)
			}
			if state == "active" && (a.Pilot != (c.Name == "pilot") || a.Lifetime != (c.Name == "lifetime")) {
				t.Fatal("wrong grant type")
			}
		})
	}
}

func TestBoundPlanRetainsLimitsWithoutGrantingCore(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	raw := []byte(`{"productId":"lovit-ritm","subjectRef":"ritm:example","subscriptionId":"sub_demo","access":"active","paid":true,"reason":"confirmed_payment","validUntil":"2026-01-02T00:00:00Z","features":{"coaching":true},"limits":{"clients":12}}`)
	grant, err := ParseGrant(raw, "lovit-ritm", "ritm:example", "sub_demo", now)
	if err != nil || grant.SubscriptionID != "sub_demo" || !grant.Features["coaching"] || grant.Limits["clients"] != 12 {
		t.Fatal(grant, err)
	}
	if a, err := coreAccess(grant, nil); err == nil || a.Writable {
		t.Fatal("coaching was interpreted as a core grant")
	}
	if _, err := ParseGrant(raw, "lovit-ritm", "ritm:example", "different", now); err == nil {
		t.Fatal("wrong subscription")
	}
}
