package gitpolicy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
	"github.com/EduIDE/EduIDE-control-plane/internal/config"
	"github.com/EduIDE/EduIDE-control-plane/internal/gitaccount"
	"github.com/EduIDE/EduIDE-control-plane/internal/gitapi"
	"github.com/EduIDE/EduIDE-control-plane/internal/telemetry"
)

const (
	ns          = "eduide"
	instanceTok = "instance-token-1"
	proxyTok    = "proxy-token-1"
	ghToken     = "gho_upstream_secret_token"
	glToken     = "glpat_upstream_secret_token"
)

type fakeSessions []v1alpha1.IDESession

func (f fakeSessions) ByInstance(_ context.Context, instance string) ([]v1alpha1.IDESession, error) {
	var out []v1alpha1.IDESession
	for _, s := range f {
		if s.Status.Instance == instance {
			out = append(out, s)
		}
	}
	return out, nil
}

type rig struct {
	h *Handler
	k client.Client
}

func session(name, owner, instance, dataSecret string, phase v1alpha1.SessionPhase) v1alpha1.IDESession {
	return v1alpha1.IDESession{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec:   v1alpha1.IDESessionSpec{Owner: owner, TemplateRef: "t", DataSecretRef: dataSecret},
		Status: v1alpha1.IDESessionStatus{Phase: phase, Instance: instance}}
}

func newRig(t *testing.T, sessions ...v1alpha1.IDESession) *rig {
	t.Helper()
	sch := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(sch)
	k := fake.NewClientBuilder().WithScheme(sch).Build()
	keys, err := gitaccount.NewKeys([]byte(strings.Repeat("k", 40)))
	if err != nil {
		t.Fatal(err)
	}
	provs := []config.GitProvider{
		{Name: "github", Type: "github", Host: "github.com", DisplayName: "GitHub", InactivityExpiry: &metav1.Duration{Duration: time.Hour}},
		{Name: "gitlab", Type: "gitlab", Host: "gitlab.example.org", DisplayName: "Example GitLab", InactivityExpiry: &metav1.Duration{Duration: time.Hour}},
	}
	var entries []gitaccount.Entry
	for _, p := range provs {
		entries = append(entries, gitaccount.Entry{Config: p})
	}
	m := gitaccount.NewManager(k, ns, keys, entries)
	ctx := context.Background()
	if err := m.Save(ctx, "alice", "github", gitaccount.Token{Access: ghToken}, gitaccount.Account{Login: "alice"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(ctx, "alice", "gitlab", gitaccount.Token{Access: glToken}, gitaccount.Account{Login: "alice"}); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, data map[string]string) {
		s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Data: map[string][]byte{}}
		for k, v := range data {
			s.Data[k] = []byte(v)
		}
		if err := k.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	mk("ide-inst1-token", map[string]string{v1alpha1.InstanceTokenKey: instanceTok})
	mk("data-alice", map[string]string{"GIT_URI": "https://x:vcs-token@github.com/Owner/Repo.git"})
	mk("data-alice-gitlab", map[string]string{"GIT_URI": "https://gitlab.example.org/group/sub/proj"})
	mk("data-nogit", map[string]string{"OTHER": "x"})
	proxyTokenFile := filepath.Join(t.TempDir(), "proxy-token")
	if err := os.WriteFile(proxyTokenFile, []byte(proxyTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &rig{k: k, h: &Handler{Sessions: fakeSessions(sessions), Secrets: k, Accounts: m, Namespace: ns, ProxyTokenFile: proxyTokenFile, LandingURL: "https://ide.example.org", Salt: []byte("salt")}}
}

func (r *rig) call(token string, req gitapi.AuthorizeRequest) (int, gitapi.AuthorizeResponse, string) {
	b, _ := json.Marshal(req)
	hr := httptest.NewRequest(http.MethodPost, gitapi.AuthorizePath, bytes.NewReader(b))
	if token != "" {
		hr.Header.Set("Authorization", "Bearer "+token)
	}
	hr.Header.Set(gitapi.ProxyTokenHeader, proxyTok)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, hr)
	var out gitapi.AuthorizeResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestAuthorize(t *testing.T) {
	ready := func(owner, data string) []v1alpha1.IDESession {
		return []v1alpha1.IDESession{session("s", owner, "inst1", data, v1alpha1.SessionReady)}
	}
	del := session("s-del", "alice", "inst1", "data-alice", v1alpha1.SessionReady)
	now := metav1.Now()
	del.DeletionTimestamp, del.Finalizers = &now, []string{"x"}
	req := func(host, repo, kind string) gitapi.AuthorizeRequest {
		return gitapi.AuthorizeRequest{Instance: "inst1", Host: host, Repository: repo, Kind: kind}
	}
	tests := []struct {
		name     string
		sessions []v1alpha1.IDESession
		token    string
		req      gitapi.AuthorizeRequest
		code     int
		allow    bool
		reason   string
		upstream string // "user:password" or ""
		msgHas   string
	}{
		{"missing token", nil, "", req("github.com", "o/r", "read"), 401, false, "", "", ""},
		{"wrong token", ready("alice", ""), "nope", req("github.com", "o/r", "read"), 401, false, "", "", ""},
		{"unknown instance", nil, instanceTok, gitapi.AuthorizeRequest{Instance: "other", Host: "github.com", Repository: "o/r", Kind: "read"}, 401, false, "", "", ""},
		{"bad kind", nil, instanceTok, req("github.com", "o/r", "delete"), 400, false, "", "", ""},
		{"bad instance name", nil, instanceTok, gitapi.AuthorizeRequest{Instance: "../x", Host: "github.com", Repository: "o/r", Kind: "read"}, 400, false, "", "", ""},
		{"idle instance without session", nil, instanceTok, req("github.com", "o/r", "read"), 200, false, "not-ready", "", ""},
		{"session starting", []v1alpha1.IDESession{session("s", "alice", "inst1", "", v1alpha1.SessionStarting)}, instanceTok, req("github.com", "o/r", "read"), 200, false, "not-ready", "", ""},
		{"session deleting", []v1alpha1.IDESession{del}, instanceTok, req("github.com", "o/r", "read"), 200, false, "not-ready", "", ""},
		{"unknown host", ready("alice", ""), instanceTok, req("evil.example.com", "o/r", "read"), 200, false, "unknown-host", "", "not a Git host"},
		{"read session repository with account", ready("alice", "data-alice"), instanceTok, req("github.com", "Owner/Repo", "read"), 200, true, "ok", "x-access-token:" + ghToken, ""},
		{"read gitlab session repository", ready("alice", "data-alice-gitlab"), instanceTok, req("gitlab.example.org", "group/sub/proj", "read"), 200, true, "ok", "oauth2:" + glToken, ""},
		{"read host case", ready("alice", "data-alice"), instanceTok, req("GitHub.COM", "Owner/Repo.git", "read"), 200, true, "ok", "x-access-token:" + ghToken, ""},
		{"read another repository is anonymous even with an account", ready("alice", "data-alice"), instanceTok, req("github.com", "o/r", "read"), 200, true, "anonymous-other", "", ""},
		{"read without GIT_URI is anonymous even with an account", ready("alice", "data-nogit"), instanceTok, req("github.com", "Owner/Repo", "read"), 200, true, "anonymous-other", "", ""},
		{"read same path on another host is anonymous", ready("alice", "data-alice"), instanceTok, req("gitlab.example.org", "Owner/Repo", "read"), 200, true, "anonymous-other", "", ""},
		{"read session repository without account: another owner's account is never used", ready("bob", "data-alice"), instanceTok, req("github.com", "Owner/Repo", "read"), 200, true, "anonymous", "", ""},
		{"push without account", ready("bob", "data-alice"), instanceTok, req("github.com", "Owner/Repo", "push"), 200, false, "connect", "", "Connect your GitHub account"},
		{"push to session repository", ready("alice", "data-alice"), instanceTok, req("github.com", "Owner/Repo", "push"), 200, true, "ok", "x-access-token:" + ghToken, ""},
		{"push with .git and slash", ready("alice", "data-alice"), instanceTok, req("github.com", "/Owner/Repo.git/", "push"), 200, true, "ok", "x-access-token:" + ghToken, ""},
		{"push host case", ready("alice", "data-alice"), instanceTok, req("GITHUB.com", "Owner/Repo", "push"), 200, true, "ok", "x-access-token:" + ghToken, ""},
		{"push to gitlab session repository", ready("alice", "data-alice-gitlab"), instanceTok, req("gitlab.example.org", "group/sub/proj", "push"), 200, true, "ok", "oauth2:" + glToken, ""},
		{"push elsewhere", ready("alice", "data-alice"), instanceTok, req("github.com", "Owner/Other", "push"), 200, false, "push-rule", "", "github.com/Owner/Repo"},
		{"push same path on another host", ready("alice", "data-alice"), instanceTok, req("gitlab.example.org", "Owner/Repo", "push"), 200, false, "push-rule", "", "github.com/Owner/Repo"},
		{"push without GIT_URI", ready("alice", "data-nogit"), instanceTok, req("github.com", "Owner/Repo", "push"), 200, false, "push-rule", "", "(none)"},
		{"push without data secret", ready("alice", ""), instanceTok, req("github.com", "Owner/Repo", "push"), 200, false, "push-rule", "", "(none)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, tc.sessions...)
			code, resp, raw := r.call(tc.token, tc.req)
			if code != tc.code {
				t.Fatalf("status %d, want %d (%s)", code, tc.code, raw)
			}
			if code != 200 {
				return
			}
			if resp.Allow != tc.allow || resp.Reason != tc.reason {
				t.Fatalf("allow=%v reason=%q, want %v %q (%s)", resp.Allow, resp.Reason, tc.allow, tc.reason, raw)
			}
			got := ""
			if resp.Upstream != nil {
				got = resp.Upstream.Username + ":" + resp.Upstream.Password
			}
			if got != tc.upstream {
				t.Errorf("upstream %q, want %q", got, tc.upstream)
			}
			if tc.msgHas != "" && !strings.Contains(resp.Message, tc.msgHas) {
				t.Errorf("message %q lacks %q", resp.Message, tc.msgHas)
			}
			if !resp.Allow && (strings.Contains(raw, ghToken) || strings.Contains(raw, "vcs-token")) {
				t.Error("a denial carries a secret")
			}
			if len(tc.sessions) > 0 && resp.Reason != "not-ready" && resp.User != telemetry.UserID([]byte("salt"), tc.sessions[0].Spec.Owner) {
				t.Errorf("user %q", resp.User)
			}
		})
	}
}

func TestAuthorizeReportsAccountAndSessionRepository(t *testing.T) {
	read := func(owner, repo string) gitapi.AuthorizeResponse {
		r := newRig(t, session("s", owner, "inst1", "data-alice", v1alpha1.SessionReady))
		_, resp, _ := r.call(instanceTok, gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: repo, Kind: "read"})
		return resp
	}
	if r := read("alice", "o/r"); !r.Connected || r.SessionRepository != "github.com/Owner/Repo" || r.Upstream != nil {
		t.Errorf("other repository with account: %+v", r)
	}
	if r := read("bob", "o/r"); r.Connected || r.SessionRepository != "github.com/Owner/Repo" {
		t.Errorf("other repository without account: %+v", r)
	}
}

func TestAuthorizeMarksAccountUsed(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "data-alice", v1alpha1.SessionReady))
	sec := &corev1.Secret{}
	name := client.ObjectKey{Namespace: ns, Name: gitaccount.SecretName("alice", "github")}
	// Make the last use old, so the next use writes it again.
	if err := r.k.Get(context.Background(), name, sec); err != nil {
		t.Fatal(err)
	}
	sec.Annotations[v1alpha1.AnnotationGitLastUsed] = time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	if err := r.k.Update(context.Background(), sec); err != nil {
		t.Fatal(err)
	}
	if code, resp, _ := r.call(instanceTok, gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "Owner/Repo", Kind: "read"}); code != 200 || !resp.Allow {
		t.Fatal(code, resp)
	}
	if err := r.k.Get(context.Background(), name, sec); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, sec.Annotations[v1alpha1.AnnotationGitLastUsed])
	if err != nil || time.Since(at) > time.Minute {
		t.Errorf("last used %v %v", at, err)
	}
}

func TestRateLimitPerInstance(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "", v1alpha1.SessionReady))
	req := gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "o/r", Kind: "read"}
	limited := false
	for range perInstanceBurst + 5 {
		if code, _, _ := r.call(instanceTok, req); code == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Error("no rate limit")
	}
	// Another instance has its own budget.
	other := gitapi.AuthorizeRequest{Instance: "inst2", Host: "github.com", Repository: "o/r", Kind: "read"}
	if code, _, _ := r.call(instanceTok, other); code == http.StatusTooManyRequests {
		t.Error("instances share a budget")
	}
}

func TestBurstOverManyDistinctRepositoriesPasses(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "", v1alpha1.SessionReady))
	for i := range 40 { // npm install with 40 Git dependencies, git submodule update --jobs 8 over 40 submodules
		req := gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: fmt.Sprintf("o/r%d", i), Kind: "read"}
		if code, _, _ := r.call(instanceTok, req); code != http.StatusOK {
			t.Fatalf("repository %d: status %d", i, code)
		}
	}
}

// fakeClock is a settable clock for the caches of the handler.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func (r *rig) setSecretToken(t *testing.T, instance, token string) {
	t.Helper()
	ctx := context.Background()
	name := "ide-" + instance + "-token"
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Data: map[string][]byte{v1alpha1.InstanceTokenKey: []byte(token)}}
	if err := r.k.Create(ctx, sec); err != nil {
		if err := r.k.Update(ctx, sec); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTokenCacheExpires(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "", v1alpha1.SessionReady))
	clk := &fakeClock{t: time.Now()}
	r.h.now = clk.now
	req := gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "o/r", Kind: "read"}
	if code, _, _ := r.call(instanceTok, req); code != http.StatusOK {
		t.Fatalf("first call: %d", code)
	}
	r.setSecretToken(t, "inst1", "rotated-token")
	clk.t = clk.t.Add(tokenTTL - time.Second)
	if code, _, _ := r.call(instanceTok, req); code != http.StatusOK {
		t.Errorf("inside the TTL the cached hash stays in use: %d", code)
	}
	clk.t = clk.t.Add(2 * time.Second)
	if code, _, _ := r.call(instanceTok, req); code != http.StatusUnauthorized {
		t.Errorf("after the TTL the old token is refused: %d", code)
	}
	if code, _, _ := r.call("rotated-token", req); code != http.StatusOK {
		t.Errorf("after the TTL the new token works: %d", code)
	}
}

func TestMissingSecretIsRememberedForMissTTLOnly(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst9", "", v1alpha1.SessionReady))
	clk := &fakeClock{t: time.Now()}
	r.h.now = clk.now
	req := gitapi.AuthorizeRequest{Instance: "inst9", Host: "github.com", Repository: "o/r", Kind: "read"}
	if code, _, _ := r.call("tok9", req); code != http.StatusUnauthorized {
		t.Fatalf("no Secret yet: %d", code)
	}
	r.setSecretToken(t, "inst9", "tok9")
	clk.t = clk.t.Add(missTTL - time.Second)
	if code, _, _ := r.call("tok9", req); code != http.StatusUnauthorized {
		t.Errorf("inside missTTL the missing Secret is remembered: %d", code)
	}
	clk.t = clk.t.Add(2 * time.Second)
	if code, _, _ := r.call("tok9", req); code != http.StatusOK {
		t.Errorf("after missTTL the new Secret is read: %d", code)
	}
}

// countingReader counts the Secret reads of the handler.
type countingReader struct {
	client.Reader
	n atomic.Int64
}

func (c *countingReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	c.n.Add(1)
	return c.Reader.Get(ctx, key, obj, opts...)
}

func TestWrongTokensDoNotDrainTheBucketOfTheSession(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "", v1alpha1.SessionReady))
	cr := &countingReader{Reader: r.k}
	r.h.Secrets = cr
	req := gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "o/r", Kind: "read"}
	for i := range 5 * perInstanceBurst {
		if code, _, _ := r.call(fmt.Sprintf("wrong-%d", i), req); code != http.StatusUnauthorized {
			t.Fatalf("wrong token: %d", code)
		}
	}
	if code, _, _ := r.call(instanceTok, req); code != http.StatusOK {
		t.Errorf("the real caller is locked out: %d", code)
	}
	if n := cr.n.Load(); n > 3 { // the first lookup, plus Secrets of the decision itself
		t.Errorf("%d Secret reads for %d wrong tokens: the token is not cached", n, 5*perInstanceBurst)
	}
}

func TestMadeUpInstanceNamesAreBounded(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "", v1alpha1.SessionReady))
	cr := &countingReader{Reader: r.k}
	r.h.Secrets = cr
	limited := 0
	for i := range 3 * unknownLookupBurst {
		req := gitapi.AuthorizeRequest{Instance: fmt.Sprintf("made-up-%d", i), Host: "github.com", Repository: "o/r", Kind: "read"}
		if code, _, _ := r.call("x", req); code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 || cr.n.Load() > unknownLookupBurst+unknownLookupRate {
		t.Errorf("limited %d, %d Secret reads", limited, cr.n.Load())
	}
	// A real instance is not affected by the flood, and its first lookup does not draw on the budget of unknown ones.
	req := gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "o/r", Kind: "read"}
	if code, _, _ := r.call(instanceTok, req); code != http.StatusOK {
		t.Errorf("a real instance is refused during a flood: %d", code)
	}
}

func TestTokenCacheAndLimitersAreBounded(t *testing.T) {
	r := newRig(t)
	for i := range maxTracked + 50 {
		_, _ = r.h.lookupToken(context.Background(), fmt.Sprintf("n%d", i), time.Now())
		r.h.allow(fmt.Sprintf("n%d", i))
	}
	if len(r.h.tokens) > maxTracked || len(r.h.limiters) > maxTracked {
		t.Errorf("%d tokens, %d limiters", len(r.h.tokens), len(r.h.limiters))
	}
}

func TestAuthorizeNeedsTheProxyToken(t *testing.T) {
	r := newRig(t, session("s", "alice", "inst1", "data-alice", v1alpha1.SessionReady))
	body, _ := json.Marshal(gitapi.AuthorizeRequest{Instance: "inst1", Host: "github.com", Repository: "o/r", Kind: "read"})
	call := func(proxyToken string) int {
		hr := httptest.NewRequest(http.MethodPost, gitapi.AuthorizePath, bytes.NewReader(body))
		hr.Header.Set("Authorization", "Bearer "+instanceTok)
		if proxyToken != "" {
			hr.Header.Set(gitapi.ProxyTokenHeader, proxyToken)
		}
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, hr)
		return rec.Code
	}
	if c := call(proxyTok); c != http.StatusOK {
		t.Errorf("valid: %d", c)
	}
	if c := call(""); c != http.StatusForbidden {
		t.Errorf("missing: %d", c)
	}
	if c := call(proxyTok + "x"); c != http.StatusForbidden {
		t.Errorf("wrong: %d", c)
	}
	if c := call(instanceTok); c != http.StatusForbidden {
		t.Errorf("the instance token is not the proxy token: %d", c)
	}
	// Fail closed: no secret configured, empty file, file gone.
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, file := range map[string]string{"not configured": "", "empty": empty, "missing": filepath.Join(t.TempDir(), "none")} {
		r.h.ProxyTokenFile = file
		if c := call(proxyTok); c != http.StatusForbidden {
			t.Errorf("%s: %d", name, c)
		}
		if c := call(""); c != http.StatusForbidden {
			t.Errorf("%s, no header: %d", name, c)
		}
	}
}

func TestOnlyPostOnItsPath(t *testing.T) {
	r := newRig(t)
	for _, tc := range []struct{ method, path string }{{"GET", gitapi.AuthorizePath}, {"POST", "/other"}} {
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", tc.method, tc.path, rec.Code)
		}
	}
}
