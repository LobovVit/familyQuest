package provisioning

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lobov/familyquest/backend/internal/domain"
)

type registrarFunc func(context.Context, string, string, domain.FamilyRegistration) (int64, error)

func (f registrarFunc) RegisterFamily(c context.Context, i, s string, v domain.FamilyRegistration) (int64, error) {
	return f(c, i, s, v)
}
func TestPrivateRegistrationBoundary(t *testing.T) {
	calls := 0
	secret := strings.Repeat("p", 40)
	handler, err := Handler(registrarFunc(func(_ context.Context, issuer, subject string, in domain.FamilyRegistration) (int64, error) {
		calls++
		if issuer != "https://id.example" || subject != "person" || in.Name != "Семья" {
			t.Error("incorrect identity/input")
		}
		return 19, nil
	}), "https://id.example", secret)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := NewClient(server.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := client.RegisterFamily(context.Background(), "https://id.example", "person", domain.FamilyRegistration{Name: " Семья ", ParentName: "Анна", PIN: "739281"}); err != nil || id != 19 {
		t.Fatal(id, err)
	}
	for _, test := range []struct {
		key, body string
		status    int
	}{
		{"", `{}`, 401}, {strings.Repeat("c", 40), `{}`, 401},
		{secret, `{"issuer":"https://other.example","subject":"person","family":{"name":"Семья","parentName":"Анна","pin":"739281"}}`, 400},
		{secret, `{"issuer":"https://id.example","subject":"person","family":{"name":"Семья","parentName":"Анна","pin":"739281","familyId":1}}`, 400},
		{secret, `{"issuer":"https://id.example","subject":"person","family":{"name":"Семья","parentName":"Анна","pin":"739281"}} {}`, 400},
	} {
		r := httptest.NewRequest("POST", Path, strings.NewReader(test.body))
		r.Header.Set("Authorization", "Bearer "+test.key)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatal(w.Code, test.status)
		}
	}
	if calls != 1 {
		t.Fatal("unauthorized provisioner call", calls)
	}
}

type pilotTestRegistrar struct {
	regularCalls int
	pilotUntil   *time.Time
}

func (r *pilotTestRegistrar) RegisterFamily(context.Context, string, string, domain.FamilyRegistration) (int64, error) {
	r.regularCalls++
	return 9, nil
}

func (r *pilotTestRegistrar) RegisterFamilyWithPilot(_ context.Context, _, _ string, _ domain.FamilyRegistration, until *time.Time) (int64, error) {
	r.pilotUntil = until
	return 10, nil
}

func TestPilotExpiryCrossesPrivateRegistrationBoundary(t *testing.T) {
	issuer := "https://issuer.example"
	key := strings.Repeat("k", 40)
	until := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	portal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/registration-pilot/check" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected portal request")
		}
		var input map[string]string
		if json.NewDecoder(r.Body).Decode(&input) != nil || input["issuer"] != issuer || input["subject"] != "pilot-user" {
			t.Error("unexpected pilot identity")
		}
		_ = json.NewEncoder(w).Encode(map[string]time.Time{"pilotUntil": until})
	}))
	defer portal.Close()
	reader, err := NewPilotReader(portal.URL, key)
	if err != nil {
		t.Fatal(err)
	}
	reader.client = portal.Client()
	registrar := &pilotTestRegistrar{}
	secret := strings.Repeat("p", 40)
	handler, err := Handler(registrar, issuer, secret)
	if err != nil {
		t.Fatal(err)
	}
	private := httptest.NewServer(handler)
	defer private.Close()
	client, err := NewClient(private.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	client.Pilot = reader
	familyID, err := client.RegisterFamily(context.Background(), issuer, "pilot-user", domain.FamilyRegistration{Name: "Пилот", ParentName: "Родитель", PIN: "739281"})
	if err != nil || familyID != 10 || registrar.regularCalls != 0 || registrar.pilotUntil == nil || !registrar.pilotUntil.Equal(until) {
		t.Fatal(familyID, registrar, err)
	}
}
