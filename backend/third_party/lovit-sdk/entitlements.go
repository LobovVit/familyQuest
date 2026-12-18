package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// Access never grants writes on malformed, mismatched or expired responses.
type Access struct {
	Writable        bool
	State           string
	Until           time.Time
	Pilot, Lifetime bool
}

// Entitlements uses the product's server-side credentials. It stores no user state.
type Entitlements struct {
	Origin, Key, ProductID string
	HTTP                   *http.Client
}

func (c Entitlements) Check(ctx context.Context, workspace string) (Access, error) {
	return c.request(ctx, "/v1/entitlements/check", workspace, nil)
}

func (c Entitlements) ResolveWorkspace(ctx context.Context, workspace, issuer, subject string) (Access, error) {
	return c.request(ctx, "/v1/workspaces/resolve", workspace, map[string]string{"issuer": issuer, "subject": subject})
}

func (c Entitlements) ResolveComplimentary(ctx context.Context, workspace, issuer, subject string) (Access, error) {
	return c.request(ctx, "/v1/complimentary/resolve", workspace, map[string]string{"issuer": issuer, "subject": subject})
}

func (c Entitlements) request(ctx context.Context, path, workspace string, payload map[string]string) (Access, error) {
	if workspace == "" {
		return Access{}, errors.New("missing workspace")
	}
	return coreAccess(c.fetch(ctx, path, c.ProductID+":"+workspace, "", payload))
}

// CheckBound uses the product's exact stored reference and subscription.
// Products with teaching or coaching plans must still enforce their own limits.
func (c Entitlements) CheckBound(ctx context.Context, ref, subscription string) (Grant, error) {
	if subscription == "" {
		return Grant{}, errors.New("missing subscription")
	}
	return c.fetch(ctx, "/v1/entitlements/check", ref, subscription, nil)
}

// ResolveBoundComplimentary checks only pilot or lifetime grants for a verified owner.
func (c Entitlements) ResolveBoundComplimentary(ctx context.Context, ref, issuer, subject string) (Grant, error) {
	g, err := c.fetch(ctx, "/v1/complimentary/resolve", ref, "", map[string]string{"issuer": issuer, "subject": subject})
	if err == nil && g.State == "active" && !g.Pilot && !g.Lifetime {
		return Grant{}, errors.New("expected explicit complimentary grant")
	}
	return g, err
}

func (c Entitlements) fetch(ctx context.Context, path, ref, subscription string, payload map[string]string) (Grant, error) {
	if ref == "" || c.ProductID == "" || c.Key == "" || c.HTTP == nil {
		return Grant{}, errors.New("missing entitlement configuration or workspace")
	}
	if payload == nil {
		payload = map[string]string{}
	} else if payload["issuer"] == "" || payload["subject"] == "" {
		return Grant{}, errors.New("missing verified identity")
	}

	payload["subjectRef"] = ref
	b, err := json.Marshal(payload)
	if err != nil {
		return Grant{}, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Origin+path, bytes.NewReader(b))
	if err != nil {
		return Grant{}, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+c.Key)
	// Never forward service credentials to a redirect target.
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(r)
	if err != nil {
		return Grant{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Grant{}, errors.New("portal unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return Grant{}, errors.New("invalid entitlement")
	}
	return ParseGrant(raw, c.ProductID, ref, subscription, time.Now())
}

// Grant is the validated Portal result before product-specific authorization.
// An active subscription alone does not grant writes, a role or object access.
type Grant struct {
	State, SubscriptionID string
	Pilot, Lifetime       bool
	Until                 time.Time
	Features              map[string]bool
	Limits                map[string]int
}

// ParseGrant validates the shared contract. Supply subscription for a known
// binding. A missing binding cannot be interpreted as a grant.
func ParseGrant(raw []byte, productID, ref, subscription string, now time.Time) (Grant, error) {
	var v struct {
		ProductID      string          `json:"productId"`
		SubjectRef     string          `json:"subjectRef"`
		SubscriptionID string          `json:"subscriptionId"`
		Access         string          `json:"access"`
		Reason         json.RawMessage `json:"reason"`
		Paid           *bool           `json:"paid"`
		Lifetime       json.RawMessage `json:"lifetime"`
		ValidUntil     json.RawMessage `json:"validUntil"`
		Features       map[string]bool `json:"features"`
		Limits         map[string]int  `json:"limits"`
	}
	fail := errors.New("invalid entitlement")
	if json.Unmarshal(raw, &v) != nil || productID == "" || ref == "" || v.ProductID != productID || v.SubjectRef != ref {
		return Grant{}, fail
	}
	g := Grant{State: v.Access}
	if v.Access == "not_registered" {
		return g, nil
	}
	if subscription != "" && v.SubscriptionID != subscription {
		return Grant{}, fail
	}
	switch v.Access {
	case "expired", "suspended":
		return g, nil
	case "active":
	default:
		return Grant{}, fail
	}
	if v.SubscriptionID == "" || v.Paid == nil {
		return Grant{}, fail
	}
	var reason string
	if len(v.Reason) > 0 && (string(v.Reason) == "null" || json.Unmarshal(v.Reason, &reason) != nil) {
		return Grant{}, fail
	}
	g.SubscriptionID, g.Features, g.Limits = v.SubscriptionID, v.Features, v.Limits
	switch string(v.Lifetime) {
	case "true":
		if reason != "complimentary_lifetime" || *v.Paid || string(v.ValidUntil) != "null" {
			return Grant{}, fail
		}
		g.Lifetime = true
		return g, nil
	case "", "false":
	default:
		return Grant{}, fail
	}
	g.Pilot = !*v.Paid && reason == "registration_pilot"
	// Legacy responses used "paid" or omitted the reason.
	paid := *v.Paid && (reason == "confirmed_payment" || reason == "paid" || reason == "")
	if (!g.Pilot && !paid) || json.Unmarshal(v.ValidUntil, &g.Until) != nil || g.Until.IsZero() {
		return Grant{}, fail
	}
	if !now.Before(g.Until) {
		g.State = "expired"
	}
	return g, nil
}

// ParseEntitlement implements the common core feature policy.
func ParseEntitlement(raw []byte, productID, ref string, now time.Time) (Access, error) {
	return coreAccess(ParseGrant(raw, productID, ref, "", now))
}

func coreAccess(g Grant, err error) (Access, error) {
	if err != nil {
		return Access{}, err
	}
	if g.SubscriptionID != "" && !g.Features["core"] {
		return Access{}, errors.New("missing core feature")
	}
	return Access{State: g.State, Writable: g.State == "active", Until: g.Until, Pilot: g.Pilot, Lifetime: g.Lifetime}, nil
}
