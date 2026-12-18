package sdk

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
)

func TestSignedTokenBoundaries(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	ctx := context.Background()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.invalid"
	verifier := Verifier{clientID: "product", tokens: oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: "product", SupportedSigningAlgs: []string{oidc.ES256}, Now: func() time.Time { return now }})}
	sign := func(extra map[string]any) string {
		t.Helper()
		fields := map[string]any{"iss": issuer, "aud": "product", "sub": "person", "sid": "session", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
		for k, v := range extra {
			fields[k] = v
		}
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		token, err := signer.Sign(b)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := token.CompactSerialize()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	login := sign(map[string]any{"nonce": "one-use"})
	if user, err := verifier.Login(ctx, login, "one-use", now); err != nil || user.Subject != "person" || user.SessionID != "session" {
		t.Fatal(user, err)
	}
	if _, err := verifier.Login(ctx, login, "wrong", now); err == nil {
		t.Fatal("nonce mismatch accepted")
	}
	if _, err := verifier.Backchannel(ctx, login, now); err == nil {
		t.Fatal("login accepted as logout")
	}
	const event = "http://schemas.openid.net/event/backchannel-logout"
	base := func() map[string]any {
		return map[string]any{"events": map[string]any{event: struct{}{}}, "jti": "logout-id"}
	}
	logout := sign(base())
	if msg, err := verifier.Backchannel(ctx, logout, now); err != nil || msg.Subject != "person" || msg.TokenID != "logout-id" || !msg.IssuedAt.Equal(now) {
		t.Fatal(msg, err)
	}
	if _, err := verifier.Login(ctx, logout, "", now); err == nil {
		t.Fatal("logout accepted as login")
	}
	for _, bad := range []map[string]any{
		{"aud": "other"}, {"iss": "https://other.invalid"}, {"iat": now.Add(-17 * time.Minute).Unix()}, {"iat": now.Add(2 * time.Minute).Unix()},
		{"exp": now.Add(-time.Second).Unix()}, {"jti": ""}, {"sid": "", "sub": ""}, {"nonce": nil}, {"events": map[string]any{event: nil}},
	} {
		data := base()
		for k, v := range bad {
			data[k] = v
		}
		if _, err := verifier.Backchannel(ctx, sign(data), now); err == nil {
			t.Errorf("accepted invalid logout %v", bad)
		}
	}
}
