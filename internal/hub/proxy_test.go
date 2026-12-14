package hub

// The proxy modes and NewHTTPClient.

import (
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"
)

// System proxy parsing and the scutil fixture live with their implementation
// in actnowkit/hfhub (TestSystemProxy). Check the app's modes with a fresh
// net/http environment cache, independent of the developer's proxy settings.
func TestProxyModes(t *testing.T) {
	if os.Getenv("AUDIOSMITH_TEST_PROXY") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestProxyModes$")
		cmd.Env = append(os.Environ(), "AUDIOSMITH_TEST_PROXY=1", "HTTPS_PROXY=http://127.0.0.1:7898", "https_proxy=", "NO_PROXY=", "no_proxy=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("proxy modes: %v\n%s", err, out)
		}
		return
	}
	req, _ := http.NewRequest("GET", "https://huggingface.co/api", nil)
	check := func(mode, want string) {
		t.Helper()
		got, err := ProxyFunc(mode)(req)
		s := ""
		if got != nil {
			s = got.String()
		}
		if err != nil || s != want {
			t.Errorf("mode %q: %q %v, want %q", mode, s, err, want)
		}
	}
	check("", "http://127.0.0.1:7898")
	check("direct", "")
	check("socks5://10.0.0.2:1080", "socks5://10.0.0.2:1080")
	check("10.0.0.2:3128", "http://10.0.0.2:3128")
	local, _ := http.NewRequest("GET", "http://127.0.0.1:8080/api", nil)
	if got, _ := ProxyFunc("http://10.0.0.2:3128")(local); got != nil {
		t.Error("loopback through a proxy")
	}
	if DescribeProxy("") != "http://127.0.0.1:7898" || DescribeProxy("direct") != "" {
		t.Error(DescribeProxy(""))
	}
}

// NewHTTPClient follows the proxy mode, and 0 leaves response headers unbounded.
func TestNewHTTPClient(t *testing.T) {
	if desc := DescribeProxy("http://user:secret@127.0.0.1:9"); desc != "http://user:xxxxx@127.0.0.1:9" {
		t.Error("proxy description did not redact the password")
	}
	c := NewHTTPClient("http://127.0.0.1:9", 0)
	tr := c.Transport.(*http.Transport)
	if tr.ResponseHeaderTimeout != 0 || tr.IdleConnTimeout != 90*time.Second || !tr.ForceAttemptHTTP2 || c.CheckRedirect != nil {
		t.Error("unexpected HTTP defaults")
	}
	req, _ := http.NewRequest("GET", "https://api.openai.com/v1/models", nil)
	if u, _ := tr.Proxy(req); u == nil || u.Host != "127.0.0.1:9" {
		t.Errorf("proxy %v", u)
	}
	local, _ := http.NewRequest("GET", "http://localhost:11434/api/tags", nil)
	if u, _ := ProxyFunc("http://127.0.0.1:9")(local); u != nil {
		t.Errorf("loopback proxied via %v", u)
	}
}
