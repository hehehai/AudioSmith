package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/llm"
	"github.com/hehehai/AudioSmith/internal/oplog"
)

// BenchmarkEmptyStartup measures a new SQLite library through Home's first
// Tester frame, not a native window. Use a new process per sample but reuse
// the same preseeded MyGo native library cache (copying the dylib each time
// can dominate startup on macOS). For example, run from the repo root:
//
//	go test -c -o /tmp/app.test ./app
//	/usr/bin/time -lp /tmp/app.test -test.run='^$' -test.bench='^BenchmarkEmptyStartup$' -test.benchtime=1x
//
// The benchmark excludes package init and teardown; time includes both.
func BenchmarkEmptyStartup(b *testing.B) {
	// No real model directory, credentials, Ollama probe or engine.
	b.Setenv("ACTNOW_FAMILY_DIR", b.TempDir())
	tok, secrets, hf, url := twilioTokenStore, llmSecrets, hubToken, ollamaURL
	b.Cleanup(func() { twilioTokenStore, llmSecrets, hubToken, ollamaURL = tok, secrets, hf, url })
	twilioTokenStore, llmSecrets = &memSecret{}, llm.StaticSecrets{}
	hubToken = func(func() (string, error)) string { return "" }
	ollamaURL = ":" // http.NewRequest fails before any I/O
	b.Cleanup(oplog.SetSink(nil))

	var open, setup, frame time.Duration
	b.ReportAllocs()
	b.StopTimer()
	b.ResetTimer()
	for range b.N {
		dir := b.TempDir()
		cache := filepath.Join(dir, "cache")
		b.StartTimer()
		t0 := time.Now()
		lib, err := openLibrary(dir, cache)
		if err != nil {
			b.Fatal(err)
		}
		t1 := time.Now()
		a := newApp(nil, lib)
		t2 := time.Now()
		tt := ui.NewTester(a.view, 1100, 720)
		t3 := time.Now()
		b.StopTimer()
		open += t1.Sub(t0)
		setup += t2.Sub(t1)
		frame += t3.Sub(t2)
		a.stopOpLog()
		a.logs.Close()
		lib.close()
		if a.router.Path() != "/home" || !tt.HasText("What would you like to create?") {
			b.Fatal("expected Home on the first frame")
		}
	}
	b.ReportMetric(float64(open)/float64(b.N), "open-ns/op")
	b.ReportMetric(float64(setup)/float64(b.N), "newApp-ns/op")
	b.ReportMetric(float64(frame)/float64(b.N), "frame-ns/op")
}
