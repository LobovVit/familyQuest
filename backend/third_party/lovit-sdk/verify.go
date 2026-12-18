// Package sdk implements the protocol contracts shared by LOVIT products.
// Products own browser state, workspace resolution and session revocation.
package sdk

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Verifier is bound to the issuer from discovery and one product client.
type Verifier struct {
	tokens   *oidc.IDTokenVerifier
	clientID string
}

type Identity struct {
	Issuer, Subject, SessionID string
	IssuedAt                   time.Time
}

type Logout struct {
	Identity
	TokenID string
}

func NewVerifier(provider *oidc.Provider, clientID string) *Verifier {
	return &Verifier{tokens: provider.Verifier(&oidc.Config{
		ClientID: clientID, SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256},
	}), clientID: clientID}
}

// Login validates the signed token for a previously consumed, browser-bound flow.
func (v *Verifier) Login(ctx context.Context, raw, nonce string, now time.Time) (Identity, error) {
	fail := errors.New("invalid ID token")
	id, err := v.tokens.Verify(ctx, raw)
	if err != nil || v.clientID == "" || id.Subject == "" || len(id.Subject) > 512 || nonce == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(nonce)) != 1 {
		return Identity{}, fail
	}
	var c struct {
		AuthorizedParty string          `json:"azp"`
		SessionID       string          `json:"sid"`
		Issued          int64           `json:"iat"`
		Events          json.RawMessage `json:"events"`
	}
	if id.Claims(&c) != nil || (c.AuthorizedParty != "" && c.AuthorizedParty != v.clientID) || (len(id.Audience) > 1 && c.AuthorizedParty != v.clientID) || len(c.SessionID) > 512 || len(c.Events) > 0 {
		return Identity{}, fail
	}
	issued := time.Unix(c.Issued, 0)
	if c.Issued <= 0 || issued.After(now.Add(time.Minute)) {
		return Identity{}, fail
	}
	return Identity{Issuer: id.Issuer, Subject: id.Subject, SessionID: c.SessionID, IssuedAt: issued}, nil
}

// Backchannel validates a signed logout event. The product persists TokenID
// for replay protection and revokes sessions no newer than IssuedAt.
func (v *Verifier) Backchannel(ctx context.Context, raw string, now time.Time) (Logout, error) {
	fail := errors.New("invalid logout token")
	id, err := v.tokens.Verify(ctx, raw)
	if err != nil || v.clientID == "" {
		return Logout{}, fail
	}
	var c struct {
		SessionID string                     `json:"sid"`
		TokenID   string                     `json:"jti"`
		Issued    int64                      `json:"iat"`
		Nonce     json.RawMessage            `json:"nonce"`
		Events    map[string]json.RawMessage `json:"events"`
	}
	if id.Claims(&c) != nil || c.TokenID == "" || len(c.Nonce) > 0 || (id.Subject == "" && c.SessionID == "") || len(c.SessionID) > 512 || len(id.Subject) > 512 {
		return Logout{}, fail
	}
	event, ok := c.Events["http://schemas.openid.net/event/backchannel-logout"]
	var object map[string]json.RawMessage
	if !ok || json.Unmarshal(event, &object) != nil || object == nil || len(object) != 0 {
		return Logout{}, fail
	}
	issued := time.Unix(c.Issued, 0)
	if issued.After(now.Add(time.Minute)) || issued.Before(now.Add(-16*time.Minute)) {
		return Logout{}, fail
	}
	return Logout{Identity: Identity{Issuer: id.Issuer, Subject: id.Subject, SessionID: c.SessionID, IssuedAt: issued}, TokenID: c.TokenID}, nil
}
