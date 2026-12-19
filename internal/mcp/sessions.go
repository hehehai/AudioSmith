package mcp

// Connected agents (thread #132): the menu bar icon shows a violet dot
// while an MCP client is connected. A session is open from the client's
// initialized notification until the SDK closes it (the client's DELETE,
// or SessionTimeout). An open session counts as connected when
//   - it came through the stdio shim, which ends it when its client goes
//     (closeSession), or
//   - it has a request in flight (a tool call; a client's GET stream,
//     which ends when the client quits), or
//   - it made a request in the last IdleAfter: HTTP clients may go
//     without closing their session, and then it lasts until the SDK's
//     24-hour SessionTimeout.

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/api"
)

// HeaderTransport tells the server how a client reaches it: the stdio
// shim sends "stdio".
const HeaderTransport = "X-AudioSmith-Transport"

// IdleAfter is how long an HTTP session counts as connected after its
// last request.
const IdleAfter = 60 * time.Second

// defaultMaxSessions caps concurrent MCP sessions (open + initializing) to
// prevent unbounded session/goroutine floods on POST /mcp.
const defaultMaxSessions = 64

// defaultMaxLANSessions caps concurrent MCP sessions opened by LAN PIN
// clients (api.ViaLAN) so LAN clients cannot exhaust local loopback slots.
const defaultMaxLANSessions = 16

// defaultOpenIdleEvict and defaultLANIdleEvict are the minimum idle times
// before an open non-stdio session with zero in-flight requests may be
// LRU-evicted when the session cap is reached (preventing 24h cap lockout).
const (
	defaultOpenIdleEvict = 4 * time.Hour
	defaultLANIdleEvict  = 10 * time.Minute
)

// maxClientIDLen bounds X-AudioSmith-Client and recorded client identifiers.
const maxClientIDLen = 64

// trimClientID trims whitespace and truncates s to at most maxClientIDLen bytes
// on a valid UTF-8 rune boundary.
func trimClientID(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxClientIDLen {
		return s
	}
	n := 0
	for i := range s {
		if i > maxClientIDLen {
			break
		}
		n = i
	}
	if n == 0 && len(s) > 0 {
		_, sz := utf8.DecodeRuneInString(s)
		if sz <= maxClientIDLen {
			return s[:sz]
		}
		return ""
	}
	return s[:n]
}

type session struct {
	open         bool
	stdio        bool
	lan          bool
	inflight     int
	activeCalls  int // in-flight non-GET requests (active JSON-RPC calls)
	last         time.Time
	headerClient string // X-AudioSmith-Client (preferred)
	infoClient   string // MCP initialize clientInfo.name (fallback)
	closeFn      func() error
}

func (s *session) clientName() string {
	if c := strings.TrimSpace(s.headerClient); c != "" {
		return c
	}
	return strings.TrimSpace(s.infoClient)
}

// sessions tracks the MCP sessions by id. Goroutine-safe.
type sessions struct {
	mu            sync.Mutex
	now           func() time.Time
	after         func(time.Duration, func()) // time.AfterFunc
	m             map[string]*session
	maxSessions   int
	maxLAN        int
	openIdleEvict time.Duration
	lanIdleEvict  time.Duration
	pending       int // in-flight initialize requests without Mcp-Session-Id
	pendingLAN    int // in-flight LAN PIN initialize requests
	connected     bool
	active        []string
	onChange      func(bool)
	onClients     func()
	timer         bool // a recheck is scheduled
}

func firstClient(xs []string) string {
	for _, x := range xs {
		if s := trimClientID(x); s != "" {
			return s
		}
	}
	return ""
}

func newSessions() *sessions {
	return &sessions{
		now:           time.Now,
		after:         func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		m:             map[string]*session{},
		maxSessions:   defaultMaxSessions,
		maxLAN:        defaultMaxLANSessions,
		openIdleEvict: defaultOpenIdleEvict,
		lanIdleEvict:  defaultLANIdleEvict,
	}
}

// remember records transport/client metadata for an SDK-issued session id
// from its initialize HTTP response before notifications/initialized arrives.
func (t *sessions) remember(id string, stdio bool, client string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	t.rememberLocked(id, stdio, false, client)
	t.changedLocked()
}

func (t *sessions) rememberLocked(id string, stdio, lan bool, client string) {
	s := t.m[id]
	if s == nil {
		s = &session{}
		t.m[id] = s
	}
	s.last = t.now()
	s.stdio = s.stdio || stdio
	s.lan = s.lan || lan
	if cl := trimClientID(client); cl != "" {
		s.headerClient = cl
	}
	// Schedule cleanup so sessions that never complete notifications/initialized
	// are evicted after IdleAfter even if no other request arrives.
	if !s.open {
		t.scheduleLocked(IdleAfter + time.Second)
	}
}

func (t *sessions) lanCountLocked() int {
	n := t.pendingLAN
	for _, s := range t.m {
		if s.lan {
			n++
		}
	}
	return n
}

// evictIdleLocked removes the least-recently-used idle open non-stdio session
// that has exceeded its idle eviction threshold. When lanOnly is true, only
// LAN PIN sessions are considered.
func (t *sessions) evictIdleLocked(now time.Time, lanOnly bool) (func() error, bool) {
	var bestID string
	var best *session
	for id, s := range t.m {
		if !s.open || s.stdio || s.activeCalls > 0 {
			continue
		}
		if lanOnly && !s.lan {
			continue
		}
		thresh := t.openIdleEvict
		if s.lan {
			thresh = t.lanIdleEvict
		}
		if thresh <= 0 || now.Sub(s.last) < thresh {
			continue
		}
		if best == nil || s.last.Before(best.last) {
			bestID, best = id, s
		}
	}
	if best == nil {
		return nil, false
	}
	delete(t.m, bestID)
	return best.closeFn, true
}

// reserveNew admits a new trusted/local session initialization if under maxSessions.
func (t *sessions) reserveNew() bool { return t.reserveNewFor(false) }

// reserveNewFor admits a new session initialization, isolating LAN PIN
// sessions to their own sub-cap and LRU-evicting long-idle open non-stdio
// sessions when full so the 24h SDK timeout cannot deadlock new connections.
func (t *sessions) reserveNewFor(lan bool) bool {
	var toClose []func() error
	t.mu.Lock()
	now := t.now()
	for id, s := range t.m {
		if !s.open && s.inflight == 0 && now.Sub(s.last) >= IdleAfter {
			delete(t.m, id)
		}
	}
	evict := func(lanOnly bool) bool {
		fn, ok := t.evictIdleLocked(now, lanOnly)
		if !ok {
			return false
		}
		if fn != nil {
			toClose = append(toClose, fn)
		}
		return true
	}
	admitted := true
	if lan {
		for t.maxLAN > 0 && t.lanCountLocked() >= t.maxLAN && admitted {
			admitted = evict(true)
		}
		for admitted && t.maxSessions > 0 && len(t.m)+t.pending >= t.maxSessions {
			// LAN PIN clients may only evict idle LAN PIN sessions, never local ones.
			admitted = evict(true)
		}
		if admitted {
			t.pending++
			t.pendingLAN++
		}
	} else {
		for admitted && t.maxSessions > 0 && len(t.m)+t.pending >= t.maxSessions {
			admitted = evict(true) || evict(false)
		}
		if admitted {
			t.pending++
		}
	}
	t.mu.Unlock()
	for _, fn := range toClose {
		_ = fn()
	}
	return admitted
}

func (t *sessions) finishNew(id string, stdio bool, client string) {
	t.finishNewFor(id, stdio, false, client)
}

func (t *sessions) finishNewFor(id string, stdio, lan bool, client string) {
	t.mu.Lock()
	t.pending = max(0, t.pending-1)
	if lan {
		t.pendingLAN = max(0, t.pendingLAN-1)
	}
	if id != "" {
		t.rememberLocked(id, stdio, lan, client)
	}
	t.changedLocked()
}

// opened marks a session open (the SDK's InitializedHandler). Optional client
// arguments are [headerClient, infoClient] (or a single client name).
func (t *sessions) opened(id string, client ...string) { t.openedWith(id, false, nil, client...) }

func (t *sessions) openedWith(id string, lan bool, closeFn func() error, client ...string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	s := t.m[id]
	if s == nil {
		s = &session{}
		t.m[id] = s
	}
	s.open, s.last, s.lan = true, t.now(), s.lan || lan
	if closeFn != nil {
		s.closeFn = closeFn
	}
	if len(client) >= 1 {
		if cl := trimClientID(client[0]); cl != "" {
			s.headerClient = cl
		}
	}
	if len(client) >= 2 {
		if info := trimClientID(client[1]); info != "" {
			s.infoClient = info
		}
	}
	t.changedLocked()
}

// closed forgets a session (the SDK closed it).
func (t *sessions) closed(id string) {
	t.mu.Lock()
	delete(t.m, id)
	t.changedLocked()
}

// begin and end bracket one HTTP request of a session. Only sessions the
// SDK opened are tracked: ids it never gave out (a client's made-up
// Mcp-Session-Id, which the SDK answers with 404) leave nothing behind
// (code review 11-02, N6). begin reports whether it counted the request;
// end only ends counted ones.
func (t *sessions) begin(id string, stdio bool, client ...string) bool {
	return t.beginReq(id, stdio, true, client...)
}

func (t *sessions) beginReq(id string, stdio, isCall bool, client ...string) bool {
	t.mu.Lock()
	s := t.m[id]
	if s == nil {
		t.mu.Unlock()
		return false
	}
	s.inflight++
	if isCall {
		s.activeCalls++
		s.last = t.now()
	}
	s.stdio = s.stdio || stdio
	if cl := firstClient(client); cl != "" {
		s.headerClient = cl
	}
	t.changedLocked()
	return true
}

func (t *sessions) end(id string) { t.endReq(id, true) }

func (t *sessions) endReq(id string, isCall bool) {
	t.mu.Lock()
	if s := t.m[id]; s != nil {
		s.inflight = max(0, s.inflight-1)
		if isCall {
			s.activeCalls = max(0, s.activeCalls-1)
			s.last = t.now()
		}
		if s.inflight == 0 && !s.stdio {
			t.scheduleLocked(IdleAfter + time.Second)
		}
	}
	t.changedLocked()
}

// seen marks a request that was not counted (its session opened during
// it: the initialized notification) as the session's latest, with its
// transport.
func (t *sessions) seen(id string, stdio bool, client ...string) {
	t.mu.Lock()
	if s := t.m[id]; s != nil {
		s.last = t.now()
		s.stdio = s.stdio || stdio
		if cl := firstClient(client); cl != "" {
			s.headerClient = cl
		}
		if !s.stdio {
			t.scheduleLocked(IdleAfter + time.Second)
		}
	}
	t.changedLocked()
}

// scheduleLocked schedules one recheck in d unless one is pending.
func (t *sessions) scheduleLocked(d time.Duration) {
	if t.timer {
		return
	}
	t.timer = true
	t.after(d, t.recheck)
}

// recheck notices sessions gone idle, and schedules itself again while a
// session counts only for its recent request.
func (t *sessions) recheck() {
	t.mu.Lock()
	t.timer = false
	now, next := t.now(), time.Duration(-1)
	for _, s := range t.m {
		if (!s.open && s.inflight == 0) || (s.open && !s.stdio && s.inflight == 0) {
			if left := IdleAfter - now.Sub(s.last); left > 0 && (next < 0 || left < next) {
				next = left
			}
		}
	}
	if next > 0 {
		t.scheduleLocked(next + time.Second)
	}
	t.changedLocked()
}

func (t *sessions) live(s *session, now time.Time) bool {
	return s.open && (s.stdio || s.inflight > 0 || now.Sub(s.last) < IdleAfter)
}

func (t *sessions) activeClientsLocked(now time.Time) []string {
	seen := map[string]string{}
	for _, s := range t.m {
		if !t.live(s, now) {
			continue
		}
		cl := s.clientName()
		if cl == "" {
			continue
		}
		key := strings.ToLower(cl)
		if prev, dup := seen[key]; !dup || cl < prev {
			seen[key] = cl
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for _, cl := range seen {
		out = append(out, cl)
	}
	slices.SortFunc(out, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return out
}

// changedLocked works out whether a client is connected, drops sessions
// that never opened, unlocks, and tells onChange of a change.
func (t *sessions) changedLocked() {
	now, c := t.now(), false
	for id, s := range t.m {
		if !s.open && s.inflight == 0 && now.Sub(s.last) >= IdleAfter {
			delete(t.m, id) // requests for a session the SDK did not know
			continue
		}
		c = c || t.live(s, now)
	}
	active := t.activeClientsLocked(now)
	changed := c != t.connected
	clientsChanged := changed || !slices.Equal(active, t.active)
	t.connected = c
	t.active = active
	fn := t.onChange
	clFn := t.onClients
	t.mu.Unlock()
	if changed && fn != nil {
		fn(c)
	}
	if clientsChanged && clFn != nil {
		clFn()
	}
}

// Connected reports whether an MCP client is connected now.
func (t *sessions) Connected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for _, s := range t.m {
		if t.live(s, now) {
			return true
		}
	}
	return false
}

// ActiveClients returns the deduplicated names of currently live MCP clients.
func (t *sessions) ActiveClients() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activeClientsLocked(t.now())
}

// sessionInitWriter records the SDK-issued Mcp-Session-Id and releases the
// pending init reservation BEFORE response headers reach the client. That
// guarantees finishNew happens-before the client can send notifications/
// initialized or DELETE, preventing both double-counting and resurrecting an
// already-closed session.
type sessionInitWriter struct {
	http.ResponseWriter
	finish func(sid string)
	done   bool
}

func (w *sessionInitWriter) commit() {
	if w.done {
		return
	}
	w.done = true
	w.finish(w.Header().Get("Mcp-Session-Id"))
}

func (w *sessionInitWriter) WriteHeader(code int) {
	w.commit()
	w.ResponseWriter.WriteHeader(code)
}

func (w *sessionInitWriter) Write(p []byte) (int, error) {
	w.commit()
	return w.ResponseWriter.Write(p)
}

func (w *sessionInitWriter) Flush() {
	w.commit()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *sessionInitWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// wrap tracks the requests of h by their session.
func (t *sessions) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only a client on this Mac can be the stdio shim: a LAN client
		// claiming it would keep the menu bar's dot lit.
		via := r.Header.Get(api.HeaderVia)
		stdio := r.Header.Get(HeaderTransport) == "stdio" && via == api.ViaLoopback
		lan := via == api.ViaLAN
		client := trimClientID(r.Header.Get(api.HeaderClient))
		id := r.Header.Get("Mcp-Session-Id")
		if id == "" {
			if !t.reserveNewFor(lan) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"too_many_sessions","message":"Too many concurrent MCP sessions."}}`))
				return
			}
			sw := &sessionInitWriter{
				ResponseWriter: w,
				finish: func(sid string) {
					t.finishNewFor(sid, stdio, lan, client)
				},
			}
			defer sw.commit()
			h.ServeHTTP(sw, r) // initialize: the session opens with initialized
			return
		}
		isCall := r.Method != http.MethodGet
		if !t.beginReq(id, stdio, isCall, client) {
			h.ServeHTTP(w, r)
			t.seen(id, stdio, client)
			return
		}
		defer t.endReq(id, isCall)
		h.ServeHTTP(w, r)
	})
}

// AgentConnected reports whether an MCP client is connected now.
func (s *Server) AgentConnected() bool { return s.sessions.Connected() }

// ActiveClients returns the deduplicated names of MCP clients that currently
// have a live session.
func (s *Server) ActiveClients() []string { return s.sessions.ActiveClients() }

// OnAgentConnected calls fn (on any goroutine) when the answer of
// AgentConnected changes. Set it once, before clients come.
func (s *Server) OnAgentConnected(fn func(connected bool)) {
	s.sessions.mu.Lock()
	s.sessions.onChange = fn
	s.sessions.mu.Unlock()
}

// OnClientsChanged calls fn (on any goroutine) when the set of live MCP
// sessions or their client names changes. Set it once, before clients come.
func (s *Server) OnClientsChanged(fn func()) {
	s.sessions.mu.Lock()
	s.sessions.onClients = fn
	s.sessions.mu.Unlock()
}
