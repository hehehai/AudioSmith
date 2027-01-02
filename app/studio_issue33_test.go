package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/text/markup"
	"github.com/hehehai/AudioSmith/internal/text/plan"
)

func makeIssue33Warnings(n int) []core.TakeNotice {
	out := make([]core.TakeNotice, 0, n)
	for i := 0; i < n; i++ {
		switch i % 3 {
		case 0:
			out = append(out, core.TakeNotice{
				Code:     services.NoticeChunkShort,
				Severity: "warning",
				Chunk:    i + 1,
				Start:    float64(i)*0.5 + 0.2,
				End:      float64(i)*0.5 + 0.4,
				Value:    0.2,
				Params:   map[string]string{"expected": "2.4"},
			})
		case 1:
			out = append(out, core.TakeNotice{
				Code:     markup.CodeUnknownTag,
				Severity: "warning",
				Params:   map[string]string{"tag": fmt.Sprintf("[unknown_%d]", i+1)},
			})
		default:
			out = append(out, core.TakeNotice{
				Code:     plan.CodeNonVerbalRemoved,
				Severity: "warning",
				Params:   map[string]string{"tag": fmt.Sprintf("[sigh_%d]", i+1)},
			})
		}
	}
	return out
}

func makeIssue33QCIssues(n int) []core.TakeNotice {
	out := make([]core.TakeNotice, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, core.TakeNotice{
			Code:     "qc.clipping",
			Severity: "warning",
			Start:    float64(i)*0.3 + 0.1,
			End:      float64(i)*0.3 + 0.15,
			Value:    float64(3 + i%7),
		})
	}
	return out
}

func makeIssue33LongError(lines int) string {
	var b strings.Builder
	for i := 1; i <= lines; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "engine failure line %02d: failed to synthesize chunk %d due to detailed traceback frame", i, i)
	}
	return b.String()
}

// findStudioScrollRects returns the bounding boxes of the primary Studio
// composer scroll view and footer scroll view from the accessibility tree.
func findStudioScrollRects(tt *ui.Tester, scriptRect, genRect ui.Rect) (composerScroll, footScroll ui.Rect, ok bool) {
	var scrolls []ui.Rect
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleScroll && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			scrolls = append(scrolls, acc.Bounds)
		}
	}
	// Composer scroll contains the Script editor horizontally and starts near it.
	for _, r := range scrolls {
		if r.X <= scriptRect.X+1 && r.X+r.W >= scriptRect.X+scriptRect.W-1 &&
			r.Y <= scriptRect.Y+1 && r.Y+r.H >= scriptRect.Y+10 {
			if composerScroll.H == 0 || r.W > composerScroll.W {
				composerScroll = r
			}
		}
	}
	// Footer scroll is in the same column, below composer scroll and above Generate.
	for _, r := range scrolls {
		if r.X >= composerScroll.X-2 && r.X+r.W <= composerScroll.X+composerScroll.W+2 &&
			r.Y >= composerScroll.Y+composerScroll.H-1 && r.Y+r.H <= genRect.Y+1 {
			if r.H > footScroll.H {
				footScroll = r
			}
		}
	}
	return composerScroll, footScroll, composerScroll.H > 0 && footScroll.H > 0
}

func assertStudioLayoutInvariants(t *testing.T, a *app, tt *ui.Tester, winW, winH float32, label string) (scriptRect, genRect, compScroll, footScroll ui.Rect) {
	t.Helper()
	tt.Resize(winW, winH)
	tt.Frame()
	tt.Frame()
	tt.Frame()

	var ok bool
	scriptRect, ok = tt.Find("Script")
	if !ok {
		t.Fatalf("%s: Script editor not found", label)
	}
	genRect, ok = tt.Find("Generate")
	if !ok {
		t.Fatalf("%s: Generate button not found", label)
	}

	// Find composer-scroll and script-foot-scroll directly from the rendered layout tree.
	compScroll, footScroll, ok = findStudioScrollRects(tt, scriptRect, genRect)
	if !ok {
		t.Fatalf("%s: expected composer-scroll and script-foot-scroll in access tree (script=%+v gen=%+v)", label, scriptRect, genRect)
	}

	// Visible viewport of composer-scroll and actual rendered Script editor must both be >= 72px.
	if compScroll.H < 72 {
		t.Fatalf("%s: composer-scroll rect height = %.1f, want >= 72 (script=%+v foot=%+v gen=%+v)", label, compScroll.H, scriptRect, footScroll, genRect)
	}
	if scriptRect.H < 72 {
		t.Fatalf("%s: Script editor height = %.1f, want >= 72", label, scriptRect.H)
	}
	if scriptRect.Y < 0 || scriptRect.Y+72 > winH {
		t.Fatalf("%s: Script editor out of window bounds: rect=%+v win=%.0fx%.0f", label, scriptRect, winW, winH)
	}

	// Generate button must be fully inside the window.
	if genRect.H <= 0 || genRect.Y < 0 || genRect.Y+genRect.H > winH+0.5 {
		t.Fatalf("%s: Generate button clipped/offscreen: rect=%+v win=%.0fx%.0f", label, genRect, winW, winH)
	}

	// Verify zero overlap between composer-scroll, footer scroll, and Generate bar.
	if compScroll.Y+compScroll.H > footScroll.Y+0.5 {
		t.Fatalf("%s: composer-scroll overlaps footer scroll: compBottom=%.1f footTop=%.1f", label, compScroll.Y+compScroll.H, footScroll.Y)
	}
	if footScroll.Y+footScroll.H > genRect.Y+0.5 {
		t.Fatalf("%s: footer scroll overlaps Generate button: footBottom=%.1f genTop=%.1f", label, footScroll.Y+footScroll.H, genRect.Y)
	}
	return scriptRect, genRect, compScroll, footScroll
}

// TestIssue33PersistedMassiveWarningsKeepStudioUsable simulates the real
// Issue #33 restart loop: a persisted take with 60 render warnings reloads on
// startup as a.lastClip(). Across standard, short, and 1.25x scaled windows,
// the Script editor and Generate button must remain visible and usable.
func TestIssue33PersistedMassiveWarningsKeepStudioUsable(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	dir := t.TempDir()
	a1, _, tt1 := newTestAppIn(t, dir)
	tk := core.Take{
		ID:           "T-WARN60",
		CreatedAt:    time.Now(),
		Text:         "A long script that produced many render warnings.",
		Model:        kokoro,
		Voice:        "af_heart",
		SampleRate:   24000,
		AudioSeconds: 35.0,
		GenSeconds:   2.4,
		Render: &core.TakeRender{
			Bits:     16,
			Channels: 1,
			Bytes:    1680044,
			Warnings: makeIssue33Warnings(60),
		},
	}
	addTake(t, a1, tk, 1.0)
	a1.text = "Hello after restart with sixty warnings."
	a1.bump()
	tt1.Frame()
	if err := a1.lib.svc.Drafts.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	a1.lib.close()

	// Reopen in the same directory to simulate app restart restoring the latest take.
	a, eng, tt := newTestAppIn(t, dir)
	tt.Frame()
	if cl := a.lastClip(); cl == nil || cl.ID != "T-WARN60" || cl.Render == nil || len(cl.Render.Warnings) != 60 {
		t.Fatalf("restored latest take mismatch: %+v", cl)
	}

	viewports := []struct {
		name  string
		w, h  float32
		scale float64
	}{
		{"1100x720@1.0x", 1100, 720, 1.0},
		{"900x560@1.0x", 900, 560, 1.0},
		{"1100x720@1.25x", 1100, 720, 1.25},
		{"900x560@1.25x", 900, 560, 1.25},
	}
	for _, vp := range viewports {
		t.Run(vp.name, func(t *testing.T) {
			a.updateSettings(func(st *settings.Settings) { st.Appearance.Scale = vp.scale })
			a.bump()
			assertStudioLayoutInvariants(t, a, tt, vp.w, vp.h, vp.name)

			if !tt.HasText("Latest take") {
				t.Fatalf("%s: Latest take missing from view", vp.name)
			}
			// Warnings must be present and vertically scrollable in their bounded list.
			firstWarn := "Chunk 1 is 0.2 s long where its text needs about 2.4 s: words may be missing."
			if !strings.Contains(strings.Join(tt.Texts(), "\n"), firstWarn) {
				t.Fatalf("%s: first warning missing from view", vp.name)
			}
			ws := a.scrollStates["studio-warn-scroll"]
			if ws == nil || ws.MaxY() <= 0 {
				t.Fatalf("%s: expected studio-warn-scroll to overflow vertically, state=%+v", vp.name, ws)
			}
		})
	}

	// Reset to 1.0x and verify interactive actions still work: clicking a warning seeks,
	// and clicking Generate dispatches a render job.
	a.updateSettings(func(st *settings.Settings) { st.Appearance.Scale = 1.0 })
	a.bump()
	assertStudioLayoutInvariants(t, a, tt, 1100, 720, "interactive")

	firstWarn := "Chunk 1 is 0.2 s long where its text needs about 2.4 s: words may be missing."
	if err := tt.Click(firstWarn); err != nil {
		t.Fatalf("clicking first warning failed: %v", err)
	}
	if a.pl.Current() != "T-WARN60" {
		t.Fatalf("clicking warning did not start playback of take: playing=%q", a.pl.Current())
	}

	sentBefore := len(eng.sent)
	if err := tt.Click("Generate"); err != nil {
		t.Fatalf("clicking Generate failed: %v", err)
	}
	tt.Frame()
	if len(eng.sent) <= sentBefore {
		t.Fatalf("Generate click did not dispatch synthesis job (sent=%d)", len(eng.sent))
	}
}

// TestIssue33CombinedWarningsQCAndLongError verifies the worst-case combination:
// 60 render warnings + 40 expanded Check audio QC issues + a 50-line jobError
// all present simultaneously across multiple window sizes and scales.
func TestIssue33CombinedWarningsQCAndLongError(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, eng, tt := newTestApp(t)
	tk := core.Take{
		ID:           "T-EXTREME",
		CreatedAt:    time.Now(),
		Text:         "Extreme warnings and QC issues take.",
		Model:        kokoro,
		Voice:        "af_heart",
		SampleRate:   24000,
		AudioSeconds: 20.0,
		GenSeconds:   1.5,
		Render: &core.TakeRender{
			Bits:     16,
			Channels: 1,
			Bytes:    960044,
			Warnings: makeIssue33Warnings(60),
			QCDone:   true,
			Issues:   makeIssue33QCIssues(40),
		},
	}
	addTake(t, a, tk, 1.0)
	a.lastClipID = tk.ID
	a.checkOpen[tk.ID] = true
	a.jobError = makeIssue33LongError(50)
	a.text = "Script must remain editable even under extreme error flood."
	a.bump()
	tt.Frame()

	viewports := []struct {
		name  string
		w, h  float32
		scale float64
	}{
		{"1100x720@1.0x", 1100, 720, 1.0},
		{"900x560@1.0x", 900, 560, 1.0},
		{"1100x720@1.25x", 1100, 720, 1.25},
		{"900x560@1.25x", 900, 560, 1.25},
	}
	for _, vp := range viewports {
		t.Run(vp.name, func(t *testing.T) {
			a.updateSettings(func(st *settings.Settings) { st.Appearance.Scale = vp.scale })
			a.bump()
			assertStudioLayoutInvariants(t, a, tt, vp.w, vp.h, vp.name)

			// Verify primary footer scroll and both in-card notice lists overflow vertically.
			for _, key := range []string{"script-foot-scroll", "studio-warn-scroll", "studio-qc-scroll"} {
				st := a.scrollStates[key]
				if st == nil || st.MaxY() <= 0 {
					t.Fatalf("%s: expected scroll state %q to have MaxY > 0, got %+v", vp.name, key, st)
				}
			}
			// Scroll footer to the bottom so jobProblem (below the tall take card) is revealed and laid out.
			footSt := a.scrollStates["script-foot-scroll"]
			footSt.ScrollTo(0, footSt.MaxY())
			tt.Frame()
			tt.Frame()
			if errSt := a.scrollStates["job-error-scroll"]; errSt == nil || errSt.MaxY() <= 0 {
				t.Fatalf("%s: expected job-error-scroll to overflow vertically when scrolled into view, got %+v", vp.name, errSt)
			}
			// Scroll back to top so subsequent checks start cleanly.
			footSt.ScrollTo(0, 0)
			tt.Frame()

			// Verify the error text and QC header are present in the view.
			all := strings.Join(tt.Texts(), "\n")
			if !strings.Contains(all, "engine failure line 01:") {
				t.Fatalf("%s: jobError text missing from view", vp.name)
			}
			if !strings.Contains(all, "Check audio found 40 things to look at:") {
				t.Fatalf("%s: QC summary missing from view", vp.name)
			}
		})
	}

	// Verify Generate is still clickable directly under extreme overflow.
	a.updateSettings(func(st *settings.Settings) { st.Appearance.Scale = 1.0 })
	a.bump()
	assertStudioLayoutInvariants(t, a, tt, 900, 560, "click-under-flood")
	sentBefore := len(eng.sent)
	if err := tt.Click("Generate"); err != nil {
		t.Fatalf("clicking Generate under extreme flood failed: %v", err)
	}
	tt.Frame()
	if len(eng.sent) <= sentBefore {
		t.Fatalf("Generate click did not dispatch job under extreme flood")
	}
}

// TestIssue33StandaloneLongJobErrorAndDismiss verifies that a standalone
// 50-line jobError (without any previous take) stays bounded inside
// job-error-scroll, keeps Script and Generate visible, and can be dismissed.
func TestIssue33StandaloneLongJobErrorAndDismiss(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	a.text = "Hello world."
	a.jobError = makeIssue33LongError(50)
	a.bump()

	_, _, _, footScroll := assertStudioLayoutInvariants(t, a, tt, 900, 560, "long-error-only")
	if errSt := a.scrollStates["job-error-scroll"]; errSt == nil || errSt.MaxY() <= 0 {
		t.Fatalf("expected job-error-scroll to overflow vertically, got %+v", errSt)
	}
	// Standalone job-error-scroll is capped at 96px (+ bottom padding sp3=12px),
	// so the footer scroll stays compact and never eats the whole window.
	if footScroll.H > 130 {
		t.Fatalf("standalone jobError footer scroll height = %.1f, want <= 130", footScroll.H)
	}
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatalf("clicking Dismiss on jobProblem failed: %v", err)
	}
	tt.Frame()
	if a.jobError != "" {
		t.Fatalf("expected Dismiss to clear jobError, still got %q", a.jobError)
	}
}

// TestIssue33NormalLayoutRemainsCompact verifies that when there are 0 or 1
// warnings, the Studio footer hugs its content tightly with zero unnecessary
// scroll overflow or whitespace bloat.
func TestIssue33NormalLayoutRemainsCompact(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	tt.Resize(1100, 720)
	a.text = "A concise normal script."
	a.bump()
	tt.Frame()
	tt.Frame()
	tt.Frame()

	// Empty footer (no take, no error, no readiness blocker): composer gets the vast majority of height.
	scriptRect, ok := tt.Find("Script")
	if !ok {
		t.Fatal("empty footer: Script not found")
	}
	genRect, ok := tt.Find("Generate")
	if !ok {
		t.Fatal("empty footer: Generate not found")
	}
	compScroll, _, _ := findStudioScrollRects(tt, scriptRect, genRect)
	if compScroll.H < 480 {
		t.Fatalf("empty footer composer height = %.1f, want >= 480 (no blank bloat; script=%+v gen=%+v)", compScroll.H, scriptRect, genRect)
	}
	if st := a.scrollStates["script-foot-scroll"]; st != nil && st.MaxY() > 0 {
		t.Fatalf("empty footer should not overflow: MaxY=%.1f", st.MaxY())
	}

	// Single take with 0 warnings: footer hugs content without scrolling.
	tk0 := core.Take{
		ID:           "T-CLEAN",
		CreatedAt:    time.Now(),
		Text:         "Clean take.",
		Model:        kokoro,
		Voice:        "af_heart",
		SampleRate:   24000,
		AudioSeconds: 2.0,
		Render:       &core.TakeRender{Bits: 16, Channels: 1, Bytes: 96044},
	}
	addTake(t, a, tk0, 0.5)
	a.lastClipID = tk0.ID
	a.bump()
	_, _, compClean, _ := assertStudioLayoutInvariants(t, a, tt, 1100, 720, "clean-take")
	if st := a.scrollStates["script-foot-scroll"]; st != nil && st.MaxY() > 0 {
		t.Fatalf("clean take footer should not scroll: MaxY=%.1f", st.MaxY())
	}
	if compClean.H < 340 {
		t.Fatalf("clean take composer height = %.1f, want >= 340", compClean.H)
	}

	// Single take with 1 warning: both footer and warning list fit naturally without scrolling.
	tk1 := tk0
	tk1.ID = "T-ONEWARN"
	tk1.Render = &core.TakeRender{
		Bits:     16,
		Channels: 1,
		Bytes:    96044,
		Warnings: makeIssue33Warnings(1),
	}
	addTake(t, a, tk1, 0.5)
	a.lastClipID = tk1.ID
	a.bump()
	_, _, compOneWarn, _ := assertStudioLayoutInvariants(t, a, tt, 1100, 720, "one-warning-take")
	if st := a.scrollStates["script-foot-scroll"]; st != nil && st.MaxY() > 0 {
		t.Fatalf("one-warning take footer should not scroll: MaxY=%.1f", st.MaxY())
	}
	if st := a.scrollStates["studio-warn-scroll"]; st != nil && st.MaxY() > 0 {
		t.Fatalf("one-warning list should not scroll: MaxY=%.1f", st.MaxY())
	}
	if compOneWarn.H < 300 {
		t.Fatalf("one-warning take composer height = %.1f, want >= 300", compOneWarn.H)
	}
}
