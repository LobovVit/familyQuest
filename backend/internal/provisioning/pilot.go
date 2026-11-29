package provisioning

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PilotReader reads the portal's decision for an OIDC identity already
// verified by the registration gateway. Expiry is never supplied by a browser.
type PilotReader struct {
	endpoint, key string
	client        *http.Client
}

func NewPilotReader(origin, key string) (*PilotReader, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || len(strings.TrimSpace(key)) < 32 {
		return nil, errors.New("valid LOVIT_PILOT_ORIGIN and LOVIT_PILOT_SERVICE_KEY required")
	}
	return &PilotReader{
		endpoint: origin + "/v1/registration-pilot/check", key: key,
		client: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (p *PilotReader) Until(ctx context.Context, issuer, subject string) (*time.Time, error) {
	body, err := json.Marshal(map[string]string{"issuer": issuer, "subject": subject})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.key)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("pilot lookup unavailable")
	}
	var result struct {
		PilotUntil *time.Time `json:"pilotUntil"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil {
		return nil, err
	}
	if result.PilotUntil != nil && result.PilotUntil.After(time.Now().Add(336*time.Hour+time.Minute)) {
		return nil, errors.New("invalid pilot expiry")
	}
	return result.PilotUntil, nil
}
