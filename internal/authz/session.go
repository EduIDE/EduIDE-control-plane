package authz

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The authz session cookie closes a gap of ADR 0005: Envoy sets the Max-Age of the ID token cookie to the token
// lifetime (Keycloak default 5 minutes), so the browser drops it, and because ext_authz runs before the oauth2
// filter, the refresh with the refresh token never got a chance. While the ID token is valid, authz sets this
// cookie with the owner, signed with SessionKey. Without an ID token, authz takes the owner from it; the oauth2
// filter that follows then refreshes the tokens or, when Keycloak refuses, restarts the login. So the cookie
// never extends a Keycloak session, and it is useless without a login the oauth2 filter accepts.
//
// The cookie is not bound to the refresh token cookie: every refresh sets a new one, and authz sees it only on a
// later request, so an IDE that sent no request while the new ID token lived lost its login (ADR 0025). What
// the binding guarded is done directly instead: a new login on the host expires the cookie (callbackPath in
// authz.go), and a valid ID token of another account replaces it on an allow and expires it on a denial
// (renewSession, staleSession).
const (
	sessionCookie   = "eduide-authz"
	sessionLifetime = 12 * time.Hour
	// sessionRenew renews a cookie that would expire within this time.
	sessionRenew = 6 * time.Hour
)

var b64 = base64.RawURLEncoding

// SessionKey derives the cookie key from the user salt, so all authz replicas share it without a new Secret.
// It is a plain hash with a label, not HMAC(salt, x) like telemetry.UserID, so no user claim can produce it.
// No salt, no key: the cookie stays off. Rotating the salt signs everybody out of open IDEs once.
func SessionKey(salt []byte) []byte {
	if len(salt) == 0 {
		return nil
	}
	h := sha256.Sum256(append([]byte("eduide authz session cookie v1\x00"), salt...))
	return h[:]
}

func (s *Server) sign(payload string) string {
	m := hmac.New(sha256.New, s.SessionKey)
	m.Write([]byte(payload))
	return b64.EncodeToString(m.Sum(nil))
}

// sessionOwner returns the owner of the first valid session cookie. Every value is tried, so a cookie tossed in
// from a sibling host cannot hide the real one.
func (s *Server) sessionOwner(values []string) (string, bool) {
	for _, v := range values {
		if owner, exp, ok := s.parseSession(v); ok && time.Now().Before(exp) {
			return owner, true
		}
	}
	return "", false
}

// parseSession reads "owner.expiry.signature". Cookies issued up to 3.2.0 carry a refresh token hash before the
// signature; it is covered by the signature and otherwise ignored, so an upgrade signs nobody out.
func (s *Server) parseSession(value string) (owner string, exp time.Time, ok bool) {
	parts := strings.Split(value, ".")
	if len(s.SessionKey) == 0 || len(parts) < 3 || len(parts) > 4 {
		return "", time.Time{}, false
	}
	sig := parts[len(parts)-1]
	if !hmac.Equal([]byte(s.sign(strings.TrimSuffix(value, "."+sig))), []byte(sig)) {
		return "", time.Time{}, false
	}
	o, err := b64.DecodeString(parts[0])
	sec, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || err2 != nil || len(o) == 0 {
		return "", time.Time{}, false
	}
	return string(o), time.Unix(sec, 0), true
}

// renewSession returns a Set-Cookie value when the request's session cookie is missing, belongs to another owner
// or expires soon; otherwise "".
func (s *Server) renewSession(values []string, owner string) string {
	if len(s.SessionKey) == 0 {
		return ""
	}
	for _, v := range values {
		if o, exp, ok := s.parseSession(v); ok && o == owner && time.Until(exp) > sessionRenew {
			return ""
		}
	}
	payload := b64.EncodeToString([]byte(owner)) + "." + strconv.FormatInt(time.Now().Add(sessionLifetime).Unix(), 10)
	c := &http.Cookie{Name: sessionCookie, Value: payload + "." + s.sign(payload), Path: "/", Domain: s.InstanceHost,
		MaxAge: int(sessionLifetime.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	return c.String()
}

// staleSession reports whether a session cookie of the request names another owner. A valid ID token of
// another account means a new login on this host, so that cookie must go. A value that does not verify names
// nobody and is left alone: expiring for it would take the owner's own cookie along.
func (s *Server) staleSession(values []string, owner string) bool {
	for _, v := range values {
		if o, _, ok := s.parseSession(v); ok && o != owner {
			return true
		}
	}
	return false
}
