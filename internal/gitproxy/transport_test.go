package gitproxy

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// github.com closes a TLS connection that names no protocol, so the transport must offer http/1.1 and nothing else.
func TestTransportOffersHTTP1ByName(t *testing.T) {
	var offered []string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		offered = slices.Clone(h.SupportedProtos)
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())

	resp, err := (&http.Client{Transport: Transport(pool)}).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !slices.Equal(offered, []string{"http/1.1"}) {
		t.Errorf("offered protocols %v, want [http/1.1]", offered)
	}
	if resp.ProtoMajor != 1 {
		t.Errorf("answer over %s, want HTTP/1.1", resp.Proto)
	}
}
