package voicevox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestVoicevoxClientHardening(t *testing.T) {
	if localHTTP.CheckRedirect == nil {
		t.Fatal("localHTTP.CheckRedirect must be set")
	}
	if tr, ok := localHTTP.Transport.(*http.Transport); !ok || tr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("localHTTP.Transport.ResponseHeaderTimeout must be > 0, got %+v", localHTTP.Transport)
	}

	// 1. Non-loopback URL rejected by default; non-http(s) scheme always rejected.
	if _, err := (Client{Base: "http://192.168.1.10:50021"}).Version(context.Background()); !errors.Is(err, ErrRemoteURLNotAllowed) {
		t.Fatalf("remote base err = %v, want ErrRemoteURLNotAllowed", err)
	}
	if _, err := (Client{Base: "file:///etc/passwd", AllowRemote: true}).Version(context.Background()); err == nil {
		t.Fatal("file:// URL should be rejected")
	}
	if u, err := ValidateURL("http://192.168.1.10:50021/", true); err != nil || u != "http://192.168.1.10:50021" {
		t.Fatalf("ValidateURL(remote, allow=true) = (%q, %v)", u, err)
	}

	// 2. 302 redirect must NOT be followed.
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`"0.26.2"`))
	}))
	defer target.Close()

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/version", http.StatusFound)
	}))
	defer redir.Close()

	_, err := (Client{Base: redir.URL}).Version(context.Background())
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusFound {
		t.Fatalf("Version on redirect = %v, want HTTPError 302", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("redirect target was hit %d times, want 0", hits.Load())
	}
}
