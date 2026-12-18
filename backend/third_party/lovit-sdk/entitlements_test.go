package sdk

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEntitlementsNeverFollowRedirectsOrAcceptOversizedData(t *testing.T) {
	for _, tc := range []string{"redirect", "oversized", "offline"} {
		t.Run(tc, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/entitlements/check" {
					t.Error("service credential redirected")
					return
				}
				switch tc {
				case "redirect":
					http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
				case "oversized":
					fmt.Fprint(w, `{"productId":"product","subjectRef":"product:workspace","access":"suspended"}`+strings.Repeat(" ", 65536))
				case "offline":
					http.Error(w, "unavailable", http.StatusServiceUnavailable)
				}
			}))
			defer server.Close()
			client := Entitlements{Origin: server.URL, Key: "fixture", ProductID: "product", HTTP: server.Client()}
			if a, err := client.Check(context.Background(), "workspace"); err == nil || a.Writable {
				t.Fatal(a, err)
			}
		})
	}
}

func TestEntitlementExpiryAndIsolation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	raw := []byte(`{"productId":"product","subjectRef":"product:ws","subscriptionId":"id","access":"active","reason":"registration_pilot","paid":false,"validUntil":"2026-01-01T00:00:00Z","features":{"core":true}}`)
	if a, err := ParseEntitlement(raw, "product", "product:ws", now.Add(-time.Nanosecond)); err != nil || !a.Writable {
		t.Fatal(a, err)
	}
	if a, err := ParseEntitlement(raw, "product", "product:ws", now); err != nil || a.Writable || a.State != "expired" {
		t.Fatal(a, err)
	}
	for _, pair := range [][2]string{{"other", "product:ws"}, {"product", "product:another"}} {
		if a, err := ParseEntitlement(raw, pair[0], pair[1], now.Add(-time.Hour)); err == nil || a.Writable {
			t.Fatal(a, err)
		}
	}
}
