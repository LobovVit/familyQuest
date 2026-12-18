package identity

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/coreos/go-oidc/v3/oidc"
)

// LogoutURL uses only discovery metadata and the configured application origin.
// LogoutURL использует только discovery и настроенный адрес приложения.
func (l *Login) LogoutURL() (string, error) {
	if l.endSession == "" {
		return "", errors.New("provider logout unavailable")
	}
	u, err := url.Parse(l.endSession)
	if err != nil {
		return "", err
	}
	app, _ := url.Parse(l.config.RedirectURL)
	q := u.Query()
	q.Set("client_id", l.config.ClientID)
	q.Set("post_logout_redirect_uri", app.Scheme+"://"+app.Host+"/")
	u.RawQuery = q.Encode()
	return u.String(), nil
}
func (l *Login) VerifyLogout(r *http.Request) (Subject, error) {
	fail := errors.New("invalid logout token")
	if r.Method != "POST" {
		return Subject{}, fail
	}
	r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	if r.ParseForm() != nil || len(r.PostForm["logout_token"]) != 1 {
		return Subject{}, fail
	}
	id, err := l.verifier.Backchannel(oidc.ClientContext(r.Context(), l.client), r.PostForm.Get("logout_token"), l.now())
	if err != nil {
		return Subject{}, fail
	}
	return Subject{Issuer: id.Issuer, ID: id.Subject, SessionID: id.SessionID, LogoutID: id.TokenID, IssuedAt: id.IssuedAt}, nil
}
