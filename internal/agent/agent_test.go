package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EduIDE/EduIDE-control-plane/internal/agentapi"
)

const tok = "secret-token"

func newAgent(t *testing.T, idePort string) *Agent {
	t.Helper()
	return New(tok, idePort, slog.New(slog.NewJSONHandler(io.Discard, nil)))
}

func portOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Port()
}

func do(t *testing.T, h http.Handler, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var bearer = map[string]string{"Authorization": "Bearer " + tok}

func TestProxyTokenAndStrip(t *testing.T) {
	var gotHeader, gotPath string
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader, gotPath = r.Header.Get(TokenHeader), r.URL.Path
		_, _ = w.Write([]byte("ok"))
	}))
	defer ide.Close()
	p := newAgent(t, portOf(t, ide.URL)).ProxyHandler()

	for name, hdr := range map[string]map[string]string{
		"missing": nil,
		"wrong":   {TokenHeader: "nope"},
		"empty":   {TokenHeader: ""},
	} {
		if w := do(t, p, "GET", "/x", "", hdr); w.Code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", name, w.Code)
		}
	}
	w := do(t, p, "GET", "/x/y", "", map[string]string{TokenHeader: tok})
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if gotHeader != "" || gotPath != "/x/y" {
		t.Errorf("ide saw header %q path %q", gotHeader, gotPath)
	}
}

func TestProxyWebSocketRoundTrip(t *testing.T) {
	var sawToken string
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawToken = r.Header.Get(TokenHeader)
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		line, _ := rw.ReadString('\n')
		_, _ = rw.WriteString("echo:" + line)
		_ = rw.Flush()
	}))
	defer ide.Close()
	a := newAgent(t, portOf(t, ide.URL))
	px := httptest.NewServer(a.ProxyHandler())
	defer px.Close()

	c, err := net.Dial("tcp", strings.TrimPrefix(px.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write([]byte("GET /ws HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" + TokenHeader + ": " + tok + "\r\n\r\n"))
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = c.Write([]byte("hello\n"))
	line, _ := br.ReadString('\n')
	if line != "echo:hello\n" {
		t.Fatalf("got %q", line)
	}
	if sawToken != "" {
		t.Errorf("ide saw token header")
	}
	// the IDE closed its side after echoing, so the count drops back to 0
	deadline := time.Now().Add(3 * time.Second)
	for a.conns.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := a.conns.Load(); n != 0 {
		t.Errorf("connections = %d, want 0", n)
	}
}

func TestProxyCountsOpenConnection(t *testing.T) {
	release := make(chan struct{})
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, rw, _ := http.NewResponseController(w).Hijack()
		defer func() { _ = c.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		<-release
	}))
	defer ide.Close()
	a := newAgent(t, portOf(t, ide.URL))
	px := httptest.NewServer(a.ProxyHandler())
	defer px.Close()
	c, _ := net.Dial("tcp", strings.TrimPrefix(px.URL, "http://"))
	defer func() { _ = c.Close() }()
	_, _ = c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" + TokenHeader + ": " + tok + "\r\n\r\n"))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if n := do(t, a.ControlHandler(), "GET", "/v1/status", "", bearer); !strings.Contains(n.Body.String(), `"connections":1`) {
		t.Errorf("status %s", n.Body)
	}
	close(release)
}

func TestControlAuth(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	for _, rq := range [][2]string{{"POST", "/v1/claim"}, {"GET", "/v1/status"}, {"POST", "/v1/notify"}} {
		for _, hdr := range []map[string]string{nil, {"Authorization": "Bearer wrong"}, {"Authorization": tok}} {
			if w := do(t, h, rq[0], rq[1], `{}`, hdr); w.Code != 401 {
				t.Errorf("%v %v: got %d", rq, hdr, w.Code)
			}
		}
	}
	if w := do(t, h, "GET", "/healthz", "", nil); w.Code != 200 {
		t.Errorf("healthz %d", w.Code)
	}
}

func TestClaim(t *testing.T) {
	a := newAgent(t, "1")
	v0 := a.version
	h := a.ControlHandler()
	claim := func(s string) int {
		return do(t, h, "POST", "/v1/claim", `{"session":"`+s+`","data":{"A":"b"}}`, bearer).Code
	}
	if c := claim("s-1"); c != 200 {
		t.Fatalf("first claim %d", c)
	}
	if c := claim("s-1"); c != 200 {
		t.Errorf("same session %d", c)
	}
	if a.version != v0+1 {
		t.Errorf("idempotent claim bumped version to %d", a.version)
	}
	if c := claim("s-2"); c != 409 {
		t.Errorf("other session %d", c)
	}
	var st agentapi.Status
	_ = json.Unmarshal(do(t, h, "GET", "/v1/status", "", bearer).Body.Bytes(), &st)
	if !st.Claimed || !st.Ready || st.Session == nil || *st.Session != "s-1" || st.LastActivity != nil {
		t.Errorf("status %+v", st)
	}
}

func TestClaimBadBodies(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	big := `{"session":"s","data":{"k":"` + strings.Repeat("x", maxClaimBytes) + `"}}`
	for body, want := range map[string]int{big: 413, `{`: 400, `{"data":{}}`: 400, `{"session":"s","data":{"a":1}}`: 400} {
		if w := do(t, h, "POST", "/v1/claim", body, bearer); w.Code != want {
			t.Errorf("%.30s: got %d want %d", body, w.Code, want)
		}
	}
}

func TestStatusActivityFromHeartbeatOnly(t *testing.T) {
	a := newAgent(t, "1")
	var st agentapi.Status
	get := func() {
		st = agentapi.Status{}
		_ = json.Unmarshal(do(t, a.ControlHandler(), "GET", "/v1/status", "", bearer).Body.Bytes(), &st)
	}
	get()
	if st.LastActivity != nil {
		t.Fatal("activity before heartbeat")
	}
	if w := do(t, a.LocalHandler(), "POST", "/v1/heartbeat", "", nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	get()
	if st.LastActivity == nil || time.Since(*st.LastActivity) > time.Minute {
		t.Errorf("lastActivity %v", st.LastActivity)
	}
}

func poll(t *testing.T, a *Agent, q string) (agentapi.LocalSession, time.Duration) {
	t.Helper()
	start := time.Now()
	w := do(t, a.LocalHandler(), "GET", "/v1/session?"+q, "", nil)
	var s agentapi.LocalSession
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s, time.Since(start)
}

func TestLongPoll(t *testing.T) {
	a := newAgent(t, "1")
	v0 := a.version
	after := func(n int) string { return "after=" + strconv.Itoa(v0+n) }
	if s, d := poll(t, a, after(0)+"&timeout=1"); s.Version != v0 || s.Claimed || d < 900*time.Millisecond {
		t.Errorf("timeout poll: %+v after %v", s, d)
	}
	type res struct {
		s agentapi.LocalSession
		d time.Duration
	}
	run := func(q string, trigger func()) res {
		ch := make(chan res)
		go func() { s, d := poll(t, a, q); ch <- res{s, d} }()
		time.Sleep(100 * time.Millisecond)
		trigger()
		return <-ch
	}
	r := run(after(0)+"&timeout=30", func() {
		do(t, a.ControlHandler(), "POST", "/v1/claim", `{"session":"s","data":{"A":"b"}}`, bearer)
	})
	if r.s.Version != v0+1 || !r.s.Claimed || (*r.s.Data)["A"] != "b" || r.d > 5*time.Second {
		t.Errorf("claim poll: %+v %v", r.s, r.d)
	}
	r = run(after(1)+"&timeout=30", func() {
		do(t, a.ControlHandler(), "POST", "/v1/notify", `{"kind":"idle-warning","message":"bye"}`, bearer)
	})
	if r.s.Version != v0+2 || r.s.Notices == nil || (*r.s.Notices)[0].Message != "bye" {
		t.Errorf("notify poll: %+v", r.s)
	}
	if s, d := poll(t, a, "after=0&timeout=30"); s.Version != v0+2 || d > time.Second {
		t.Errorf("immediate poll: %+v %v", s, d)
	}
}

func TestNotifyValidation(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	for _, body := range []string{`{"kind":"bogus","message":"x"}`, `{"kind":"info","message":"` + strings.Repeat("x", 1025) + `"}`, `x`} {
		if w := do(t, h, "POST", "/v1/notify", body, bearer); w.Code != 400 {
			t.Errorf("%.30s: %d", body, w.Code)
		}
	}
}

func TestNotifyAnnouncementFields(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	soon := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	later := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	ev := `"eventStartsAt":"` + soon + `","eventEndsAt":"` + later + `"`
	for body, want := range map[string]int{
		`{"kind":"info","message":"m","id":"ann-1.1","link":"https://status.example.org/x?a=1",` + ev + `}`: 204,
		`{"kind":"info","message":"m","id":"ann-1.1"}`:                                                      204,
		`{"kind":"info","message":"m"}`:                                                                     204,
		`{"kind":"idle-warning","message":"m","id":"ann-1.1"}`:                                              400,
		`{"kind":"max-warning","message":"m","link":"https://example.org"}`:                                 400,
		`{"kind":"idle-warning","message":"m",` + ev + `}`:                                                  400,
		`{"kind":"info","message":"m","link":"javascript:alert(1)"}`:                                        400,
		`{"kind":"info","message":"m","link":"ftp://example.org/x"}`:                                        400,
		`{"kind":"info","message":"m","link":"/relative"}`:                                                  400,
		`{"kind":"info","message":"m","link":"HTTPS://example.org/x"}`:                                      400,
		`{"kind":"info","message":"m","link":"https://user:pw@example.org/x"}`:                              400,
		`{"kind":"info","message":"m","link":"https://example.org/a b"}`:                                    400,
		`{"kind":"info","message":"m","link":"https://example.org/a\u00a0b"}`:                               400,
		`{"kind":"info","message":"m","link":"https://"}`:                                                   400,
		`{"kind":"info","message":"m","link":"https://#x"}`:                                                 400,
		`{"kind":"info","message":"m","link":"https://?q=1"}`:                                               400,
		`{"kind":"info","message":"m","link":"https://user@example.org"}`:                                   400,
		`{"kind":"info","message":"m","link":"https://example.org?email=a@b"}`:                              204,
		`{"kind":"info","message":"m","link":"https://example.org/%ZZ"}`:                                    204,
		`{"kind":"info","message":"m","link":"https://example.org/` + strings.Repeat("é", 1100) + `"}`:      204,
		`{"kind":"info","message":"m","eventStartsAt":"` + soon + `"}`:                                      400,
		`{"kind":"info","message":"m","eventEndsAt":"` + later + `"}`:                                       400,
	} {
		if w := do(t, h, "POST", "/v1/notify", body, bearer); w.Code != want {
			t.Errorf("%.80s: %d, want %d", body, w.Code, want)
		}
	}
}

func TestAnnouncementPassesThroughAndExpires(t *testing.T) {
	a := newAgent(t, "1")
	soon := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	later := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	for _, b := range []string{
		`{"kind":"info","message":"m","id":"ann-1.2","link":"https://example.org/x","eventStartsAt":"` + soon + `","eventEndsAt":"` + later + `"}`,
		`{"kind":"info","message":"old","id":"ann-2.1","eventStartsAt":"` + past + `","eventEndsAt":"` + past + `"}`,
	} {
		if w := do(t, a.ControlHandler(), "POST", "/v1/notify", b, bearer); w.Code != 204 {
			t.Fatalf("notify: %d", w.Code)
		}
	}
	s, _ := poll(t, a, "after=0&timeout=0")
	if s.Notices == nil || len(*s.Notices) != 1 {
		t.Fatalf("notices: %+v", s.Notices)
	}
	n := (*s.Notices)[0]
	if n.Id == nil || *n.Id != "ann-1.2" || n.Link == nil || *n.Link != "https://example.org/x" || n.EventStartsAt == nil || n.EventEndsAt == nil || n.At != nil {
		t.Errorf("fields lost: %+v", n)
	}
	// A queued notice whose event ends later disappears from the snapshot.
	a.mu.Lock()
	a.notices[0].EventEndsAt = new(time.Now().Add(-time.Second))
	a.mu.Unlock()
	if s, _ := poll(t, a, "after=0&timeout=0"); s.Notices != nil {
		t.Errorf("ended event still served: %+v", s.Notices)
	}
}

func TestReadyzFlips(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(t, "http://"+l.Addr().String())
	_ = l.Close()
	a := newAgent(t, port)
	if w := do(t, a.ControlHandler(), "GET", "/readyz", "", nil); w.Code != 503 {
		t.Fatalf("closed port: %d", w.Code)
	}
	l, err = net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Skip("port taken: ", err)
	}
	defer func() { _ = l.Close() }()
	time.Sleep(1100 * time.Millisecond) // cache TTL
	if w := do(t, a.ControlHandler(), "GET", "/readyz", "", nil); w.Code != 200 {
		t.Errorf("open port: %d", w.Code)
	}
}

func FuzzDecodeClaim(f *testing.F) {
	f.Add(`{"session":"s","data":{"a":"b"}}`)
	f.Add(`{"session":"s","traceparent":"x"}`)
	f.Add(`[`)
	f.Fuzz(func(t *testing.T, in string) {
		req, err := DecodeClaim(bytes.NewReader([]byte(in)))
		if err == nil && req.Session == "" {
			t.Fatal("accepted empty session")
		}
		if len(in) > maxClaimBytes && err == nil {
			t.Fatal("accepted oversized body")
		}
	})
}

func TestVersionGrowsAcrossRestart(t *testing.T) {
	a := newAgent(t, "1")
	do(t, a.ControlHandler(), "POST", "/v1/claim", `{"session":"s","data":{}}`, bearer)
	time.Sleep(5 * time.Millisecond)
	if b := newAgent(t, "1"); b.version <= a.version {
		t.Errorf("restarted agent version %d <= %d", b.version, a.version)
	}
}

func TestClaimResetsActivity(t *testing.T) {
	a := newAgent(t, "1")
	do(t, a.LocalHandler(), "POST", "/v1/heartbeat", "", nil)
	do(t, a.ControlHandler(), "POST", "/v1/claim", `{"session":"s","data":{}}`, bearer)
	var st agentapi.Status
	_ = json.Unmarshal(do(t, a.ControlHandler(), "GET", "/v1/status", "", bearer).Body.Bytes(), &st)
	if st.LastActivity != nil {
		t.Errorf("pre-claim heartbeat leaked into status: %v", st.LastActivity)
	}
}

func TestNotifyCountsCharacters(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	if w := do(t, h, "POST", "/v1/notify", `{"kind":"info","message":"`+strings.Repeat("ä", 1024)+`"}`, bearer); w.Code != 204 {
		t.Errorf("1024 non-ASCII characters: %d", w.Code)
	}
}

func TestNotifyMaxEscapedPayload(t *testing.T) {
	h := newAgent(t, "1").ControlHandler()
	body := `{"kind":"info","message":"` + strings.Repeat(`\u0026`, 1024) + `","link":"https://example.org/` + strings.Repeat("a", 2048-len("https://example.org/")) + `"}`
	if w := do(t, h, "POST", "/v1/notify", body, bearer); w.Code != 204 {
		t.Errorf("1024 escaped characters and a 2048 character link: %d", w.Code)
	}
}

// rawProxy sends a raw HTTP/1.1 request through a real proxy listener and returns the status and the headers the IDE saw.
func rawProxy(t *testing.T, req string) (int, http.Header) {
	t.Helper()
	seen := make(chan http.Header, 1)
	ide := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen <- r.Header }))
	defer ide.Close()
	px := httptest.NewServer(newAgent(t, portOf(t, ide.URL)).ProxyHandler())
	defer px.Close()
	c, err := net.Dial("tcp", strings.TrimPrefix(px.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write([]byte(req))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	select {
	case h := <-seen:
		return resp.StatusCode, h
	default:
		return resp.StatusCode, nil
	}
}

func TestProxyHeaderTricks(t *testing.T) {
	const head = "GET / HTTP/1.1\r\nHost: x\r\n"
	for name, tc := range map[string]struct {
		hdr  string
		want int
	}{
		"lowercase":           {"x-eduide-instance-token: " + tok + "\r\n", 200},
		"duplicate wrong":     {TokenHeader + ": " + tok + "\r\n" + TokenHeader + ": x\r\n", 403},
		"duplicate same":      {TokenHeader + ": " + tok + "\r\n" + TokenHeader + ": " + tok + "\r\n", 403},
		"comma list":          {TokenHeader + ": " + tok + ", x\r\n", 403},
		"hop-by-hop":          {"Connection: " + TokenHeader + "\r\n" + TokenHeader + ": " + tok + "\r\n", 200},
		"hop-by-hop no token": {"Connection: " + TokenHeader + "\r\n", 403},
	} {
		code, seen := rawProxy(t, head+tc.hdr+"\r\n")
		if code != tc.want {
			t.Errorf("%s: got %d want %d", name, code, tc.want)
		}
		for k := range seen {
			if strings.EqualFold(k, TokenHeader) {
				t.Errorf("%s: ide saw %s", name, k)
			}
		}
	}
}

func TestProxyKeepsForwardedHeaders(t *testing.T) {
	code, seen := rawProxy(t, "GET / HTTP/1.1\r\nHost: ide.example.org\r\n"+TokenHeader+": "+tok+
		"\r\nX-Forwarded-Proto: https\r\nX-Forwarded-Host: ide.example.org\r\nX-Forwarded-For: 192.0.2.1\r\n\r\n")
	if code != 200 || seen.Get("X-Forwarded-Proto") != "https" || seen.Get("X-Forwarded-Host") != "ide.example.org" ||
		seen.Get("X-Forwarded-For") != "192.0.2.1" {
		t.Errorf("code %d, ide saw %v", code, seen)
	}
}

func TestHeartbeatDropsIdleWarnings(t *testing.T) {
	a := newAgent(t, "1")
	for _, kind := range []string{"idle-warning", "max-warning"} {
		body := `{"kind":"` + kind + `","message":"soon"}`
		if w := do(t, a.ControlHandler(), "POST", "/v1/notify", body, bearer); w.Code != 204 {
			t.Fatalf("notify %s: %d", kind, w.Code)
		}
	}
	before, _ := poll(t, a, "after=0&timeout=0")
	if before.Notices == nil || len(*before.Notices) != 2 {
		t.Fatalf("notices before: %+v", before.Notices)
	}
	do(t, a.LocalHandler(), "POST", "/v1/heartbeat", "", nil)
	after, _ := poll(t, a, "after=0&timeout=0")
	if after.Version <= before.Version {
		t.Errorf("version did not grow: %d -> %d", before.Version, after.Version)
	}
	if after.Notices == nil || len(*after.Notices) != 1 || (*after.Notices)[0].Kind != agentapi.MaxWarning {
		t.Errorf("notices after: %+v", after.Notices)
	}
}

func milestonesOf(t *testing.T, a *Agent) map[string]time.Time {
	t.Helper()
	var st agentapi.Status
	_ = json.Unmarshal(do(t, a.ControlHandler(), "GET", "/v1/status", "", bearer).Body.Bytes(), &st)
	out := map[string]time.Time{}
	if st.Milestones != nil {
		for _, m := range *st.Milestones {
			out[m.Name] = m.At
		}
	}
	return out
}

func TestMilestonesAgentSide(t *testing.T) {
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer ide.Close()
	a := newAgent(t, portOf(t, ide.URL))
	hdr := map[string]string{TokenHeader: tok}
	do(t, a.ProxyHandler(), "GET", "/", "", hdr)
	if m := milestonesOf(t, a); len(m) != 0 {
		t.Fatalf("idle pod traffic is a milestone: %v", m)
	}
	do(t, a.ControlHandler(), "POST", "/v1/claim", `{"session":"s-1","data":{"A":"b"}}`, bearer)
	do(t, a.ProxyHandler(), "GET", "/", "", hdr)
	do(t, a.ProxyHandler(), "GET", "/again", "", hdr)
	do(t, a.LocalHandler(), "GET", "/v1/session?timeout=0", "", nil)
	m := milestonesOf(t, a)
	for _, n := range []string{"claim-received", "first-request", "data-delivered"} {
		if m[n].IsZero() {
			t.Errorf("missing %s in %v", n, m)
		}
	}
	if !m["claim-received"].Before(m["first-request"]) && !m["claim-received"].Equal(m["first-request"]) {
		t.Errorf("order: %v", m)
	}
	a.mu.Lock()
	n := len(a.milestones)
	a.mu.Unlock()
	if n != 3 {
		t.Errorf("repeated requests added milestones: %d", n)
	}
}

func TestMilestoneReport(t *testing.T) {
	a := newAgent(t, "1")
	h := a.LocalHandler()
	at := time.Now().Add(-time.Second).UTC().Truncate(time.Millisecond)
	post := func(name string, at time.Time) int {
		b, _ := json.Marshal(agentapi.Milestone{Name: name, At: at})
		return do(t, h, "POST", "/v1/milestones", string(b), nil).Code
	}
	if c := post("plugin-host-started", at); c != 204 {
		t.Fatalf("code %d", c)
	}
	post("plugin-host-started", at.Add(time.Second)) // the first report wins
	if got := milestonesOf(t, a)["plugin-host-started"]; !got.Equal(at) {
		t.Errorf("got %v, want %v", got, at)
	}
	for name, c := range map[string]int{"claim-received": 400, "data-delivered": 400, "nonsense": 400, "": 400} {
		if got := post(name, at); got != c {
			t.Errorf("%q: %d, want %d", name, got, c)
		}
	}
	if c := post("workspace-ready", time.Now().Add(time.Hour)); c != 400 {
		t.Errorf("future timestamp: %d", c)
	}
	if c := post("workspace-ready", time.Time{}); c != 400 {
		t.Errorf("zero timestamp: %d", c)
	}
	if c := do(t, h, "POST", "/v1/milestones", `{bad`, nil).Code; c != 400 {
		t.Errorf("bad json: %d", c)
	}
}

func TestMilestonesBounded(t *testing.T) {
	a := newAgent(t, "1")
	for i := 0; i < 50; i++ {
		a.mu.Lock()
		a.addMilestone("n"+strconv.Itoa(i), time.Now())
		a.mu.Unlock()
	}
	if len(a.milestones) != maxMilestones {
		t.Errorf("len %d, want %d", len(a.milestones), maxMilestones)
	}
	if len(reportable)+4 > maxMilestones {
		t.Errorf("allowlist (%d) plus agent milestones exceed the bound", len(reportable))
	}
}

func TestExpiredNoticesAreDropped(t *testing.T) {
	a := newAgent(t, "1")
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, at := range []string{past, future} {
		body := `{"kind":"max-warning","message":"soon","at":"` + at + `"}`
		if w := do(t, a.ControlHandler(), "POST", "/v1/notify", body, bearer); w.Code != 204 {
			t.Fatalf("notify: %d", w.Code)
		}
	}
	s, _ := poll(t, a, "after=0&timeout=0")
	if s.Notices == nil || len(*s.Notices) != 1 || (*s.Notices)[0].At.Before(time.Now()) {
		t.Errorf("notices: %+v", s.Notices)
	}
	// A queued notice that expires later disappears from the snapshot.
	a.mu.Lock()
	a.notices[0].At = new(time.Now().Add(-time.Second))
	a.mu.Unlock()
	if s, _ := poll(t, a, "after=0&timeout=0"); s.Notices != nil {
		t.Errorf("expired notice still served: %+v", s.Notices)
	}
}

func TestProxyScopesIDECookiesToTheInstancePath(t *testing.T) {
	ide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "theia-connection-token=abc; Path=/; HttpOnly; SameSite=Strict")
		w.Header().Add("Set-Cookie", "deep=1; path=/sub; Secure")
		w.Header().Add("Set-Cookie", "nopath=1; HttpOnly")
		w.Header().Add("Set-Cookie", "already=1; Path=/inst123/x")
		w.Header().Add("Set-Cookie", "spaced=1; Path =/; HttpOnly")
		w.Header().Add("Set-Cookie", "spaced2=1;\tPath=\t/")
		w.Header().Add("Set-Cookie", "bare=1; Path=/inst123")
		w.Header().Add("Set-Cookie", "dom=1; Domain=example.org; Path=/")
		w.Header().Add("Set-Cookie", "eduide-id=forged; Path=/")
		w.Header().Add("Set-Cookie", "AccessToken-1=forged; Path=/")
		_, _ = w.Write([]byte("ok"))
	}))
	defer ide.Close()
	a := newAgent(t, portOf(t, ide.URL))
	a.PathPrefix = "/inst123/"
	w := do(t, a.ProxyHandler(), "GET", "/", "", map[string]string{TokenHeader: tok})
	got := w.Result().Header.Values("Set-Cookie")
	want := []string{
		"theia-connection-token=abc; Path=/inst123/; HttpOnly; SameSite=Strict",
		"deep=1; Path=/inst123/sub; Secure",
		"nopath=1; HttpOnly",
		"already=1; Path=/inst123/x",
		"spaced=1; Path=/inst123/; HttpOnly",
		"spaced2=1; Path=/inst123/",
		"bare=1; Path=/inst123",
		"dom=1; Path=/inst123/",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("Set-Cookie\n got %q\nwant %q", got, want)
	}

	// Without a prefix (older operator) the cookies pass unchanged.
	a.PathPrefix = ""
	w = do(t, a.ProxyHandler(), "GET", "/", "", map[string]string{TokenHeader: tok})
	if v := w.Result().Header.Values("Set-Cookie")[0]; v != "theia-connection-token=abc; Path=/; HttpOnly; SameSite=Strict" {
		t.Fatalf("unchanged cookie %q", v)
	}
}
