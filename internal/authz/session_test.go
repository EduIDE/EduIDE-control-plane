package authz

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
)

// sessionValue builds a session cookie value the way renewSession does, with a chosen expiry. A non-empty bind
// makes it the format up to 3.2.0, which carried a refresh token hash.
func sessionValue(s *Server, owner string, exp time.Time, bind string) string {
	payload := b64.EncodeToString([]byte(owner)) + "." + strconv.FormatInt(exp.Unix(), 10)
	if bind != "" {
		payload += "." + bind
	}
	return payload + "." + s.sign(payload)
}

func TestSessionCookie(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{by: map[string][]v1alpha1.IDESession{
		instanceA: {session("alice", instanceA, v1alpha1.SessionReady, false)},
	}})
	s.SessionKey = SessionKey(s.Salt)
	good := idCookie + "=" + iss.token(t, nil, "", "", "alice", 0)
	refresh := "RefreshToken-abc=r1"
	in := time.Now().Add(sessionLifetime)
	sess := func(owner string, exp time.Time) string {
		return sessionCookie + "=" + sessionValue(s, owner, exp, "")
	}
	tampered := sessionValue(s, "mallory", in, "")
	tampered = b64.EncodeToString([]byte("alice")) + tampered[strings.Index(tampered, "."):]
	bob := idCookie + "=" + iss.token(t, nil, "", "", "bob", 0)
	s.Sessions = fakeSessions{by: map[string][]v1alpha1.IDESession{
		instanceA:              {session("alice", instanceA, v1alpha1.SessionReady, false)},
		"bbbbbbbbbbbbbbbbbbbb": {session("bob", "bbbbbbbbbbbbbbbbbbbb", v1alpha1.SessionReady, false)},
	}}
	tests := []struct {
		name, cookie   string
		result, reason string
		setsCookie     bool
		path           string // default: instance A
		expires        bool   // the denial expires the session cookie
	}{
		{"valid id token issues the cookie", good + "; " + refresh, "allow", "owner", true, "", false},
		{"valid id token without refresh token issues it too", good, "allow", "owner", true, "", false},
		{"fresh cookie is not renewed", good + "; " + refresh + "; " + sess("alice", in), "allow", "owner", false, "", false},
		{"cookie close to expiry is renewed", good + "; " + refresh + "; " + sess("alice", time.Now().Add(time.Hour)), "allow", "owner", true, "", false},
		{"no id token, valid cookie", refresh + "; " + sess("alice", in), "allow", "owner", false, "", false},
		// The oauth2 filter sets a new refresh token cookie with every refresh. An IDE that sends no request
		// while the new ID token lives comes back with that cookie and the session cookie from before.
		{"no id token, refresh token cookie changed since the cookie was issued", "RefreshToken-abc=r2; " + sess("alice", in), "allow", "owner", false, "", false},
		{"no id token, cookie in the format up to 3.2.0", "RefreshToken-abc=r2; " + sessionCookie + "=" + sessionValue(s, "alice", in, "oldhash"), "allow", "owner", false, "", false},
		{"no id token, old format with a changed hash", refresh + "; " + sessionCookie + "=" + strings.Replace(sessionValue(s, "alice", in, "oldhash"), "oldhash", "newhash", 1), "login", "invalid-token", false, "", false},
		{"expired id token cookie, valid session", idCookie + "=" + iss.token(t, nil, "", "", "alice", -time.Minute) + "; " + refresh + "; " + sess("alice", in), "allow", "owner", false, "", false},
		// Without a refresh token the oauth2 filter after authz restarts the login; authz need not.
		{"no id token, cookie without refresh token", sess("alice", in), "allow", "owner", false, "", false},
		{"no id token, expired cookie", refresh + "; " + sess("alice", time.Now().Add(-time.Second)), "login", "invalid-token", false, "", false},
		{"no id token, tampered owner", refresh + "; " + sessionCookie + "=" + tampered, "login", "invalid-token", false, "", false},
		{"no id token, garbage cookie", refresh + "; " + sessionCookie + "=a.b.c.d", "login", "invalid-token", false, "", false},
		// A session cookie of another account is a login of that account on this host, so it gets the same one
		// forced re-login as a valid ID token of another account (ADR 0024).
		{"no id token, foreign owner", refresh + "; " + sess("mallory", in), "login", "wrong-account", false, "", false},
		{"no id token, foreign owner after the re-login", refresh + "; " + sess("mallory", in) + "; " + reloginCookie + "=1", "deny", "not-owner", false, "", false},
		{"no id token, tossed garbage cookie after the real one", refresh + "; " + sess("alice", in) + "; " + sessionCookie + "=x.y.z.w", "allow", "owner", false, "", false},
		{"no id token, tossed garbage cookie before the real one", refresh + "; " + sessionCookie + "=x.y.z.w; " + sess("alice", in), "allow", "owner", false, "", false},
		{"valid id token of bob beats alice's cookie and reissues it", bob + "; " + refresh + "; " + sess("alice", in), "allow", "owner", true, "/bbbbbbbbbbbbbbbbbbbb/", false},
		{"valid id token of bob on alice's instance: re-login without a cookie", bob + "; " + refresh, "login", "wrong-account", false, "", false},
		{"valid id token of bob on alice's instance: deny after the re-login", bob + "; " + refresh + "; " + reloginCookie + "=1", "deny", "not-owner", false, "", false},
		// Bob logged in on this host while alice's cookie was still there. No allow overwrites it here, so the
		// denial must drop it: otherwise it would name alice again once bob's ID token is gone.
		{"valid id token of bob, alice's cookie, denied: cookie expires", bob + "; " + refresh + "; " + sess("alice", in) + "; " + reloginCookie + "=1", "deny", "not-owner", false, "", true},
		{"valid id token of bob, alice's cookie, unknown instance: cookie expires", bob + "; " + refresh + "; " + sess("alice", in), "deny", "unknown-instance", false, "/cccccccccccccccccccc/", true},
		{"valid id token of bob, own cookie and a tossed garbage cookie, unknown instance: cookie stays", bob + "; " + refresh + "; " + sess("bob", in) + "; " + sessionCookie + "=x.y.z.w", "deny", "unknown-instance", false, "/cccccccccccccccccccc/", false},
		{"valid id token of bob, own cookie, unknown instance: cookie stays", bob + "; " + refresh + "; " + sess("bob", in), "deny", "unknown-instance", false, "/cccccccccccccccccccc/", false},
		{"id token copies of two owners fall back to the session cookie", good + "; " + bob + "; " + refresh + "; " + sess("alice", in), "allow", "owner", false, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if path == "" {
				path = "/" + instanceA + "/"
			}
			d, _ := s.decide(context.Background(), req(path, tc.cookie).GetAttributes().GetRequest().GetHttp())
			if d.result != tc.result || d.reason != tc.reason {
				t.Fatalf("got %s/%s, want %s/%s", d.result, d.reason, tc.result, tc.reason)
			}
			if (d.setCookie != "") != tc.setsCookie {
				t.Fatalf("setCookie %q, want set=%v", d.setCookie, tc.setsCookie)
			}
			expired := false
			if resp, err := s.Check(context.Background(), req(path, tc.cookie)); err == nil {
				for _, h := range resp.GetDeniedResponse().GetHeaders() {
					expired = expired || strings.HasPrefix(h.GetHeader().GetValue(), sessionCookie+"=; ")
				}
			}
			if expired != tc.expires && d.redirect == nil {
				t.Fatalf("session cookie expired with the denial: %v, want %v", expired, tc.expires)
			}
			if d.setCookie == "" {
				return
			}
			for _, attr := range []string{sessionCookie + "=", "Domain=" + instHost, "HttpOnly", "Secure", "SameSite=Lax", "Max-Age=43200"} {
				if !strings.Contains(d.setCookie, attr) {
					t.Errorf("cookie %q lacks %s", d.setCookie, attr)
				}
			}
			resp, err := s.Check(context.Background(), req(path, tc.cookie))
			if err != nil {
				t.Fatal(err)
			}
			hs := resp.GetOkResponse().GetResponseHeadersToAdd()
			if len(hs) != 1 || hs[0].GetHeader().GetKey() != "Set-Cookie" {
				t.Fatalf("OkResponse headers %v", hs)
			}
			// The issued cookie works on its own.
			v := strings.TrimPrefix(strings.SplitN(d.setCookie, ";", 2)[0], sessionCookie+"=")
			if o, ok := s.sessionOwner([]string{v}); !ok || o == "" {
				t.Fatalf("issued cookie does not verify: %q %v", o, ok)
			}
		})
	}
}

func TestSessionCookieOffWithoutKey(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{by: map[string][]v1alpha1.IDESession{
		instanceA: {session("alice", instanceA, v1alpha1.SessionReady, false)},
	}})
	if SessionKey(nil) != nil {
		t.Fatal("key without salt")
	}
	s.SessionKey = SessionKey([]byte("salt"))
	forged := sessionValue(s, "alice", time.Now().Add(time.Hour), "")
	s.SessionKey = nil
	d, _ := s.decide(context.Background(), req("/"+instanceA+"/", idCookie+"="+iss.token(t, nil, "", "", "alice", 0)+"; RefreshToken-abc=r1").GetAttributes().GetRequest().GetHttp())
	if d.result != "allow" || d.setCookie != "" {
		t.Fatalf("got %s with cookie %q", d.result, d.setCookie)
	}
	d, _ = s.decide(context.Background(), req("/"+instanceA+"/", "RefreshToken-abc=r1; "+sessionCookie+"="+forged).GetAttributes().GetRequest().GetHttp())
	if string(SessionKey([]byte("salt"))) == string(SessionKey([]byte("other"))) {
		t.Fatal("key does not depend on the salt")
	}
	if d.result != "login" {
		t.Fatalf("got %s, want login", d.result)
	}
}

// A login on the host ends at the callback. Its answer expires the session cookie, so the cookie of an account
// that used this browser before cannot outlive the new login.
func TestCallbackExpiresSessionCookie(t *testing.T) {
	s := newServer(t, newIssuer(t), fakeSessions{})
	resp := s.mustCheck(t, req(callbackPath+"?code=x&state=y", ""))
	hs := resp.GetOkResponse().GetResponseHeadersToAdd()
	if len(hs) != 1 || !strings.HasPrefix(hs[0].GetHeader().GetValue(), sessionCookie+"=; ") || !strings.Contains(hs[0].GetHeader().GetValue(), "Max-Age=0") {
		t.Fatalf("callback answer headers %v, want the session cookie expired", hs)
	}
	if hs := s.mustCheck(t, req("/oauth2/login", "")).GetOkResponse().GetResponseHeadersToAdd(); len(hs) != 0 {
		t.Fatalf("other oauth2 paths set %v", hs)
	}
}
