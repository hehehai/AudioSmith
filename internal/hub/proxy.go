package hub

import (
	"net/http"
	"net/url"
	"time"

	"github.com/hehehai/actnowkit/hfhub"
)

// ProxyDirect bypasses both environment and system proxies.
const ProxyDirect = hfhub.ProxyDirect

// ProxyFunc uses the same rule for downloads, LLMs and translation:
// environment then system (""), ProxyDirect or a proxy URL. Never proxies
// loopback requests.
func ProxyFunc(mode string) func(*http.Request) (*url.URL, error) {
	return hfhub.ProxyFunc(mode)
}

// NewHTTPClient sets dial and TLS timeouts. A zero responseHeader leaves
// the wait for headers unbounded (for streaming answers).
func NewHTTPClient(mode string, responseHeader time.Duration) *http.Client {
	c := hfhub.NewHTTPClient(mode, responseHeader)
	// Clients are made per use in places; don't wait for the server to
	// close their idle connections (#101 L10).
	c.Transport.(*http.Transport).IdleConnTimeout = 90 * time.Second
	return c
}

// DescribeProxy reports the redacted proxy used for huggingface.co. It
// may run scutil: not from a build pass.
func DescribeProxy(mode string) string { return hfhub.DescribeProxy(mode) }
