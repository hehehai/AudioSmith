package dub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYtDlpProxyViaEnvAndStdoutCap(t *testing.T) {
	dir := t.TempDir()

	// 1. Proxy with credentials is passed via env vars, NOT in argv.
	stub := filepath.Join(dir, "fake-ytdlp")
	script := `#!/bin/sh
printf 'ARGV:%s\n' "$*"
printf 'HTTP_PROXY=%s\n' "$HTTP_PROXY"
printf 'HTTPS_PROXY=%s\n' "$HTTPS_PROXY"
printf 'ALL_PROXY=%s\n' "$ALL_PROXY"
`
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	secretProxy := "http://alice:supersecret@127.0.0.1:7890"
	y := YtDlp{Path: stub, Proxy: secretProxy}
	args := y.base()
	out, err := y.run(context.Background(), args, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := string(out)
	if strings.Contains(got, "--proxy") || strings.Contains(strings.Split(got, "\n")[0], "supersecret") {
		t.Fatalf("proxy credentials leaked into argv: %s", got)
	}
	for _, want := range []string{
		"HTTP_PROXY=" + secretProxy,
		"HTTPS_PROXY=" + secretProxy,
		"ALL_PROXY=" + secretProxy,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in env output:\n%s", want, got)
		}
	}

	// 2. Oversized stdout is capped and returns an error instead of unbounded memory growth.
	savedCap := maxYtDlpStdout
	maxYtDlpStdout = 16 << 10 // 16 KiB for fast, low-memory test
	t.Cleanup(func() { maxYtDlpStdout = savedCap })

	spamStub := filepath.Join(dir, "spam-ytdlp")
	spamScript := `#!/bin/sh
dd if=/dev/zero bs=1024 count=64 2>/dev/null | tr '\0' 'X'
printf '\n'
`
	if err := os.WriteFile(spamStub, []byte(spamScript), 0o700); err != nil {
		t.Fatal(err)
	}
	ySpam := YtDlp{Path: spamStub}
	if _, err := ySpam.run(context.Background(), nil, nil); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized stdout err = %v, want size limit error", err)
	}
}
