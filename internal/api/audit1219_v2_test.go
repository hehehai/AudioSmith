package api

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func rawWSDial(t *testing.T, addr, path string, headers map[string]string) (*http.Response, net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	var b strings.Builder
	b.WriteString("GET " + path + " HTTP/1.1\r\n")
	b.WriteString("Host: " + addr + "\r\n")
	b.WriteString("Upgrade: websocket\r\n")
	b.WriteString("Connection: Upgrade\r\n")
	b.WriteString("Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n")
	b.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, v := range headers {
		b.WriteString(k + ": " + v + "\r\n")
	}
	b.WriteString("\r\n")
	if _, err := c.Write([]byte(b.String())); err != nil {
		c.Close()
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		t.Fatal(err)
	}
	return resp, c, br
}

func TestWSTTSConnectionCapAndLANIsolation(t *testing.T) {
	f := newFake(t)
	s, loop := f.server()
	s.wsMu.Lock()
	s.wsMaxConns = 4
	s.wsMaxLAN = 2
	s.wsMu.Unlock()

	share, err := s.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.StopLAN)
	lanSrv := httptest.NewServer(s.LANHandler(share.Port))
	t.Cleanup(lanSrv.Close)
	lanAddr := strings.TrimPrefix(lanSrv.URL, "http://")
	loopAddr := strings.TrimPrefix(loop.URL, "http://")
	lanHdr := map[string]string{HeaderPIN: share.PIN}

	// Open 2 LAN PIN WebSocket connections (fills LAN cap = 2).
	r1, c1, _ := rawWSDial(t, lanAddr, "/ws/tts", lanHdr)
	if r1.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("LAN ws #1 status = %d, want 101", r1.StatusCode)
	}
	defer c1.Close()

	r2, c2, _ := rawWSDial(t, lanAddr, "/ws/tts", lanHdr)
	if r2.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("LAN ws #2 status = %d, want 101", r2.StatusCode)
	}
	defer c2.Close()

	// 3rd LAN PIN connection gets 429 Too Many Requests with Retry-After.
	r3, c3, _ := rawWSDial(t, lanAddr, "/ws/tts", lanHdr)
	c3.Close()
	if r3.StatusCode != http.StatusTooManyRequests || r3.Header.Get("Retry-After") == "" {
		t.Fatalf("LAN ws #3 status=%d retry-after=%q, want 429", r3.StatusCode, r3.Header.Get("Retry-After"))
	}

	// Loopback connections still succeed up to global cap (2 LAN + 2 local = 4).
	rl1, cl1, _ := rawWSDial(t, loopAddr, "/ws/tts", nil)
	if rl1.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("loopback ws #1 status = %d, want 101", rl1.StatusCode)
	}
	defer cl1.Close()

	rl2, cl2, _ := rawWSDial(t, loopAddr, "/ws/tts", nil)
	if rl2.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("loopback ws #2 status = %d, want 101", rl2.StatusCode)
	}
	defer cl2.Close()

	// 5th total connection (3rd loopback) hits global cap -> 429.
	rl3, cl3, _ := rawWSDial(t, loopAddr, "/ws/tts", nil)
	cl3.Close()
	if rl3.StatusCode != http.StatusTooManyRequests || rl3.Header.Get("Retry-After") == "" {
		t.Fatalf("loopback ws #3 status=%d retry-after=%q, want 429", rl3.StatusCode, rl3.Header.Get("Retry-After"))
	}

	// Closing one LAN connection releases its slot cleanly.
	c1.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.wsMu.Lock()
		n := len(s.wsActive)
		s.wsMu.Unlock()
		if n < 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r4, c4, _ := rawWSDial(t, lanAddr, "/ws/tts", lanHdr)
	defer c4.Close()
	if r4.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("LAN ws after close status = %d, want 101", r4.StatusCode)
	}
}
