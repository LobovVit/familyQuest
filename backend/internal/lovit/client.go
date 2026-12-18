// Package lovit reads product-scoped rights; it never confirms or copies payments.
package lovit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LobovVit/lovitPortal/sdk"
	"github.com/lobov/familyquest/backend/internal/domain"
)

var ErrUnavailable = errors.New("LOVIT entitlement unavailable")

type Entitlement = domain.LOVITEntitlement

type Client struct {
	endpoint, token string
	http            *http.Client
}

func New(origin, token string) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) || len(token) < 32 || len(token) > 512 || strings.ContainsAny(token, "\r\n") {
		return nil, ErrUnavailable
	}
	u.Path = "/v1/entitlements/check"
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{u.String(), token, &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Check(ctx context.Context, subject, subscription string) (Entitlement, error) {
	var e Entitlement
	b, _ := json.Marshal(map[string]string{"subjectRef": subject})
	r, err := http.NewRequestWithContext(ctx, "POST", c.endpoint, bytes.NewReader(b))
	if err != nil {
		return e, ErrUnavailable
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(r)
	if err != nil {
		return e, ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return e, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil || len(data) > 16384 {
		return Entitlement{}, ErrUnavailable
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF {
		return Entitlement{}, ErrUnavailable
	}
	// Check the wire data before the projection can collapse absent booleans
	// into false or confuse a missing deadline with explicit lifetime access.
	now := time.Now()
	grant, err := sdk.ParseGrant(data, "familyquest", subject, subscription, now)
	if err != nil || subscription == "" || grant.State != e.Access {
		return Entitlement{}, domain.ErrInvalidInput
	}
	if err = e.Validate(subject, subscription, now); err != nil {
		return Entitlement{}, err
	}
	return e, nil
}

func (c *Client) Events(ctx context.Context, after int64) ([]domain.LOVITEvent, error) {
	u, err := url.Parse(c.endpoint)
	if err != nil || after < 0 {
		return nil, ErrUnavailable
	}
	u.Path = "/v1/events"
	u.RawQuery = url.Values{"after": {strconv.FormatInt(after, 10)}}.Encode()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(r)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil || len(data) > 65536 {
		return nil, ErrUnavailable
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var events []domain.LOVITEvent
	if d.Decode(&events) != nil || events == nil || d.Decode(new(any)) != io.EOF || len(events) > 100 {
		return nil, ErrUnavailable
	}
	return events, nil
}
