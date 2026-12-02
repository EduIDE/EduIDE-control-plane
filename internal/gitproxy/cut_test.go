package gitproxy

import (
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EduIDE/EduIDE-control-plane/internal/config"
	"github.com/EduIDE/EduIDE-control-plane/internal/gitapi"
	"github.com/EduIDE/EduIDE-control-plane/internal/telemetry"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func loggedRig(t *testing.T, idle time.Duration, logs io.Writer, upstream http.HandlerFunc) *httptest.Server {
	t.Helper()
	up := httptest.NewTLSServer(upstream)
	t.Cleanup(up.Close)
	tr := &http.Transport{
		DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, up.Listener.Addr().String())
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, // #nosec G402 -- test fake
	}
	h := New([]config.GitProvider{{Name: "p", Host: "h.test", DisplayName: "Host"}}, "https://landing.test", anonymous(), tr, slog.New(slog.NewTextHandler(logs, nil)))
	h.idle = idle
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// A push whose first bytes arrive after peekTimeout must still reach the provider and get its answer.
func TestLatePushBodyReachesProvider(t *testing.T) {
	got := make(chan string, 1)
	srv := idleRig(t, time.Minute, 0, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
		_, _ = w.Write([]byte("0000"))
	})
	body := "00a0" + "0000000000000000000000000000000000000000 1111111111111111111111111111111111111111 refs/heads/main\x00 report-status side-band-64k\n0000PACK"
	pr, pw := io.Pipe()
	go func() {
		time.Sleep(peekTimeout + 500*time.Millisecond)
		_, _ = pw.Write([]byte(body))
		_ = pw.Close()
	}()
	req, _ := http.NewRequest("POST", srv.URL+"/h.test/o/r/git-receive-pack", pr)
	req.Header.Set(gitapi.InstanceHeader, "i")
	req.Header.Set("Authorization", "Bearer t")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("client error: %v", err)
	}
	ans, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || string(ans) != "0000" {
		t.Errorf("answer %d %q", res.StatusCode, ans)
	}
	select {
	case s := <-got:
		if s != body {
			t.Errorf("provider got %q", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the provider never received the push")
	}
}

// A transfer cut after the answer began is still logged and counted.
func TestAbortedAnswerIsLogged(t *testing.T) {
	var logs syncBuffer
	aborted := telemetry.GitProxyRequests.WithLabelValues("p", gitapi.KindPush, resultAborted)
	before := testutil.ToFloat64(aborted)
	srv := loggedRig(t, 300*time.Millisecond, &logs, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte("0008abcd"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	req, _ := http.NewRequest("POST", srv.URL+"/h.test/o/r/git-receive-pack", strings.NewReader("0000"))
	req.Header.Set(gitapi.InstanceHeader, "i")
	req.Header.Set("Authorization", "Bearer t")
	if res, err := http.DefaultClient.Do(req); err == nil {
		_, err = io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err == nil {
			t.Error("the client must see the cut")
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(logs.String(), "result=aborted") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if l := logs.String(); !strings.Contains(l, "git request") || !strings.Contains(l, "result=aborted") {
		t.Errorf("no log line for the cut push: %q", l)
	}
	if got := testutil.ToFloat64(aborted) - before; got != 1 {
		t.Errorf("aborted counter rose by %v, want 1", got)
	}
}

// cleanEndOnCancel is a provider whose answer ends without an error at the moment the request is cancelled, as a
// provider does that closes its answer in reaction to the cut.
type cleanEndOnCancel struct{}

func (cleanEndOnCancel) RoundTrip(r *http.Request) (*http.Response, error) {
	_, _ = io.Copy(io.Discard, r.Body)
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte("0008abcd"))
		<-r.Context().Done()
		_ = pw.Close()
	}()
	return &http.Response{StatusCode: 200, ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{"Content-Type": {"application/x-git-receive-pack-result"}}, Body: pr, Request: r}, nil
}

// A stalled transfer counts as cut even when the provider ends its answer cleanly at the moment of the cut.
func TestIdleCutWithCleanEndIsAborted(t *testing.T) {
	var logs syncBuffer
	aborted := telemetry.GitProxyRequests.WithLabelValues("p", gitapi.KindPush, resultAborted)
	before := testutil.ToFloat64(aborted)
	h := New([]config.GitProvider{{Name: "p", Host: "h.test", DisplayName: "Host"}}, "https://landing.test", anonymous(), cleanEndOnCancel{}, slog.New(slog.NewTextHandler(&logs, nil)))
	h.idle = 200 * time.Millisecond
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	req, _ := http.NewRequest("POST", srv.URL+"/h.test/o/r/git-receive-pack", strings.NewReader("0000"))
	req.Header.Set(gitapi.InstanceHeader, "i")
	req.Header.Set("Authorization", "Bearer t")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("client error: %v", err)
	}
	_, err = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err == nil {
		t.Error("the client must see the cut")
	}
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(logs.String(), "result=aborted") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if l := logs.String(); !strings.Contains(l, "result=aborted") {
		t.Errorf("no log line for the cut push: %q", l)
	}
	if got := testutil.ToFloat64(aborted) - before; got != 1 {
		t.Errorf("aborted counter rose by %v, want 1", got)
	}
}

// An informational answer of the provider does not carry its headers to the client.
func TestInformationalAnswerIsDropped(t *testing.T) {
	srv := idleRig(t, time.Minute, 0, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "a=b")
		w.Header().Set("Link", "<https://evil.test/>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Set-Cookie")
		w.Header().Del("Link")
		w.WriteHeader(200)
	})
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, _ = c.Write([]byte("GET /h.test/o/r/info/refs?service=git-upload-pack HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer t\r\n" + gitapi.InstanceHeader + ": i\r\nConnection: close\r\n\r\n"))
	b, _ := io.ReadAll(c)
	if s := string(b); strings.Contains(s, "103") || strings.Contains(s, "Set-Cookie") || strings.Contains(s, "Link") || !strings.HasPrefix(s, "HTTP/1.1 200") {
		t.Errorf("raw answer: %q", s)
	}
}

// After a 1xx of the provider the final answer to a request with a body still says Connection: close, and the
// client connection is not reused.
func TestInformationalAnswerKeepsConnectionClose(t *testing.T) {
	srv := idleRig(t, time.Minute, 0, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusEarlyHints)
		_, _ = w.Write([]byte("0000"))
	})
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, _ = c.Write([]byte("POST /h.test/o/r/git-upload-pack HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\nAuthorization: Bearer t\r\n" + gitapi.InstanceHeader + ": i\r\n\r\n0000"))
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(c) // returns only when the server closes the connection
	if err != nil {
		t.Fatalf("the connection stays open: %v", err)
	}
	if s := string(b); strings.Contains(s, "103") || !strings.Contains(s, "Connection: close") || !strings.HasPrefix(s, "HTTP/1.1 200") {
		t.Errorf("raw answer: %q", s)
	}
}
