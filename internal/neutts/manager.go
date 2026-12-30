package neutts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hehehai/AudioSmith/internal/jobs"
)

// Job error codes specific to the NeuTTS Mini helper.
const (
	CodeUnavailable        = "neutts_unavailable"
	CodeTelemetryViolation = "neutts_telemetry_enabled"
)

// Default timeouts for the helper daemon lifecycle.
const (
	DefaultIdleTimeout     = 60 * time.Second
	DefaultHelloTimeout    = 10 * time.Second
	defaultShutdownTimeout = 2 * time.Second
)

// Options configure a Manager.
type Options struct {
	// Resources is the app's Resources directory (Contents/Resources or repo resources/).
	Resources string
	// Bin overrides Find(Resources) when non-empty (primarily for tests).
	Bin string
	// DataDir overrides FindDataDir(bin) when non-empty.
	DataDir string
	// ExtraArgs are prepended to the helper command invocation (tests use this
	// with the Go test binary's -test.run=TestHelperProcess pattern).
	ExtraArgs []string
	// ExtraEnv are appended to the helper's environment BEFORE the mandatory
	// NEUTTS_TELEMETRY=0 and DO_NOT_TRACK=1 overrides.
	ExtraEnv []string
	// CacheDir stores voice-clone conditioning caches (e.g. <dataDir>/neutts-voices).
	CacheDir string
	// ModelPath resolves a model repo id to its local snapshot directory.
	ModelPath func(ctx context.Context, repo string) (string, error)
	// IdleTimeout shuts down the helper after this much idle time (<=0: DefaultIdleTimeout).
	IdleTimeout time.Duration
	// HelloTimeout bounds the startup hello handshake (<=0: DefaultHelloTimeout).
	HelloTimeout time.Duration
	// Logf logs helper diagnostics (nil discards).
	Logf func(format string, args ...any)
}

// Manager supervises one lazily-started audiosmith-neutts daemon process.
// Inference calls are serialized; context cancellation terminates the helper
// cleanly and the next call restarts it on demand. Idle processes are shut
// down automatically after IdleTimeout.
type Manager struct {
	o      Options
	reqSeq atomic.Uint64

	opSem     chan struct{} // capacity 1: serializes start/call/unload/idle-shutdown
	closeCh   chan struct{} // closed once on Close()
	closeOnce sync.Once

	procMu    sync.Mutex
	proc      *helperProc
	starting  *helperProc
	closed    bool
	idleTimer *time.Timer
	idleGen   uint64
}

// New creates a Manager with the given options. No process is started until
// the first synthesis or explicit call.
func New(o Options) *Manager {
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = DefaultIdleTimeout
	}
	if o.HelloTimeout <= 0 {
		o.HelloTimeout = DefaultHelloTimeout
	}
	return &Manager{
		o:       o,
		opSem:   make(chan struct{}, 1),
		closeCh: make(chan struct{}),
	}
}

func (m *Manager) acquireOp(ctx context.Context) error {
	select {
	case <-m.closeCh:
		return &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case m.opSem <- struct{}{}:
		select {
		case <-m.closeCh:
			<-m.opSem
			return &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
		default:
		}
		if err := ctx.Err(); err != nil {
			<-m.opSem
			return err
		}
		return nil
	case <-m.closeCh:
		return &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) tryAcquireOp() bool {
	select {
	case m.opSem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (m *Manager) releaseOp() {
	<-m.opSem
}

// BinPath returns the resolved audiosmith-neutts executable path, or "".
func (m *Manager) BinPath() string {
	if m.o.Bin != "" {
		return m.o.Bin
	}
	return Find(m.o.Resources)
}

// DataDir returns the resolved neutts-data directory path, or "".
func (m *Manager) DataDir() string {
	if m.o.DataDir != "" {
		return m.o.DataDir
	}
	return FindDataDir(m.BinPath())
}

// Available reports whether the helper executable is present on disk.
func (m *Manager) Available() bool {
	if m.o.Bin != "" {
		return existingFile(m.o.Bin) != ""
	}
	return Available(m.o.Resources)
}

// Running reports whether a helper subprocess is currently alive.
func (m *Manager) Running() bool {
	m.procMu.Lock()
	p := m.proc
	m.procMu.Unlock()
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// HelloInfo returns the last successful hello handshake payload, if running.
func (m *Manager) HelloInfo() (HelloResult, bool) {
	m.procMu.Lock()
	p := m.proc
	m.procMu.Unlock()
	if p == nil {
		return HelloResult{}, false
	}
	select {
	case <-p.done:
		return HelloResult{}, false
	default:
		return p.hello, true
	}
}

// Unload asks a running helper to release its loaded model weights.
// It is a no-op if no helper is running.
func (m *Manager) Unload(ctx context.Context) error {
	if err := m.acquireOp(ctx); err != nil {
		return err
	}
	defer m.releaseOp()

	p := m.currentProc()
	if p == nil {
		return nil
	}
	m.stopIdleTimer()
	_, err := m.exchangeLocked(ctx, p, methodUnload, nil, nil)
	if err != nil {
		m.dropProc(p, true)
		return err
	}
	m.armIdleTimer()
	return nil
}

// Close shuts down any running helper process and prevents further restarts.
// Safe to call multiple times.
func (m *Manager) Close() error {
	m.closeOnce.Do(func() {
		close(m.closeCh)
	})

	m.procMu.Lock()
	m.closed = true
	m.stopIdleTimerLocked()
	p := m.proc
	st := m.starting
	m.procMu.Unlock()

	if m.tryAcquireOp() {
		defer m.releaseOp()
		m.procMu.Lock()
		p = m.proc
		m.proc = nil
		st = m.starting
		m.starting = nil
		m.procMu.Unlock()
		if st != nil && st != p {
			st.kill()
			<-st.done
		}
		if p != nil {
			m.shutdownProc(p)
		}
		return nil
	}

	// An operation is currently in flight (RPC or startup hello handshake):
	// kill any active/starting helper to unblock it immediately, then acquire
	// opSem so Close waits until cleanup finishes.
	if p != nil {
		p.kill()
	}
	if st != nil {
		st.kill()
	}
	m.opSem <- struct{}{}
	defer m.releaseOp()
	m.procMu.Lock()
	p = m.proc
	m.proc = nil
	st = m.starting
	m.starting = nil
	m.procMu.Unlock()
	if st != nil && st != p {
		st.kill()
		<-st.done
	}
	if p != nil {
		m.shutdownProc(p)
	}
	return nil
}

// call ensures the helper is running, executes one JSON-lines RPC, and
// re-arms the idle reclamation timer on completion.
func (m *Manager) call(ctx context.Context, method string, params any, onChunk func(wireMessage)) (json.RawMessage, error) {
	if err := m.acquireOp(ctx); err != nil {
		return nil, err
	}
	defer m.releaseOp()

	m.procMu.Lock()
	closed := m.closed
	m.stopIdleTimerLocked()
	m.procMu.Unlock()
	if closed {
		return nil, &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
	}

	p, err := m.ensureProcLocked(ctx)
	if err != nil {
		return nil, err
	}

	res, err := m.exchangeLocked(ctx, p, method, params, onChunk)
	if err != nil {
		if ctx.Err() != nil {
			// Context cancelled: terminate the helper so the next request
			// starts from a clean process state.
			m.dropProc(p, true)
			return nil, ctx.Err()
		}
		var perr *helperProtoError
		if errors.As(err, &perr) {
			// Business/request error from a healthy helper: keep daemon alive.
			m.armIdleTimer()
			return nil, mapWireError(perr)
		}
		// Pipe/EOF/protocol corruption: discard and restart on next call.
		m.dropProc(p, true)
		return nil, &jobs.Error{Code: jobs.CodeInterrupted, Message: err.Error(), Retryable: true}
	}

	m.armIdleTimer()
	return res, nil
}

func (m *Manager) currentProc() *helperProc {
	m.procMu.Lock()
	p := m.proc
	m.procMu.Unlock()
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		m.dropProc(p, false)
		return nil
	default:
		return p
	}
}

func (m *Manager) ensureProcLocked(ctx context.Context) (*helperProc, error) {
	if p := m.currentProc(); p != nil {
		return p, nil
	}
	bin := m.BinPath()
	if bin == "" || existingFile(bin) == "" {
		return nil, &jobs.Error{
			Code:    CodeUnavailable,
			Message: "audiosmith-neutts helper binary was not found",
		}
	}

	p, err := m.startProcess(bin)
	if err != nil {
		return nil, &jobs.Error{
			Code:    CodeUnavailable,
			Message: fmt.Sprintf("start audiosmith-neutts: %v", err),
		}
	}

	m.procMu.Lock()
	if m.closed {
		m.procMu.Unlock()
		p.kill()
		<-p.done
		return nil, &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
	}
	m.starting = p
	m.procMu.Unlock()
	defer func() {
		m.procMu.Lock()
		if m.starting == p {
			m.starting = nil
		}
		m.procMu.Unlock()
	}()

	helloCtx, cancel := context.WithTimeout(ctx, m.o.HelloTimeout)
	defer cancel()
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-m.closeCh:
			cancel()
		case <-stopWatch:
		}
	}()

	raw, err := m.exchangeLocked(helloCtx, p, methodHello, nil, nil)
	if err != nil {
		p.kill()
		<-p.done
		select {
		case <-m.closeCh:
			return nil, &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
		default:
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &jobs.Error{
			Code:    CodeUnavailable,
			Message: fmt.Sprintf("audiosmith-neutts hello failed: %v%s", err, p.stderrHint()),
		}
	}
	var hr HelloResult
	if err := json.Unmarshal(raw, &hr); err != nil {
		p.kill()
		<-p.done
		return nil, &jobs.Error{
			Code:    CodeUnavailable,
			Message: fmt.Sprintf("audiosmith-neutts hello decode: %v", err),
		}
	}
	// Hard privacy invariant: telemetry must be disabled and have no endpoint URL.
	if hr.TelemetryEnabled || strings.TrimSpace(hr.TelemetryURL) != "" {
		p.kill()
		<-p.done
		return nil, &jobs.Error{
			Code: CodeTelemetryViolation,
			Message: fmt.Sprintf(
				"audiosmith-neutts reported telemetry enabled (telemetryEnabled=%v, telemetryUrl=%q): refused",
				hr.TelemetryEnabled, hr.TelemetryURL,
			),
		}
	}
	p.hello = hr

	m.procMu.Lock()
	if m.closed {
		m.procMu.Unlock()
		p.kill()
		<-p.done
		return nil, &jobs.Error{Code: CodeUnavailable, Message: "NeuTTS manager is closed"}
	}
	m.starting = nil
	m.proc = p
	m.procMu.Unlock()
	return p, nil
}

func (m *Manager) stopIdleTimer() {
	m.procMu.Lock()
	m.stopIdleTimerLocked()
	m.procMu.Unlock()
}

func (m *Manager) stopIdleTimerLocked() {
	m.idleGen++
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
}

func (m *Manager) armIdleTimer() {
	m.procMu.Lock()
	defer m.procMu.Unlock()
	if m.closed || m.proc == nil || m.o.IdleTimeout <= 0 {
		return
	}
	m.idleGen++
	gen := m.idleGen
	if m.idleTimer != nil {
		m.idleTimer.Stop()
	}
	m.idleTimer = time.AfterFunc(m.o.IdleTimeout, func() {
		m.onIdle(gen)
	})
}

func (m *Manager) onIdle(gen uint64) {
	if !m.tryAcquireOp() {
		return // busy with another call; it will re-arm on completion
	}
	defer m.releaseOp()

	m.procMu.Lock()
	if m.closed || m.idleGen != gen || m.proc == nil {
		m.procMu.Unlock()
		return
	}
	p := m.proc
	m.idleTimer = nil
	m.procMu.Unlock()

	m.shutdownProc(p)

	m.procMu.Lock()
	if m.proc == p {
		m.proc = nil
	}
	m.procMu.Unlock()
}
