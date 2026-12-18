// Package authz is the Envoy ext_authz server of ADR 0005, refined by ADR 0024. It verifies the ID
// token cookie itself and lets a request pass to a session only for its owner.
package authz

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	corev3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	authv3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	typev3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
	"github.com/EduIDE/EduIDE-control-plane/internal/logx"
	"github.com/EduIDE/EduIDE-control-plane/internal/telemetry"
)

const (
	// logoutPath is the logoutPath of the SecurityPolicy. authz answers it itself; see Server.logout.
	logoutPath = "/oauth2/logout"
	// callbackPath is the path of the SecurityPolicy's redirectURL: a login on this host ends there.
	callbackPath = "/oauth2/callback"
	// reloginCookie marks that a wrong account already got its one forced re-login; see Server.wrongAccount.
	reloginCookie = "eduide-authz-relogin"
	// reloginLifetime only has to cover the redirect round trip. A loop takes under a second, a user who logs in
	// by hand may take longer and then simply gets a second attempt.
	reloginLifetime = time.Minute
)

// Server implements authv3.AuthorizationServer.
type Server struct {
	authv3.UnimplementedAuthorizationServer
	Sessions Sessions
	// UserClaim names the token claim that holds the owner.
	UserClaim string
	// IDTokenCookie is the cookie that carries the ID token.
	IDTokenCookie string
	// InstanceHost is the host sessions share; it is the cookie domain and the redirect fallback.
	InstanceHost string
	// WebviewHost is the second host that serves sessions.
	WebviewHost string
	// ServiceHost is the landing page host; the logout path sends the browser there.
	ServiceHost string
	// IssuerURL is the OIDC issuer. Only its host may be the return target of the logout path.
	IssuerURL string
	// Salt feeds the pseudonymous user id in logs.
	Salt []byte
	// LogPerMinute caps the deny and login lines per reason and minute. Default 20.
	LogPerMinute int
	// SessionKey signs the authz session cookie (session.go). Empty turns the cookie off.
	SessionKey []byte

	verifier atomic.Pointer[oidc.IDTokenVerifier]
	logOnce  sync.Once
	logLimit *logx.Limiter
}

// SetVerifier is called once OIDC discovery succeeded. Until then every check is denied.
func (s *Server) SetVerifier(v *oidc.IDTokenVerifier) { s.verifier.Store(v) }

// Ready reports whether OIDC discovery is done.
func (s *Server) Ready() bool { return s.verifier.Load() != nil }

type decision struct {
	result, reason string
	redirect       *redirect
	setCookie      string
	// expireSession expires the session cookie with a denial.
	expireSession bool
	// body is the HTML page of a terminal denial; empty keeps the bare status code.
	body string
}

type redirect struct {
	location string
	expire   []string
	// set is one extra Set-Cookie line sent with the redirect.
	set string
}

func allow(reason string) decision { return decision{result: "allow", reason: reason} }
func deny(reason string) decision  { return decision{result: "deny", reason: reason} }

func (s *Server) Check(ctx context.Context, req *authv3.CheckRequest) (resp *authv3.CheckResponse, err error) {
	start := time.Now()
	d := deny("internal")
	user := ""
	// A span only when the caller's trace is sampled, so unsampled checks cost nothing.
	var span trace.Span
	h := req.GetAttributes().GetRequest().GetHttp()
	ctx, span = checkSpan(ctx, h)
	defer func() {
		if r := recover(); r != nil {
			d, user = deny("internal"), ""
			resp = s.response(d)
			slog.ErrorContext(ctx, "authz check panicked", "panic", fmt.Sprint(r))
		}
		telemetry.AuthzDecisions.WithLabelValues(d.result, d.reason).Inc()
		telemetry.AuthzDuration.Observe(time.Since(start).Seconds())
		span.SetAttributes(attribute.String("eduide.authz_result", d.result), attribute.String("eduide.authz_reason", d.reason))
		span.End()
		s.logDecision(ctx, h, d, user, time.Since(start))
	}()
	d, user = s.decide(ctx, req.GetAttributes().GetRequest().GetHttp())
	return s.response(d), nil
}

// logDecision logs deny and login at info, at most LogPerMinute per reason and minute with a count of the
// dropped lines; allow is debug only. It logs the host, never the path (the path names the instance) or cookies.
func (s *Server) logDecision(ctx context.Context, h *authv3.AttributeContext_HttpRequest, d decision, user string, took time.Duration) {
	level := slog.LevelInfo
	if d.result == "allow" {
		level = slog.LevelDebug
	}
	if !slog.Default().Enabled(ctx, level) {
		return
	}
	attrs := []any{"result", d.result, "reason", d.reason, "host", h.GetHost(), "duration_ms", float64(took.Microseconds()) / 1000}
	if user != "" {
		attrs = append(attrs, "user", user)
	}
	if level == slog.LevelInfo {
		s.logOnce.Do(func() { s.logLimit = logx.NewLimiter(cmp.Or(s.LogPerMinute, 20)) })
		ok, n := s.logLimit.Allow(d.result + "/" + d.reason)
		if !ok {
			return
		}
		if n > 0 {
			attrs = append(attrs, "suppressed", n)
		}
	}
	slog.Log(ctx, level, "authz decision", attrs...)
}

func (s *Server) decide(ctx context.Context, h *authv3.AttributeContext_HttpRequest) (_ decision, user string) {
	if h == nil {
		return deny("bad-path"), ""
	}
	clean, instance, ok := splitPath(h.GetPath())
	if !ok {
		return deny("bad-path"), ""
	}
	// Everything else under /oauth2/ belongs to the oauth2 filter that runs after authz.
	if strings.HasPrefix(clean, "/oauth2/") && clean != logoutPath {
		d := allow("oauth2")
		if clean == callbackPath {
			// A new login starts without a session cookie, so the one of an earlier account cannot outlive it.
			d.setCookie = s.expireCookie(sessionCookie)
		}
		return d, ""
	}
	cookies := parseCookies(cookieHeaders(h))
	var tokens, expire, authzCookies []string
	retried := false
	seen := map[string]bool{}
	for _, c := range cookies {
		if c.name == reloginCookie {
			retried = true
		}
		if !isAuthCookie(c.name, s.IDTokenCookie) {
			continue
		}
		if c.name == sessionCookie {
			authzCookies = append(authzCookies, c.value)
		}
		if !seen[c.name] {
			seen[c.name] = true
			expire = append(expire, c.name)
		}
		if c.name == s.IDTokenCookie {
			tokens = append(tokens, c.value)
		}
	}
	if clean == logoutPath {
		return s.logout(h, expire), ""
	}
	if len(expire) == 0 {
		return allow("no-cookie"), ""
	}
	v := s.verifier.Load()
	if v == nil {
		return deny("not-ready"), ""
	}
	// Every copy of the ID token cookie must verify and name the same owner.
	owner, idTokenOK := "", len(tokens) > 0
	for _, raw := range tokens {
		o, err := s.owner(ctx, v, raw)
		if err != nil {
			slog.DebugContext(ctx, "id token rejected", "err", err)
		}
		if err != nil || (owner != "" && o != owner) {
			idTokenOK = false
			break
		}
		owner = o
	}
	setCookie := ""
	// drop expires a session cookie of another account together with the 403: this request has no allow that
	// would overwrite it, and it must not count once the ID token is gone.
	drop := func(d decision) decision { return d }
	if idTokenOK {
		setCookie = s.renewSession(authzCookies, owner)
		if s.staleSession(authzCookies, owner) {
			drop = func(d decision) decision { d.expireSession = true; return d }
		}
	} else {
		// The browser drops the ID token cookie when the token expires; the session cookie keeps the owner
		// until the oauth2 filter after authz has refreshed the tokens with the refresh token (session.go).
		var ok bool
		if owner, ok = s.sessionOwner(authzCookies); !ok {
			return s.login(h, expire), ""
		}
	}
	user = telemetry.UserID(s.Salt, owner)
	sessions, err := s.Sessions.ByInstance(ctx, instance)
	if err != nil {
		return drop(deny("internal")), user
	}
	if instance == "" || len(sessions) == 0 {
		return drop(deny("unknown-instance")), user
	}
	reason := "not-owner"
	for i := range sessions {
		se := &sessions[i]
		switch {
		case se.Spec.Owner != owner:
		case se.DeletionTimestamp != nil:
			reason = "deleting"
		case se.Status.Phase != v1alpha1.SessionReady:
			reason = "not-ready"
		default:
			d := allow("owner")
			d.setCookie = setCookie
			return d, user
		}
	}
	if reason == "not-owner" {
		return drop(s.wrongAccount(h, expire, retried)), user
	}
	return drop(deny(reason)), user
}

// wrongAccount (ADR 0024) answers a request to somebody else's session while this host holds a valid login of
// a different account. The first attempt expires those cookies and restarts the login: after an account switch
// on the landing page Keycloak's SSO session already names the new account, so the user lands in the session.
// Keycloak can just as well hand back the same account (a session link of another user, or no switch at all),
// and the browser would come back a non-owner again. The marker cookie ends it there: the second pass is a 403
// that names the cause. Envoy Gateway cannot put prompt=login or prompt=select_account on the authorization
// request, so one bounded attempt is all authz can do.
//
// Only page navigations are restarted. An XHR or WebSocket cannot follow the redirect, and expiring the cookies
// for it would take the login of an IDE open in another tab with it (ADR 0005, amendment 2026-11-19).
func (s *Server) wrongAccount(h *authv3.AttributeContext_HttpRequest, expire []string, retried bool) decision {
	if retried || !navigation(h) {
		d := deny("not-owner")
		d.body = wrongAccountPage(s.InstanceHost)
		return d
	}
	d := s.login(h, expire)
	if d.redirect == nil { // odd path: stay with the 403
		d.body = wrongAccountPage(s.InstanceHost)
		return d
	}
	d.reason = "wrong-account"
	// Host-only (no Domain), so it comes back on the very host that redirected, and the expired auth cookies of
	// this response, which carry Domain, leave it alone. It outlives the redirect round trip and nothing more:
	// the next account switch gets its own attempt.
	c := &http.Cookie{Name: reloginCookie, Value: "1", Path: "/", MaxAge: int(reloginLifetime.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	d.redirect.set = c.String()
	return d
}

// navigation reports whether the request is a top-level page load. Envoy's own denyRedirect reads the same header.
func navigation(h *authv3.AttributeContext_HttpRequest) bool {
	m := h.GetHeaders()["sec-fetch-mode"]
	return m == "" || m == "navigate"
}

func wrongAccountPage(host string) string {
	h := html.EscapeString(host)
	return `<!doctype html><html lang="en"><meta charset="utf-8"><title>Signed in as another account</title>` +
		`<body style="font-family:system-ui,sans-serif;max-width:40em;margin:4em auto"><h1>Signed in as another account</h1>` +
		`<p>This session belongs to a different account than the one this browser is signed in as on <code>` + h + `</code>.</p>` +
		`<p><a href="https://` + h + `/oauth2/logout">Sign out of ` + h + `</a>, then open the session again.</p>`
}

// logout (ADR 0024) answers the logoutPath of the SecurityPolicy itself, before the oauth2 filter gets it: it
// expires the cookies of this host and sends the browser on. Envoy's own logout would end the Keycloak session
// too and land the browser on the instance host root, which serves no page. The landing page passes its
// Keycloak logout URL in "return" so that one click ends both logins; only the issuer's own host is accepted
// there, so the path cannot be turned into an open redirect.
func (s *Server) logout(h *authv3.AttributeContext_HttpRequest, expire []string) decision {
	return decision{result: "login", reason: "logout",
		redirect: &redirect{location: s.logoutTarget(h.GetPath()), expire: expire}}
}

func (s *Server) logoutTarget(path string) string {
	home := "https://" + cmp.Or(s.ServiceHost, s.InstanceHost) + "/"
	_, query, _ := strings.Cut(path, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return home
	}
	ret := q.Get("return")
	if ret == "" || strings.ContainsAny(ret, "\x00\r\n \\") {
		return home
	}
	u, err := url.Parse(ret)
	iss, errIss := url.Parse(s.IssuerURL)
	if err != nil || errIss != nil || iss.Host == "" || u.Scheme != iss.Scheme || !strings.EqualFold(u.Host, iss.Host) {
		return home
	}
	return ret
}

func (s *Server) owner(ctx context.Context, v *oidc.IDTokenVerifier, raw string) (string, error) {
	tok, err := v.Verify(ctx, raw)
	if err != nil {
		return "", err
	}
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return "", err
	}
	o, _ := claims[s.UserClaim].(string)
	if o == "" {
		return "", http.ErrNoCookie // any error: treated as an invalid token
	}
	return o, nil
}

// login builds the redirect that restarts the login; it falls back to a 403 for odd hosts or paths.
func (s *Server) login(h *authv3.AttributeContext_HttpRequest, expire []string) decision {
	host := h.GetHost()
	if host != s.InstanceHost && host != s.WebviewHost {
		host = s.InstanceHost
	}
	p := h.GetPath()
	if strings.ContainsAny(p, "\x00\r\n \\") {
		return deny("bad-path")
	}
	return decision{result: "login", reason: "invalid-token", redirect: &redirect{location: "https://" + host + p, expire: expire}}
}

func cookieHeaders(h *authv3.AttributeContext_HttpRequest) []string {
	var out []string
	if m := h.GetHeaderMap(); m != nil {
		for _, hv := range m.GetHeaders() {
			if strings.EqualFold(hv.GetKey(), "cookie") {
				out = append(out, hv.GetValue(), string(hv.GetRawValue()))
			}
		}
		return out
	}
	for k, v := range h.GetHeaders() {
		if strings.EqualFold(k, "cookie") {
			out = append(out, v)
		}
	}
	return out
}

func (s *Server) response(d decision) *authv3.CheckResponse {
	switch {
	case d.result == "allow":
		ok := &authv3.OkHttpResponse{}
		if d.setCookie != "" {
			ok.ResponseHeadersToAdd = []*corev3.HeaderValueOption{header("Set-Cookie", d.setCookie)}
		}
		return &authv3.CheckResponse{
			Status:       &status.Status{Code: int32(codes.OK)},
			HttpResponse: &authv3.CheckResponse_OkResponse{OkResponse: ok},
		}
	case d.redirect != nil:
		hs := []*corev3.HeaderValueOption{header("Location", d.redirect.location)}
		if d.redirect.set != "" {
			hs = append(hs, header("Set-Cookie", d.redirect.set))
		}
		for _, n := range d.redirect.expire {
			if v := s.expireCookie(n); v != "" {
				hs = append(hs, header("Set-Cookie", v))
			}
		}
		return denied(typev3.StatusCode_Found, hs, "")
	}
	var hs []*corev3.HeaderValueOption
	if d.body != "" {
		hs = []*corev3.HeaderValueOption{header("Content-Type", "text/html; charset=utf-8")}
	}
	if d.expireSession {
		hs = append(hs, header("Set-Cookie", s.expireCookie(sessionCookie)))
	}
	return denied(typev3.StatusCode_Forbidden, hs, d.body)
}

// expireCookie is the Set-Cookie value that deletes a login cookie of the instance host; "" for an invalid name.
func (s *Server) expireCookie(name string) string {
	c := &http.Cookie{Name: name, Path: "/", Domain: s.InstanceHost, MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	return c.String()
}

func denied(code typev3.StatusCode, hs []*corev3.HeaderValueOption, body string) *authv3.CheckResponse {
	return &authv3.CheckResponse{
		Status: &status.Status{Code: int32(codes.PermissionDenied)},
		HttpResponse: &authv3.CheckResponse_DeniedResponse{DeniedResponse: &authv3.DeniedHttpResponse{
			Status: &typev3.HttpStatus{Code: code}, Headers: hs, Body: body,
		}},
	}
}

func header(k, v string) *corev3.HeaderValueOption {
	return &corev3.HeaderValueOption{
		Header:       &corev3.HeaderValue{Key: k, Value: v},
		AppendAction: corev3.HeaderValueOption_APPEND_IF_EXISTS_OR_ADD,
	}
}

// checkSpan starts the span "authz.check" below the traceparent of the request when that is sampled.
// Otherwise it returns a span that records nothing.
func checkSpan(ctx context.Context, h *authv3.AttributeContext_HttpRequest) (context.Context, trace.Span) {
	tp := h.GetHeaders()["traceparent"]
	if tp == "" {
		return ctx, trace.SpanFromContext(context.Background())
	}
	pctx := propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": tp})
	if !trace.SpanContextFromContext(pctx).IsSampled() {
		return ctx, trace.SpanFromContext(context.Background())
	}
	return otel.Tracer("eduide-authz").Start(pctx, "authz.check")
}
