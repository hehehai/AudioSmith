package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/dub/dubtest"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
	"github.com/hehehai/AudioSmith/internal/telephony"
	tt "github.com/hehehai/AudioSmith/internal/telephony/telephonytest"
	"github.com/hehehai/AudioSmith/internal/translate"
)

func TestAlignRunChecksReady(t *testing.T) {
	var called atomic.Int32
	svc := NewAlign(AlignConfig{
		Aligner: DefaultAlignerRepo,
		ModelPath: func(_ context.Context, repo string) (string, error) {
			return "", fmt.Errorf("%s: %w", repo, core.ErrNotDownloaded)
		},
		Engine: func(string) jobs.Executor {
			return jobs.ExecutorFunc(func(context.Context, jobs.Job, func(jobs.Progress), func(json.RawMessage)) (json.RawMessage, error) {
				called.Add(1)
				return nil, nil
			})
		},
	})
	wavPath := filepath.Join(t.TempDir(), "clip.wav")
	writeMusicToneWAV(t, wavPath, 16000, 0.5)
	_, err := svc.Run(context.Background(), AlignRequest{Audio: wavPath, Text: "Hello world"}, nil)
	if !errors.Is(err, core.ErrNotDownloaded) {
		t.Fatalf("Align.Run missing model err = %v, want ErrNotDownloaded", err)
	}
	if called.Load() != 0 {
		t.Fatalf("engine called %d times despite missing model", called.Load())
	}
}

func TestMusicAlignSerializedOnLaneGPUAndReleasesGenSlot(t *testing.T) {
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	bus := core.NewBus()
	sched := jobs.New(jobs.Options{
		Store:      jobs.NewMemStore(),
		Publish:    func(u jobs.Updated) { bus.Publish(u) },
		RetryDelay: func(int) time.Duration { return time.Millisecond },
	})

	var inFlightGPU atomic.Int32
	var maxGPU atomic.Int32
	trackGPU := func() func() {
		cur := inFlightGPU.Add(1)
		for {
			prev := maxGPU.Load()
			if cur <= prev || maxGPU.CompareAndSwap(prev, cur) {
				break
			}
		}
		return func() { inFlightGPU.Add(-1) }
	}

	gpuStarted := make(chan struct{})
	releaseGPU := make(chan struct{})
	sched.Register("test.gpu_hold", jobs.ExecutorFunc(func(ctx context.Context, _ jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		defer trackGPU()()
		close(gpuStarted)
		select {
		case <-releaseGPU:
			return json.RawMessage(`{}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))

	var alignCalls atomic.Int32
	var lastText atomic.Value
	baseAlign := makeFakeAlignExecutor(&alignCalls, &lastText, nil)
	wrappedAlign := jobs.ExecutorFunc(func(ctx context.Context, j jobs.Job, rep func(jobs.Progress), ch func(json.RawMessage)) (json.RawMessage, error) {
		defer trackGPU()()
		if j.Spec.Lane != jobs.LaneGPU {
			return nil, fmt.Errorf("expected LaneGPU, got %s", j.Spec.Lane)
		}
		time.Sleep(15 * time.Millisecond)
		return baseAlign.Run(ctx, j, rep, ch)
	})

	runner := &fakeMusicRunner{fn: func(_ context.Context, req music.Request, _ func(music.Progress)) (music.Result, error) {
		writeMusicToneWAV(t, req.OutPath, 48000, 1.0)
		return music.Result{OutPath: req.OutPath, Duration: 1.0, SampleRate: 48000, Channels: 2, GenSeconds: 0.1}, nil
	}}

	svc := New(Config{
		Store: st, Bus: bus, Scheduler: sched, CacheDir: filepath.Join(dir, "cache"),
		Engine: func(m string) jobs.Executor {
			if m == proto.MethodSTTAlign {
				return wrappedAlign
			}
			return nil
		},
		Aligner:   DefaultAlignerRepo,
		ModelPath: func(_ context.Context, m string) (string, error) { return "/models/" + m, nil },
		MusicModels: func(context.Context) ([]MusicModelInfo, error) {
			return []MusicModelInfo{{ID: "ace-step-1.5-turbo-gguf", Name: "ACE-Step", Repo: "ace/repo", Downloaded: true, Snapshot: "/m/ace", Recommended: true}}, nil
		},
		MusicRunner: func(MusicModelInfo) music.Runner { return runner },
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sched.Close(); svc.Close(ctx); st.Close() })

	// Occupy LaneGPU before starting music generation with AlignWords=true.
	if _, err := sched.Submit(ctx, jobs.Spec{Kind: "test.gpu_hold", Lane: jobs.LaneGPU, Priority: jobs.PriorityInteractive}); err != nil {
		t.Fatal(err)
	}
	<-gpuStarted

	createdCh := make(chan core.Take, 1)
	unsub := core.On(bus, func(ev core.TakeCreated) {
		select {
		case createdCh <- ev.Take:
		default:
		}
	})
	defer unsub()

	type resPair struct {
		tk  core.Take
		err error
	}
	done := make(chan resPair, 1)
	go func() {
		tk, err := svc.Music.Generate(ctx, MusicRequest{
			Prompt: "synth pop", Lyrics: "[Verse]\nStars shine bright", Language: "en", AlignWords: true,
		})
		done <- resPair{tk, err}
	}()

	// Wait until the music take is saved (genSlot should now be released while alignment waits on LaneGPU).
	tkCreated := <-createdCh

	// Concurrently star the take while alignment is waiting on LaneGPU, verifying rmw lock preserves it.
	if err := svc.Takes.SetStarred(ctx, tkCreated.ID, true); err != nil {
		t.Fatalf("SetStarred: %v", err)
	}

	// Because genSlot was released before alignment, a second non-aligned music generation succeeds immediately!
	tkSecond, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "ambient pad", Instrumental: true})
	if err != nil || tkSecond.ID == "" {
		t.Fatalf("second Music.Generate blocked behind GPU alignment: tk=%+v err=%v", tkSecond, err)
	}

	// Verify align has not run while test.gpu_hold still owns LaneGPU.
	if alignCalls.Load() != 0 {
		t.Fatalf("music align bypassed LaneGPU while GPU job was active: calls=%d", alignCalls.Load())
	}

	// Release LaneGPU and let music alignment complete.
	close(releaseGPU)
	res := <-done
	if res.err != nil {
		t.Fatalf("Music.Generate(AlignWords): %v", res.err)
	}
	if maxGPU.Load() > 1 {
		t.Fatalf("concurrent GPU executions reached %d, want <= 1", maxGPU.Load())
	}
	if !res.tk.HasWords() || !res.tk.Starred {
		t.Fatalf("expected aligned & starred take preserved, got words=%d starred=%v", len(res.tk.Render.Words), res.tk.Starred)
	}
}

func TestDubMultiLangAlignSerializedOnLaneGPU(t *testing.T) {
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	bus := core.NewBus()
	eng := dubtest.New()
	eng.Script = []string{"Hello there.", "How are you today?"}
	sched := jobs.New(jobs.Options{
		Store:      jobs.NewMemStore(),
		Publish:    func(u jobs.Updated) { bus.Publish(u) },
		RetryDelay: func(int) time.Duration { return time.Millisecond },
	})

	var inFlightGPU atomic.Int32
	var maxGPU atomic.Int32
	wrapGPU := func(method string, ex jobs.Executor) jobs.Executor {
		if ex == nil || dub.RoleOf(method) != proto.RoleGPU {
			return ex
		}
		return jobs.ExecutorFunc(func(ctx context.Context, j jobs.Job, rep func(jobs.Progress), ch func(json.RawMessage)) (json.RawMessage, error) {
			cur := inFlightGPU.Add(1)
			for {
				prev := maxGPU.Load()
				if cur <= prev || maxGPU.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inFlightGPU.Add(-1)
			time.Sleep(15 * time.Millisecond)
			return ex.Run(ctx, j, rep, ch)
		})
	}

	models := func(string) ModelInfo {
		return ModelInfo{Traits: TraitsFor("qwen3_tts", []string{"speed", "clone"}), Revision: "r1"}
	}
	svc := New(Config{
		Store: st, Bus: bus, Scheduler: sched, CacheDir: filepath.Join(dir, "cache"),
		Synth: func() jobs.Executor {
			return wrapGPU(proto.MethodTTSSynthesize, eng.Executor(proto.MethodTTSSynthesize))
		},
		Engine:    func(m string) jobs.Executor { return wrapGPU(m, eng.Executor(m)) },
		ModelPath: func(_ context.Context, m string) (string, error) { return "/models/" + m, nil },
		Models:    models,
		Aligner:   "align",
	})
	dubs := NewDubs(DubsConfig{
		Store: st.Dubs(), Bus: bus, Scheduler: sched, Render: svc.Render, Align: svc.Align,
		Engine:    func(m string) jobs.Executor { return wrapGPU(m, eng.Executor(m)) },
		ModelPath: func(_ context.Context, m string) (string, error) { return "/models/" + m, nil },
		Models: func() DubModels {
			return DubModels{STT: "stt", Align: "align", Diarize: "diar", Separate: "sep", Enhance: "dfn"}
		},
		Caps: func(string) DubModelCaps { return DubModelCaps{Clone: true, Speed: true} },
		Translator: func(context.Context, dub.Settings) (translate.Translator, error) {
			return &fakeTranslator{fail: map[string]bool{}}, nil
		},
		Documents:  st.Documents(),
		WatchEvery: time.Hour,
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sched.Close(); svc.Close(ctx); st.Close() })

	src := filepath.Join(dir, "clip.wav")
	if _, err := dubtest.Speech(src, 2); err != nil {
		t.Fatal(err)
	}
	p := dub.New("", time.Now())
	p.Title = "MultiLang"
	p.Source = dub.Source{Kind: dub.SourceFile, Path: src, Name: "clip.wav"}
	p.Targets = []string{"es", "fr"}
	p.Settings.Model = "tts"
	p.Settings.Review = false
	p.Settings.AlignWords = true
	if _, err := dubs.Create(ctx, p); err != nil {
		t.Fatal(err)
	}

	// Verify plan assigns StageMix to LaneGPU when AlignWords is true.
	nodes := dubs.plan(p, RunRequest{Through: dub.StageMix})
	mixLanes := map[string]jobs.Lane{}
	for _, n := range nodes {
		if n.Spec.Kind == KindDubMix {
			mixLanes[n.Key] = n.Spec.Lane
		}
	}
	if mixLanes["mix:es"] != jobs.LaneGPU || mixLanes["mix:fr"] != jobs.LaneGPU {
		t.Fatalf("StageMix lanes with AlignWords=true = %+v, want LaneGPU", mixLanes)
	}

	if _, err := dubs.Run(ctx, p.ID, RunRequest{Through: dub.StageMix}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		active, _ := dubs.Active(ctx, p.ID)
		if len(active) == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	got, err := dubs.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if maxGPU.Load() > 1 {
		t.Fatalf("multi-language dub GPU concurrency reached %d, want <= 1", maxGPU.Load())
	}
	for _, l := range []string{"es", "fr"} {
		tr := got.Track(l)
		if len(tr.Words) == 0 {
			t.Fatalf("track %s missing aligned words (warn=%q)", l, tr.AlignWarning)
		}
	}
}

func TestCallsPlaceConcurrentDropNoNilPanic(t *testing.T) {
	e := newCallEnv(t)
	e.mu.Lock()
	e.opts.Concurrent = 4
	e.mu.Unlock()

	// Custom Twilio server that drops the live call on the server side while client.Call is in flight.
	inCall := make(chan struct{})
	releaseCall := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			select {
			case <-inCall:
			default:
				close(inCall)
			}
			<-releaseCall
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sid":"CA999","status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	e.calls.cfg.Twilio = func() (*telephony.Client, error) {
		return &telephony.Client{AccountSID: tt.AccountSID, AuthToken: tt.AuthToken, Base: srv.URL, HTTP: srv.Client()}, nil
	}

	type placeRes struct {
		c   Call
		err error
	}
	done := make(chan placeRes, 1)
	go func() {
		c, err := e.calls.Place(ctx, CallRequest{To: "+15550100199", Brief: "Confirm appointment", VoiceID: "designed"})
		done <- placeRes{c, err}
	}()

	<-inCall
	// Drop the live call before client.Call returns (simulating concurrent terminal webhook / hangup).
	e.calls.mu.Lock()
	var ids []string
	for id := range e.calls.live {
		ids = append(ids, id)
	}
	e.calls.mu.Unlock()
	for _, id := range ids {
		e.calls.dropLive(id)
	}
	close(releaseCall)

	res := <-done
	if res.err != nil {
		t.Fatalf("Place returned error after concurrent drop: %v", res.err)
	}
	if res.c.ID == "" {
		t.Fatalf("Place returned empty call snapshot: %+v", res.c)
	}
}

func TestCallsConcurrentHooksDropAndTimerNoRace(t *testing.T) {
	e := newCallEnv(t)
	e.mu.Lock()
	e.opts.Concurrent = 16
	e.calls.cfg.NoStreamAfter = 5 * time.Millisecond
	e.mu.Unlock()

	hooks := e.calls.Hooks()
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			sid := fmt.Sprintf("CA-RACE-%d", n)
			ans := hooks.Voice(ctx, telephony.VoiceRequest{CallSID: sid, From: "+15550100200", To: tt.Number})
			if ans.CallID == "" {
				return
			}
			var inner sync.WaitGroup
			inner.Add(3)
			go func() {
				defer inner.Done()
				hooks.Status(ctx, telephony.StatusEvent{CallID: ans.CallID, CallSID: sid, Status: "in-progress"})
				hooks.Status(ctx, telephony.StatusEvent{CallID: ans.CallID, CallSID: sid, Status: "completed"})
			}()
			go func() {
				defer inner.Done()
				_ = e.calls.Takeover(ans.CallID, true)
				_ = e.calls.Say(ans.CallID, "hello")
			}()
			go func() {
				defer inner.Done()
				time.Sleep(time.Millisecond)
				e.calls.dropLive(ans.CallID)
			}()
			inner.Wait()
		}(i)
	}
	wg.Wait()
}

func TestScanWatchTOCTOUPauseAndSwitchDir(t *testing.T) {
	e := newDubEnv(t, 1)
	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := e.dubs.StartWatch(ctx, dirA); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.dubs.StopWatch(ctx) })

	// Drop a file into dirA and let one normal scan mark it pending.
	clipA := filepath.Join(dirA, "clipA.wav")
	if _, err := dubtest.Speech(clipA, 1); err != nil {
		t.Fatal(err)
	}
	e.dubs.ScanWatch(ctx)

	// 1. PauseWatch during dub.List(dirA): ScanWatch must abort and enqueue nothing.
	savedList := listWatchDir
	t.Cleanup(func() { listWatchDir = savedList })
	var hooked atomic.Bool
	listWatchDir = func(dir string) (map[string]dub.FileState, error) {
		entries, err := savedList(dir)
		if dir == dirA && hooked.CompareAndSwap(false, true) {
			e.dubs.PauseWatch(ctx, true)
		}
		return entries, err
	}
	if ready := e.dubs.ScanWatch(ctx); len(ready) != 0 {
		t.Fatalf("ScanWatch after mid-scan pause returned ready=%v, want nil", ready)
	}
	if list, _ := e.dubs.Queue(ctx); len(list) != 0 {
		t.Fatalf("mid-scan pause still enqueued %d items", len(list))
	}

	// 2. Switch watched folder to dirB during dub.List(dirA): ScanWatch must abort without corrupting dirB.
	e.dubs.PauseWatch(ctx, false)
	var switched atomic.Bool
	listWatchDir = func(dir string) (map[string]dub.FileState, error) {
		entries, err := savedList(dir)
		if dir == dirA && switched.CompareAndSwap(false, true) {
			if err := e.dubs.StartWatch(ctx, dirB); err != nil {
				t.Errorf("StartWatch(dirB): %v", err)
			}
		}
		return entries, err
	}
	if ready := e.dubs.ScanWatch(ctx); len(ready) != 0 {
		t.Fatalf("ScanWatch after mid-scan dir switch returned ready=%v, want nil", ready)
	}
	if list, _ := e.dubs.Queue(ctx); len(list) != 0 {
		t.Fatalf("mid-scan dir switch still enqueued %d items from old dir", len(list))
	}
	st := e.dubs.Watch()
	if st.Dir != dirB || st.Added != 0 || st.Err != "" {
		t.Fatalf("watch state after switch = %+v, want dir=%q added=0 err=''", st, dirB)
	}
}
