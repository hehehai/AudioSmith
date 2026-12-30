package neutts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

type readLine struct {
	data []byte
	err  error
}

type helperProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan readLine
	done  chan struct{}
	stop  chan struct{}
	hello HelloResult

	stderrMu  sync.Mutex
	stderrBuf []byte
	stopOnce  sync.Once
	killOnce  sync.Once
}

type helperProtoError struct {
	code    string
	message string
}

func (e *helperProtoError) Error() string {
	if e.code != "" {
		return e.code + ": " + e.message
	}
	return e.message
}

func mapWireError(e *helperProtoError) error {
	var code string
	switch e.code {
	case "invalid_arg", "voice_error", proto.CodeBadRequest:
		code = proto.CodeBadRequest
	case "unsupported_language":
		code = proto.CodeUnsupported
	case "model_error":
		code = proto.CodeModelLoadFailed
	default:
		code = proto.CodeInternal
	}
	return &jobs.Error{
		Code:      code,
		Message:   e.message,
		Retryable: proto.Retryable(code),
	}
}

func (m *Manager) startProcess(bin string) (*helperProc, error) {
	cmd := exec.Command(bin, m.o.ExtraArgs...)
	cmd.Env = buildHelperEnv(os.Environ(), m.o.ExtraEnv)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}

	p := &helperProc{
		cmd:   cmd,
		stdin: stdin,
		lines: make(chan readLine, 64),
		done:  make(chan struct{}),
		stop:  make(chan struct{}),
	}

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		defer close(p.lines)
		rd := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, err := rd.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				cp := append([]byte(nil), trimmed...)
				select {
				case p.lines <- readLine{data: cp}:
				case <-p.stop:
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					select {
					case p.lines <- readLine{err: err}:
					case <-p.stop:
					}
				}
				return
			}
		}
	}()

	go func() {
		defer wg.Done()
		rd := bufio.NewReaderSize(stderr, 8*1024)
		for {
			line, err := rd.ReadString('\n')
			if line != "" {
				p.appendStderr(line)
				if m.o.Logf != nil {
					m.o.Logf("neutts: %s", strings.TrimRight(line, "\r\n"))
				}
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		_ = cmd.Wait()
		close(p.done)
	}()

	return p, nil
}

// buildHelperEnv guarantees NEUTTS_TELEMETRY=0 and DO_NOT_TRACK=1 regardless
// of what the parent environment or ExtraEnv contains.
func buildHelperEnv(base, extra []string) []string {
	out := make([]string, 0, len(base)+len(extra)+2)
	appendFiltered := func(list []string) {
		for _, kv := range list {
			key, _, _ := strings.Cut(kv, "=")
			if key == "NEUTTS_TELEMETRY" || key == "DO_NOT_TRACK" {
				continue
			}
			out = append(out, kv)
		}
	}
	appendFiltered(base)
	appendFiltered(extra)
	out = append(out, "NEUTTS_TELEMETRY=0", "DO_NOT_TRACK=1")
	return out
}

func (m *Manager) exchangeLocked(ctx context.Context, p *helperProc, method string, params any, onChunk func(wireMessage)) (json.RawMessage, error) {
	id := strconv.FormatUint(m.reqSeq.Add(1), 10)
	line, err := json.Marshal(request{ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	if _, err := p.stdin.Write(line); err != nil {
		return nil, fmt.Errorf("write %s: %w", method, err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case rl, ok := <-p.lines:
			if !ok {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, fmt.Errorf("audiosmith-neutts exited unexpectedly%s", p.stderrHint())
			}
			if rl.err != nil {
				return nil, fmt.Errorf("read audiosmith-neutts: %w", rl.err)
			}
			var msg wireMessage
			if err := json.Unmarshal(rl.data, &msg); err != nil {
				if m.o.Logf != nil {
					m.o.Logf("neutts: ignoring non-json stdout: %s", string(rl.data))
				}
				continue
			}
			if msg.Event == "chunk" {
				if msg.ID == id && onChunk != nil {
					onChunk(msg)
				}
				continue
			}
			if msg.ID == "" && msg.Error != nil {
				return nil, &helperProtoError{code: msg.Error.Code, message: msg.Error.Message}
			}
			if msg.ID != id {
				continue
			}
			if msg.Error != nil {
				return nil, &helperProtoError{code: msg.Error.Code, message: msg.Error.Message}
			}
			return msg.Result, nil
		}
	}
}

func (m *Manager) dropProc(p *helperProc, kill bool) {
	m.procMu.Lock()
	if m.proc == p {
		m.proc = nil
	}
	m.procMu.Unlock()
	if kill && p != nil {
		p.kill()
		select {
		case <-p.done:
		case <-time.After(defaultShutdownTimeout):
		}
	}
}

func (m *Manager) shutdownProc(p *helperProc) {
	if p == nil {
		return
	}
	select {
	case <-p.done:
		return
	default:
	}
	// Try a graceful JSON-lines shutdown request first.
	id := strconv.FormatUint(m.reqSeq.Add(1), 10)
	if line, err := json.Marshal(request{ID: id, Method: methodShutdown}); err == nil {
		_, _ = p.stdin.Write(append(line, '\n'))
	}
	_ = p.stdin.Close()

	select {
	case <-p.done:
		return
	case <-time.After(defaultShutdownTimeout):
	}
	p.kill()
	select {
	case <-p.done:
	case <-time.After(defaultShutdownTimeout):
	}
}

func (p *helperProc) stopReaders() {
	p.stopOnce.Do(func() {
		close(p.stop)
	})
}

func (p *helperProc) kill() {
	p.stopReaders()
	p.killOnce.Do(func() {
		_ = p.stdin.Close()
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
}

func (p *helperProc) appendStderr(s string) {
	p.stderrMu.Lock()
	defer p.stderrMu.Unlock()
	const maxStderr = 4096
	if len(s) >= maxStderr {
		p.stderrBuf = append(p.stderrBuf[:0], s[len(s)-maxStderr:]...)
		return
	}
	p.stderrBuf = append(p.stderrBuf, s...)
	if len(p.stderrBuf) > maxStderr {
		excess := len(p.stderrBuf) - maxStderr
		copy(p.stderrBuf, p.stderrBuf[excess:])
		p.stderrBuf = p.stderrBuf[:maxStderr]
	}
}

func (p *helperProc) stderrHint() string {
	p.stderrMu.Lock()
	s := strings.TrimSpace(string(p.stderrBuf))
	p.stderrMu.Unlock()
	if s == "" {
		return ""
	}
	if len(s) > 240 {
		s = s[len(s)-240:]
	}
	return " (" + s + ")"
}
