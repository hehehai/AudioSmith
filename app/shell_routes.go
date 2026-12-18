package main

// The old paths and where they go now (0.5 F1, plan/ui-overhaul-plan.md
// §2): the voice pages became Voices' tabs and New voice's flows, History
// became Assets, Tools became Developers, Models, Engine and Logs are
// Settings sections, and Integrations are on Developers (F6). navigate sends every old path on,
// so links, deep links (audiosmith://gallery), notifications and the
// agents' pages keep working. navKey is the sidebar item a path lights.

import (
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
)

// routeAlias is where an old path goes now, and whether it is one.
func routeAlias(path string) (string, bool) {
	switch path {
	case "/gallery":
		return "/voices/discover", true
	case "/voices", "/voices/":
		return "/voices/mine", true
	case "/clone":
		return "/voices/new/clone", true
	case "/design":
		return "/voices/new/design", true
	case "/history":
		return "/assets", true
	case "/tools":
		return "/developers/tools", true
	case "/models", "/engine", "/logs":
		return "/settings" + path, true
	case "/integrations":
		return "/developers", true
	case "/settings/api":
		return "/developers/api", true
	}
	// An integration's setup: on Developers (0.5 F6; Twilio's is the
	// Calls setup page).
	for _, pre := range []string{"/integrations/", "/settings/integrations/"} {
		if slug, ok := strings.CutPrefix(path, pre); ok && slug != "" && path != "/integrations/twilio" {
			return "/developers/" + slug, true
		}
	}
	return "", false
}

// navKey is the sidebar item that stands for path: its section, the New
// voice tool for the flows under it, Calls for its Twilio setup.
func navKey(path string) string {
	switch {
	case path == "/voices/new" || strings.HasPrefix(path, "/voices/new/"):
		return "/voices/new"
	case path == "/api-reference":
		return "/developers"
	case path == "/integrations/twilio":
		return "/calls"
	}
	return section(path) // More's pages light their own items (shell_more.go)
}

// knownPath reports whether path (after routeAlias) is a page of the
// window: a page, one under it, or a Settings section.
func knownPath(path string) bool {
	if to, ok := routeAlias(path); ok {
		path = to
	}
	sec := section(path)
	if sec == "/settings" {
		return true
	}
	for _, p := range pages {
		if p.path == sec || strings.HasPrefix(p.path, sec+"/") {
			return true
		}
	}
	return sec == "/api-reference"
}

// routeTabGroup returns a non-empty group identifier when path belongs to a
// route-backed in-page tab bar whose tabs share one page header and must
// switch in place without triggering a whole-page router slide or fade.
func routeTabGroup(path string) string {
	switch path {
	case "/developers", "/developers/api", "/developers/tools":
		return "developers"
	case "/voices/discover", "/voices/mine":
		return "voices"
	case "/transcripts", "/align":
		return "transcripts"
	}
	return ""
}

// sameRouteTabGroup reports whether navigating from -> to stays within the
// same route-backed in-page tab group.
func sameRouteTabGroup(from, to string) bool {
	g := routeTabGroup(from)
	return g != "" && g == routeTabGroup(to)
}

// A shellRouter separates the app's destination from MyGo's mounted
// page. Push/Replace are themselves reactive writes: issuing them from
// a job callback would make a page even with no frame and rev held.
// Keep just the latest destination. Later callbacks (e.g. deleting the
// transcript we were about to open) must already see it in Path.
type shellRouter struct {
	*ui.Router
	target     *url.URL
	move       int
	replace    bool
	visit      int
	hist       []string // mirrors Router's path history so Back/Forward can detect same-tab moves
	histAt     int
	tabSkipped bool // true while a same-tab-group move temporarily forced PageNone
}

func newShellRouter(path string) *shellRouter {
	return &shellRouter{
		Router: ui.NewRouter(path),
		hist:   []string{path},
		histAt: 0,
	}
}

func (r *shellRouter) Path() string {
	if r.target != nil {
		return r.target.Path
	}
	return r.Router.Path()
}

func (r *shellRouter) stage(path string, replace bool) {
	u, err := url.Parse(path)
	if err != nil {
		return
	}
	r.move = 0
	if path == r.Router.Path() {
		r.target = nil
		return
	}
	r.replace = replace || (r.target != nil && r.replace)
	r.target = u
}

// Back from a pending push just cancels it; it never replaced the
// original forward history. Batch actual history moves with rev too.
func (r *shellRouter) travel(delta int) {
	if r.target == nil {
		r.move += delta
	} else if delta < 0 {
		r.target = nil
	}
}

func (r *shellRouter) skipTransitionIfSameTab(from, to string) {
	if sameRouteTabGroup(from, to) && r.Transition != ui.PageNone {
		r.Transition = ui.PageNone
		r.tabSkipped = true
	}
}

func (r *shellRouter) commit() {
	if r.move != 0 {
		delta := r.move
		r.move = 0
		from := ui.Untrack(r.Router.Path)
		if len(r.hist) > 0 {
			next := max(0, min(r.histAt+delta, len(r.hist)-1))
			if next != r.histAt {
				r.skipTransitionIfSameTab(from, r.hist[next])
				r.histAt = next
			}
		}
		r.Go(delta)
	}
	if u := r.target; u != nil {
		r.target = nil
		from := ui.Untrack(r.Router.Path)
		to := u.Path
		r.skipTransitionIfSameTab(from, to)
		if r.replace {
			r.replace = false
			if len(r.hist) == 0 {
				r.hist, r.histAt = []string{to}, 0
			} else {
				r.hist[r.histAt] = to
			}
			r.Router.Replace(r.location(u))
		} else {
			if len(r.hist) == 0 {
				r.hist, r.histAt = []string{from, to}, 1
			} else {
				r.hist = append(r.hist[:r.histAt+1], to)
				r.histAt = len(r.hist) - 1
			}
			r.Router.Push(r.location(u))
		}
	}
}

// MyGo shows retained pages on Back/Forward without calling View's
// builder again. Distinguish separate visits to one path with a private
// query key. A query-only change keeps the same page and its identity.
const visitKey = "_visit"

func (r *shellRouter) location(u *url.URL) string {
	id := r.Query(visitKey)
	if u.Path != r.Router.Path() {
		r.visit++
		id = itoa(r.visit)
	}
	q := u.Query()
	if id != "" {
		q.Set(visitKey, id)
	} else {
		q.Del(visitKey)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (r *shellRouter) Replace(path string) {
	if u, err := url.Parse(path); err == nil {
		r.target, r.move, r.replace = nil, 0, false
		from := ui.Untrack(r.Router.Path)
		r.skipTransitionIfSameTab(from, u.Path)
		if len(r.hist) == 0 {
			r.hist, r.histAt = []string{u.Path}, 0
		} else {
			r.hist[r.histAt] = u.Path
		}
		r.Router.Replace(r.location(u))
	}
}

func (r *shellRouter) active(route *ui.Route) bool {
	return r.Router.Path() == route.Path() && r.Query(visitKey) == route.Query(visitKey)
}
