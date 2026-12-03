package authz

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	authv3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	typev3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
)

const (
	clientID    = "gateway"
	instHost    = "ide.example.org"
	idCookie    = "eduide-id"
	instanceA   = "aaaaaaaaaaaaaaaaaaaa"
	serviceHost = "ide-landing.example.org"
)

type issuer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	key  *rsa.PrivateKey
	hits atomic.Int32 // JWKS requests
}

func (i *issuer) signingKey() *rsa.PrivateKey {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.key
}

func (i *issuer) rotate(t testing.TB) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i.mu.Lock()
	i.key = key
	i.mu.Unlock()
}

func newIssuer(t testing.TB) *issuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i := &issuer{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": i.srv.URL, "jwks_uri": i.srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		i.hits.Add(1)
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &i.signingKey().PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	i.srv = httptest.NewServer(mux)
	t.Cleanup(i.srv.Close)
	return i
}

// token signs an ID token; zero values of the optional arguments mean "valid".
func (i *issuer) token(t testing.TB, key *rsa.PrivateKey, iss, aud, user string, exp time.Duration) string {
	t.Helper()
	if key == nil {
		key = i.signingKey()
	}
	if iss == "" {
		iss = i.srv.URL
	}
	if aud == "" {
		aud = clientID
	}
	if exp == 0 {
		exp = time.Hour
	}
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"preferred_username": user}
	s, err := jwt.Signed(sig).Claims(jwt.Claims{Issuer: iss, Audience: jwt.Audience{aud}, Subject: "sub",
		Expiry: jwt.NewNumericDate(time.Now().Add(exp)), IssuedAt: jwt.NewNumericDate(time.Now().Add(-2 * time.Hour))}).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type fakeSessions struct {
	by  map[string][]v1alpha1.IDESession
	err error
}

func (f fakeSessions) ByInstance(_ context.Context, i string) ([]v1alpha1.IDESession, error) {
	return f.by[i], f.err
}

func session(owner, instance string, phase v1alpha1.SessionPhase, deleting bool) v1alpha1.IDESession {
	s := v1alpha1.IDESession{
		Spec:   v1alpha1.IDESessionSpec{Owner: owner},
		Status: v1alpha1.IDESessionStatus{Instance: instance, Phase: phase},
	}
	if deleting {
		s.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	}
	return s
}

func newServer(t testing.TB, iss *issuer, sessions Sessions) *Server {
	t.Helper()
	p, err := oidc.NewProvider(context.Background(), iss.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Sessions: sessions, UserClaim: "preferred_username", IDTokenCookie: idCookie,
		InstanceHost: instHost, WebviewHost: "webview." + instHost, ServiceHost: serviceHost,
		IssuerURL: iss.srv.URL, Salt: []byte("salt")}
	v, err := Verifier(p, clientID, http.DefaultClient, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s.SetVerifier(v)
	return s
}

func req(path, cookie string) *authv3.CheckRequest {
	h := &authv3.AttributeContext_HttpRequest{Path: path, Host: instHost, Headers: map[string]string{}}
	if cookie != "" {
		h.Headers["cookie"] = cookie
	}
	return &authv3.CheckRequest{Attributes: &authv3.AttributeContext{Request: &authv3.AttributeContext_Request{Http: h}}}
}

func TestDecisionTable(t *testing.T) {
	iss := newIssuer(t)
	otherKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	sessions := fakeSessions{by: map[string][]v1alpha1.IDESession{
		instanceA:              {session("alice", instanceA, v1alpha1.SessionReady, false)},
		"bbbbbbbbbbbbbbbbbbbb": {session("alice", "bbbbbbbbbbbbbbbbbbbb", v1alpha1.SessionStarting, false)},
		"cccccccccccccccccccc": {session("alice", "cccccccccccccccccccc", v1alpha1.SessionReady, true)},
	}}
	s := newServer(t, iss, sessions)
	good := idCookie + "=" + iss.token(t, nil, "", "", "alice", 0)
	tests := []struct {
		name, path, cookie string
		result, reason     string
		http               typev3.StatusCode
		body               bool // the 403 explains itself
	}{
		{"oauth2 path without cookies", "/oauth2/callback?code=x", "", "allow", "oauth2", 0, false},
		{"oauth2 path with bad token", "/oauth2/callback", idCookie + "=junk", "allow", "oauth2", 0, false},
		{"oauth2 path traversal", "/oauth2/../" + instanceA + "/", good + "x", "deny", "bad-path", typev3.StatusCode_Forbidden, false},
		// With escapedSlashesAction KeepUnchanged Envoy routes these to the first literal segment.
		{"encoded traversal into oauth2", "/bbbbbbbbbbbbbbbbbbbb/..%2Foauth2/x", idCookie + "=" + iss.token(t, nil, "", "", "mallory", 0), "deny", "bad-path", typev3.StatusCode_Forbidden, false},
		{"encoded traversal into own instance", "/zzzzzzzzzzzzzzzzzzzz/..%2F" + instanceA + "/", good, "deny", "bad-path", typev3.StatusCode_Forbidden, false},
		{"AccessToken only, no id token", "/" + instanceA + "/", "AccessToken-abc=x", "login", "invalid-token", typev3.StatusCode_Found, false},
		{"no cookies", "/" + instanceA + "/", "", "allow", "no-cookie", 0, false},
		{"unrelated cookies", "/" + instanceA + "/", "a=b; theme=dark", "allow", "no-cookie", 0, false},
		{"BearerToken only, no id token", "/" + instanceA + "/", "BearerToken=x", "login", "invalid-token", typev3.StatusCode_Found, false},
		{"expired token", "/" + instanceA + "/", idCookie + "=" + iss.token(t, nil, "", "", "alice", -time.Minute), "login", "invalid-token", typev3.StatusCode_Found, false},
		{"wrong audience", "/" + instanceA + "/", idCookie + "=" + iss.token(t, nil, "", "other", "alice", 0), "login", "invalid-token", typev3.StatusCode_Found, false},
		{"wrong issuer", "/" + instanceA + "/", idCookie + "=" + iss.token(t, nil, "https://evil.example.org", "", "alice", 0), "login", "invalid-token", typev3.StatusCode_Found, false},
		{"bad signature", "/" + instanceA + "/", idCookie + "=" + iss.token(t, otherKey, "", "", "alice", 0), "login", "invalid-token", typev3.StatusCode_Found, false},
		{"garbage token", "/" + instanceA + "/", idCookie + "=a.b.c", "login", "invalid-token", typev3.StatusCode_Found, false},
		{"owner on ready session", "/" + instanceA + "/foo?x=1", good, "allow", "owner", 0, false},
		{"quoted cookie value", "/" + instanceA + "/", `x=1; ` + idCookie + `="` + strings.TrimPrefix(good, idCookie+"=") + `"`, "allow", "owner", 0, false},
		// A valid login of another account gets one forced re-login first (ADR 0005 amendment 2026-12-03): after an
		// account switch on the landing page Keycloak hands back the new account and the user lands in the session.
		{"foreign owner", "/" + instanceA + "/", idCookie + "=" + iss.token(t, nil, "", "", "mallory", 0), "login", "wrong-account", typev3.StatusCode_Found, false},
		// Second pass: Keycloak handed back the same account, so this is the end of it and not a redirect loop.
		{"foreign owner after the re-login", "/" + instanceA + "/", idCookie + "=" + iss.token(t, nil, "", "", "mallory", 0) + "; " + reloginCookie + "=1", "deny", "not-owner", typev3.StatusCode_Forbidden, true},
		{"session not ready", "/bbbbbbbbbbbbbbbbbbbb/", good, "deny", "not-ready", typev3.StatusCode_Forbidden, false},
		{"session deleting", "/cccccccccccccccccccc/", good, "deny", "deleting", typev3.StatusCode_Forbidden, false},
		{"unknown instance", "/zzzzzzzzzzzzzzzzzzzz/", good, "deny", "unknown-instance", typev3.StatusCode_Forbidden, false},
		{"empty path", "", good, "deny", "bad-path", typev3.StatusCode_Forbidden, false},
		{"root path", "/", good, "deny", "unknown-instance", typev3.StatusCode_Forbidden, false},
		{"relative path", "x", "", "deny", "bad-path", typev3.StatusCode_Forbidden, false},
		{"dot-dot into other instance", "/" + instanceA + "/../bbbbbbbbbbbbbbbbbbbb/", good, "deny", "bad-path", typev3.StatusCode_Forbidden, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := s.decide(context.Background(), req(tc.path, tc.cookie).GetAttributes().GetRequest().GetHttp())
			if d.result != tc.result || d.reason != tc.reason {
				t.Fatalf("got %s/%s, want %s/%s", d.result, d.reason, tc.result, tc.reason)
			}
			resp, err := s.Check(context.Background(), req(tc.path, tc.cookie))
			if err != nil {
				t.Fatal(err)
			}
			switch tc.result {
			case "allow":
				if resp.GetOkResponse() == nil {
					t.Fatal("want OkResponse")
				}
			case "deny":
				dr := resp.GetDeniedResponse()
				if dr == nil || dr.Status.Code != typev3.StatusCode_Forbidden {
					t.Fatalf("want 403, got %v", resp)
				}
				if !tc.body {
					if dr.Body != "" || len(dr.Headers) != 0 {
						t.Fatalf("want empty 403, got %v", resp)
					}
					break
				}
				// The terminal denial must name the cause and the way out; the afternoon this cost is in the PR.
				for _, want := range []string{"different account", instHost, "https://" + instHost + "/oauth2/logout"} {
					if !strings.Contains(dr.Body, want) {
						t.Errorf("403 body %q lacks %s", dr.Body, want)
					}
				}
				if len(dr.Headers) != 1 || dr.Headers[0].Header.Value != "text/html; charset=utf-8" {
					t.Errorf("403 headers %v", dr.Headers)
				}
			case "login":
				dr := resp.GetDeniedResponse()
				if dr == nil || dr.Status.Code != typev3.StatusCode_Found {
					t.Fatalf("want 302, got %v", resp)
				}
			}
		})
	}
}

// The forced re-login of a wrong account must not turn into a loop: it marks its one attempt with a cookie the
// browser carries through the round trip, and the second pass is the terminal 403.
func TestWrongAccountReloginIsBounded(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{by: map[string][]v1alpha1.IDESession{
		instanceA: {session("alice", instanceA, v1alpha1.SessionReady, false)},
	}})
	mallory := idCookie + "=" + iss.token(t, nil, "", "", "mallory", 0)
	dr := s.mustCheck(t, req("/"+instanceA+"/", mallory)).GetDeniedResponse()
	if dr.Status.Code != typev3.StatusCode_Found {
		t.Fatalf("first attempt: status %v, want the re-login redirect", dr.Status.Code)
	}
	var loc, marker string
	for _, h := range dr.Headers {
		if h.Header.Key == "Location" {
			loc = h.Header.Value
		}
		if h.Header.Key == "Set-Cookie" && strings.HasPrefix(h.Header.Value, reloginCookie+"=") {
			marker = h.Header.Value
		}
	}
	if loc != "https://"+instHost+"/"+instanceA+"/" {
		t.Fatalf("location %q", loc)
	}
	// Host-only, so the expired auth cookies of the same response (they carry Domain) do not take it with them.
	for _, want := range []string{"Path=/", "Secure", "HttpOnly", "SameSite=Lax", "Max-Age=60"} {
		if !strings.Contains(marker, want) {
			t.Errorf("marker %q lacks %s", marker, want)
		}
	}
	if strings.Contains(marker, "Domain=") {
		t.Errorf("marker %q is not host-only", marker)
	}
	// An XHR or WebSocket of a wrong account is denied straight away: it could not follow the redirect, and the
	// expired cookies would take the login of an IDE open in another tab with it.
	for _, mode := range []string{"cors", "no-cors", "same-origin", "websocket"} {
		r := req("/"+instanceA+"/", mallory)
		r.Attributes.Request.Http.Headers["sec-fetch-mode"] = mode
		d, _ := s.decide(context.Background(), r.GetAttributes().GetRequest().GetHttp())
		if d.result != "deny" || d.reason != "not-owner" || d.redirect != nil {
			t.Fatalf("Sec-Fetch-Mode %s: %s/%s", mode, d.result, d.reason)
		}
	}
	// A page navigation is restarted, with or without the header.
	r := req("/"+instanceA+"/", mallory)
	r.Attributes.Request.Http.Headers["sec-fetch-mode"] = "navigate"
	if d, _ := s.decide(context.Background(), r.GetAttributes().GetRequest().GetHttp()); d.reason != "wrong-account" {
		t.Fatalf("navigate: %s/%s", d.result, d.reason)
	}
	// The browser comes back with the marker and the same account: 403, no second redirect.
	dr = s.mustCheck(t, req("/"+instanceA+"/", mallory+"; "+marker[:strings.Index(marker, ";")])).GetDeniedResponse()
	if dr.Status.Code != typev3.StatusCode_Forbidden || !strings.Contains(dr.Body, "different account") {
		t.Fatalf("second attempt: %v", dr)
	}
	// The owner is unaffected, marker or not.
	for _, c := range []string{"", "; " + reloginCookie + "=1"} {
		d, _ := s.decide(context.Background(), req("/"+instanceA+"/", idCookie+"="+iss.token(t, nil, "", "", "alice", 0)+c).GetAttributes().GetRequest().GetHttp())
		if d.result != "allow" || d.reason != "owner" {
			t.Fatalf("owner with cookies %q: %s/%s", c, d.result, d.reason)
		}
	}
}

// The logout path clears this host's login and sends the browser on, so one click on the landing page ends both.
func TestLogout(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{})
	kcLogout := iss.srv.URL + "/protocol/openid-connect/logout?post_logout_redirect_uri=https%3A%2F%2F" + serviceHost + "%2F"
	home := "https://" + serviceHost + "/"
	t.Run("expires the cookies and takes the return", func(t *testing.T) {
		r := req(logoutPath+"?return="+url.QueryEscape(kcLogout), idCookie+"=x; RefreshToken-abc=r; OauthHMAC=h; keep=1")
		dr := s.mustCheck(t, r).GetDeniedResponse()
		if dr.Status.Code != typev3.StatusCode_Found {
			t.Fatalf("status %v", dr.Status.Code)
		}
		var loc string
		var expired int
		for _, h := range dr.Headers {
			switch h.Header.Key {
			case "Location":
				loc = h.Header.Value
			case "Set-Cookie":
				expired++
				if !strings.Contains(h.Header.Value, "Max-Age=0") || strings.Contains(h.Header.Value, "keep=") {
					t.Errorf("cookie %q", h.Header.Value)
				}
			}
		}
		if loc != kcLogout {
			t.Fatalf("location %q, want the Keycloak logout", loc)
		}
		if expired != 3 {
			t.Fatalf("expired %d cookies, want 3", expired)
		}
	})
	t.Run("returns home", func(t *testing.T) {
		for _, ret := range []string{
			"",                          // no return at all
			"https://evil.example.org/", // another host
			"https://" + strings.TrimPrefix(iss.srv.URL, "http://"), // the issuer host under another scheme
			"/relative",
			"https://" + serviceHost + "/",     // only the issuer is accepted
			iss.srv.URL + "/\r\nX-Injected:+1", // header injection
		} {
			r := req(logoutPath+"?return="+url.QueryEscape(ret), idCookie+"=x")
			dr := s.mustCheck(t, r).GetDeniedResponse()
			if dr.Status.Code != typev3.StatusCode_Found || dr.Headers[0].Header.Value != home {
				t.Fatalf("return %q: status %v location %q, want %s", ret, dr.Status.Code, dr.Headers[0].Header.Value, home)
			}
		}
	})
	t.Run("without cookies", func(t *testing.T) {
		d, _ := s.decide(context.Background(), req(logoutPath, "").GetAttributes().GetRequest().GetHttp())
		if d.result != "login" || d.reason != "logout" || d.redirect.location != home {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("the callback still belongs to the oauth2 filter", func(t *testing.T) {
		d, _ := s.decide(context.Background(), req("/oauth2/callback?code=x", idCookie+"=x").GetAttributes().GetRequest().GetHttp())
		if d.result != "allow" || d.reason != "oauth2" {
			t.Fatalf("%+v", d)
		}
	})
}

func TestLoginRedirect(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{})
	r := req("/"+instanceA+"/a/b?x=1&y=2", "BearerToken=t; OauthHMAC=h; "+idCookie+"=junk; keep=1")
	dr := s.mustCheck(t, r).GetDeniedResponse()
	if dr.Status.Code != typev3.StatusCode_Found {
		t.Fatalf("status %v", dr.Status.Code)
	}
	var loc string
	var cookies []string
	for _, h := range dr.Headers {
		switch h.Header.Key {
		case "Location":
			loc = h.Header.Value
		case "Set-Cookie":
			cookies = append(cookies, h.Header.Value)
		}
	}
	if loc != "https://"+instHost+"/"+instanceA+"/a/b?x=1&y=2" {
		t.Fatalf("location %q", loc)
	}
	if len(cookies) != 3 {
		t.Fatalf("cookies %v", cookies)
	}
	for _, c := range cookies {
		for _, want := range []string{"Domain=" + instHost, "Path=/", "Secure", "HttpOnly", "Max-Age=0"} {
			if !strings.Contains(c, want) {
				t.Errorf("cookie %q lacks %s", c, want)
			}
		}
		if strings.Contains(c, "keep=") {
			t.Errorf("unrelated cookie expired: %q", c)
		}
	}
	// A foreign host is replaced by the instance host.
	r.Attributes.Request.Http.Host = "evil.example.net"
	dr = s.mustCheck(t, r).GetDeniedResponse()
	if got := dr.Headers[0].Header.Value; !strings.HasPrefix(got, "https://"+instHost+"/") {
		t.Fatalf("location %q", got)
	}
}

func (s *Server) mustCheck(t *testing.T, r *authv3.CheckRequest) *authv3.CheckResponse {
	t.Helper()
	resp, err := s.Check(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestFailClosed(t *testing.T) {
	iss := newIssuer(t)
	good := idCookie + "=" + iss.token(t, nil, "", "", "alice", 0)
	t.Run("lookup error", func(t *testing.T) {
		s := newServer(t, iss, fakeSessions{err: context.DeadlineExceeded})
		if d, _ := s.decide(context.Background(), req("/"+instanceA+"/", good).Attributes.Request.Http); d.result != "deny" || d.reason != "internal" {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("no verifier yet", func(t *testing.T) {
		s := &Server{Sessions: fakeSessions{}, IDTokenCookie: idCookie}
		if d, _ := s.decide(context.Background(), req("/"+instanceA+"/", good).Attributes.Request.Http); d.result != "deny" {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("nil request", func(t *testing.T) {
		s := newServer(t, iss, fakeSessions{})
		if _, ok := s.mustCheck(t, &authv3.CheckRequest{}).HttpResponse.(*authv3.CheckResponse_DeniedResponse); !ok {
			t.Fatal("want denied")
		}
	})
	t.Run("panicking lookup", func(t *testing.T) {
		s := newServer(t, iss, panicSessions{})
		if _, ok := s.mustCheck(t, req("/"+instanceA+"/", good)).HttpResponse.(*authv3.CheckResponse_DeniedResponse); !ok {
			t.Fatal("want denied")
		}
	})
}

type panicSessions struct{}

func (panicSessions) ByInstance(context.Context, string) ([]v1alpha1.IDESession, error) {
	panic("boom")
}

func TestSplitPath(t *testing.T) {
	tests := []struct {
		in, clean, first string
		ok               bool
	}{
		{"/abc/def?x=1", "/abc/def", "abc", true},
		{"/abc", "/abc", "abc", true},
		{"/abc#frag", "/abc", "abc", true},
		{"/abc//d/", "/abc/d", "abc", true},
		{"/abc/%2E%2E/abc/x", "/abc/x", "abc", true},
		{"//abc//d/", "", "", false},
		{"/%61bc/", "", "", false},
		{"/a/../b/", "", "", false},
		{"/a/..%2Fb/", "", "", false},
		{"/a%2F..%2Fb/", "", "", false},
		{"/./b/", "", "", false},
		{"/", "/", "", true},
		{"", "", "", false},
		{"abc", "", "", false},
		{"/a%zz", "", "", false},
		{"/a%0d%0ab", "", "", false},
		{"/a\\b", "", "", false},
	}
	for _, tc := range tests {
		c, f, ok := splitPath(tc.in)
		if c != tc.clean || f != tc.first || ok != tc.ok {
			t.Errorf("splitPath(%q) = %q %q %v", tc.in, c, f, ok)
		}
	}
}

func TestParseCookies(t *testing.T) {
	got := parseCookies([]string{`a=1; b="two"`, `c=3, d=4`, ` e = 5 ;;novalue; =x`, ""})
	want := []cookie{{"a", "1"}, {"b", "two"}, {"c", "3"}, {"d", "4"}, {"e", "5"}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v want %v", got[i], want[i])
		}
	}
}

func TestMultipleCookieHeadersViaHeaderMap(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{by: map[string][]v1alpha1.IDESession{instanceA: {session("alice", instanceA, v1alpha1.SessionReady, false)}}})
	r := req("/"+instanceA+"/", "")
	r.Attributes.Request.Http.HeaderMap = headerMap("Cookie", "a=b", "cookie", idCookie+"="+iss.token(t, nil, "", "", "alice", 0))
	if s.mustCheck(t, r).GetOkResponse() == nil {
		t.Fatal("want allow")
	}
}

func TestGRPCRoundTrip(t *testing.T) {
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{by: map[string][]v1alpha1.IDESession{instanceA: {session("alice", instanceA, v1alpha1.SessionReady, false)}}})
	lis := bufconn.Listen(1 << 20)
	g := grpc.NewServer()
	authv3.RegisterAuthorizationServer(g, s)
	go func() { _ = g.Serve(lis) }()
	t.Cleanup(g.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := authv3.NewAuthorizationClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := c.Check(ctx, req("/"+instanceA+"/", idCookie+"="+iss.token(t, nil, "", "", "alice", 0)))
	if err != nil || resp.GetOkResponse() == nil || resp.Status.Code != 0 {
		t.Fatalf("allow: %v %v", resp, err)
	}
	// bob already had his one re-login attempt, so this is the terminal 403.
	resp, err = c.Check(ctx, req("/"+instanceA+"/", idCookie+"="+iss.token(t, nil, "", "", "bob", 0)+"; "+reloginCookie+"=1"))
	if err != nil || resp.GetDeniedResponse().GetStatus().GetCode() != typev3.StatusCode_Forbidden {
		t.Fatalf("deny: %v %v", resp, err)
	}
	resp, err = c.Check(ctx, req("/"+instanceA+"/", idCookie+"=junk"))
	if err != nil || resp.GetDeniedResponse().GetStatus().GetCode() != typev3.StatusCode_Found {
		t.Fatalf("login: %v %v", resp, err)
	}
}

func TestCheckSpanOnlyForSampledParent(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	otel.SetTracerProvider(tp)
	defer otel.SetTracerProvider(noop.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	iss := newIssuer(t)
	s := newServer(t, iss, fakeSessions{})

	for name, tc := range map[string]struct {
		traceparent string
		want        int
	}{
		"none":      {"", 0},
		"unsampled": {"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-00", 0},
		"sampled":   {"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", 1},
	} {
		before := len(rec.Ended())
		r := req("/abcdefghij0123456789/", "")
		if tc.traceparent != "" {
			r.Attributes.Request.Http.Headers["traceparent"] = tc.traceparent
		}
		s.mustCheck(t, r)
		ended := rec.Ended()[before:]
		if len(ended) != tc.want {
			t.Fatalf("%s: %d spans, want %d", name, len(ended), tc.want)
		}
		if tc.want == 1 && ended[0].Name() != "authz.check" {
			t.Errorf("span name %q", ended[0].Name())
		}
	}
}
