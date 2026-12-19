package main

// Assets (/assets, 0.5 F5; History before): every output and imported
// file in one list — Text to speech's takes, the stories' and books'
// renders, the files exported (books, chapters, dubs, takes), the
// isolations' stems, the recordings transcribed and the media dubbed or
// isolated — with a type filter, a source filter and the search. A row
// plays inline, names the tool it came from (a click opens it) and its ⋯
// exports, shows in Finder, sends the file (or a take's script) to
// another tool, or deletes it. assets_view.go draws the page.

import (
	"context"
	"encoding/binary"
	"hash/fnv"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// assetKind is what an asset is (the type filter).
type assetKind string

const (
	assetSpeech  assetKind = "speech"
	assetMusic   assetKind = "music"
	assetStory   assetKind = "story"
	assetBook    assetKind = "audiobook"
	assetDub     assetKind = "dub"
	assetIsolate assetKind = "isolate"
	assetImport  assetKind = "import"
)

// assetKinds are the type filter's kinds, in order ("" all).
var assetKinds = []assetKind{"", assetSpeech, assetMusic, assetStory, assetBook, assetDub, assetIsolate, assetImport}

// assetSources are the source filter's tools, in order ("" all).
var assetSources = []string{"", "/studio", "/music", "/stories", "/audiobook", "/dub", "/isolate", "/transcripts"}

// assetKindLabel names a kind.
func assetKindLabel(k assetKind) string {
	switch k {
	case assetSpeech:
		return i18n.X("asset kind", "Speech")
	case assetMusic:
		return i18n.X("asset kind", "Music")
	case assetStory:
		return i18n.T("Story")
	case assetBook:
		return i18n.T("Audiobook")
	case assetDub:
		return i18n.X("project kind", "Dub")
	case assetIsolate:
		return i18n.X("asset kind", "Stems")
	case assetImport:
		return i18n.X("asset kind", "Imported")
	}
	return i18n.T("All types")
}

// assetSourceLabel names a source tool.
func assetSourceLabel(tool string) string {
	if tool == "" {
		return i18n.T("All sources")
	}
	return pageTitle(tool)
}

// asset is a row of Assets.
type asset struct {
	key       string
	kind      assetKind
	title     string
	sub       string // its file or what it is
	path      string // the file ("" none)
	dur       float64
	at        time.Time
	tool      string // the tool it came from (its page)
	open      func() // opens it in its tool
	take      *core.Take
	text      string // a script to read in Text to speech ("" none)
	studio    func() // reads it in Text to speech otherwise (a transcript)
	render    string // a render's id ("How it was made")
	del       func() // deletes it; nil when it cannot be here
	delRecord bool   // del removes the record only (an export: the file stays)
}

// assetAudioExts are the files the row plays.
var assetAudioExts = []string{"wav", "mp3", "m4a", "m4b", "aac", "flac", "ogg", "opus", "caf", "aiff"}

func assetPlayable(path string) bool {
	return path != "" && slices.Contains(assetAudioExts, strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")))
}

// refreshAssetExports reads the export records when they changed.
func (a *app) refreshAssetExports() {
	h := &a.history
	if h.exLoading || (h.exLoaded && !h.dirty) || a.lib == nil || a.lib.svc.Library == nil {
		return
	}
	h.exLoading, h.dirty = true, false
	lib := a.lib.svc.Library
	a.background(func() {
		ex, err := lib.Exports(context.Background(), "", 1000)
		a.post(func() {
			h.exLoading = false
			if err == nil {
				h.exports, h.exLoaded = ex, true
			}
		})
	})
}

// otherAssetsKey identifies the snapshot of inputs to otherAssets so
// sorting and merging are skipped when nothing changed.
type otherAssetsKey struct {
	locale                    string
	takeRev                   uint64
	nLF, nEx, nIso, nTr, nDub int
	sig                       uint64
}

func (a *app) otherAssetsKey() otherAssetsKey {
	hw := fnv.New64a()
	var num [8]byte
	addStr := func(s string) {
		binary.LittleEndian.PutUint64(num[:], uint64(len(s)))
		hw.Write(num[:])
		hw.Write([]byte(s))
	}
	addInt := func(v int64) {
		binary.LittleEndian.PutUint64(num[:], uint64(v))
		hw.Write(num[:])
	}
	for _, id := range a.lfRecent {
		addStr(id)
		if r := a.lfRenders[id]; r != nil {
			addStr(string(r.rec.State))
			addStr(string(r.rec.Kind))
			addStr(r.name)
			addInt(r.rec.UpdatedAt.UnixNano())
			addInt(int64(math.Float64bits(r.rec.AudioSeconds)))
			if r.body.Output != nil {
				addStr(r.body.Output.Book)
			}
		}
	}
	for _, e := range a.history.exports {
		addStr(e.ID)
		addStr(e.Kind)
		addStr(e.SourceID)
		addStr(e.ProjectID)
		addStr(e.Title)
		addStr(e.Path)
		addInt(e.CreatedAt.UnixNano())
	}
	for _, x := range a.isoList {
		addStr(x.ID)
		addStr(x.Title)
		addStr(x.Input)
		addStr(x.Vocals)
		addStr(x.Background)
		addStr(x.Clean)
		addInt(x.UpdatedAt.UnixNano())
		addInt(x.CreatedAt.UnixNano())
		addInt(int64(math.Float64bits(x.Duration)))
	}
	for _, tr := range a.trList {
		addStr(tr.ID)
		addStr(tr.Title)
		addStr(tr.Audio)
		addStr(tr.SourcePath)
		addStr(trFirstWords(tr))
		addInt(tr.CreatedAt.UnixNano())
		addInt(int64(math.Float64bits(tr.Duration)))
	}
	for _, r := range a.dubList {
		addStr(r.ID)
		addStr(r.Source)
		addInt(r.CreatedAt.UnixNano())
		addInt(int64(math.Float64bits(r.Duration)))
	}
	return otherAssetsKey{
		locale:  i18n.Locale(),
		takeRev: a.history.takeRev,
		nLF:     len(a.lfRecent),
		nEx:     len(a.history.exports),
		nIso:    len(a.isoList),
		nTr:     len(a.trList),
		nDub:    len(a.dubList),
		sig:     hw.Sum64(),
	}
}

// assets are every asset, newest first, before the filters: the takes'
// rows as takeAssets keeps them, then the rest (far fewer), merged and
// cached until an input changes.
func (a *app) assets() []asset {
	a.refreshAssetExports()
	takes := a.takeAssets()
	h := &a.history
	key := a.otherAssetsKey()
	rest := h.otherRows
	if rest == nil || h.otherKey != key {
		rest = a.otherAssets()
		slices.SortStableFunc(rest, func(x, y asset) int { return y.at.Compare(x.at) })
		h.otherKey, h.otherRows = key, rest
	}
	if h.mergedRows != nil && h.mergedTake == h.takeRev && h.mergedKey == key {
		return h.mergedRows
	}
	// Merged as a stable sort of takes then rest would order them: the
	// takes are newest first already (sortTakes), a take first on a tie.
	out := make([]asset, 0, len(takes)+len(rest))
	i, j := 0, 0
	for i < len(takes) || j < len(rest) {
		if j == len(rest) || i < len(takes) && !rest[j].at.After(takes[i].at) {
			out = append(out, takes[i])
			i++
		} else {
			out = append(out, rest[j])
			j++
		}
	}
	h.mergedTake, h.mergedKey, h.mergedRows = h.takeRev, key, out
	return out
}

// takeAssets are the takes as rows, kept while no take changed (perf
// review 11-02 H3: a title was the whole script on one line, each frame,
// 25 MB for 2 000 takes). A row holds its take by pointer: a new snapshot
// (another array) makes them anew.
func (a *app) takeAssets() []asset {
	h := &a.history
	sigOf := func(tk *core.Take) takeAssetSig {
		return takeAssetSig{tk, tk.ID, tk.Text, tk.Model, tk.Voice, tk.File, tk.AudioSeconds, tk.CreatedAt}
	}
	same := h.takeLocale == i18n.Locale() && len(h.takeSig) == len(a.takes)
	for i := 0; same && i < len(a.takes); i++ {
		same = h.takeSig[i] == sigOf(&a.takes[i])
	}
	if same {
		return h.takeRows
	}
	sig := make([]takeAssetSig, len(a.takes))
	for i := range a.takes {
		sig[i] = sigOf(&a.takes[i])
	}
	out := make([]asset, 0, len(a.takes))
	for i := range a.takes {
		tk := &a.takes[i]
		sub := takeModelName(tk)
		if tk.Origin == core.TakeMusic || tk.Music != nil {
			if tk.Music != nil && tk.Music.Instrumental {
				sub += " · " + i18n.T("Instrumental")
			} else {
				sub += " · " + i18n.T("Vocal song")
			}
			out = append(out, asset{key: "take:" + tk.ID, kind: assetMusic, title: oneLine(textHead(tk.Text, 400)), sub: sub,
				path: a.takeStore.AudioPath(*tk), dur: tk.AudioSeconds, at: tk.CreatedAt, tool: "/music", take: tk,
				open: func() { a.reuseMusic(tk) }, del: func() { a.deleteClip(tk) }})
			continue
		}
		if tk.Voice != "" {
			sub += " · " + tk.Voice
		}
		out = append(out, asset{key: "take:" + tk.ID, kind: assetSpeech, title: oneLine(textHead(tk.Text, 400)), sub: sub,
			path: a.takeStore.AudioPath(*tk), dur: tk.AudioSeconds, at: tk.CreatedAt, tool: "/studio", take: tk, text: tk.Text,
			open: func() { a.reuse(tk) }, del: func() { a.deleteClip(tk) }})
	}
	h.takeSig, h.takeRows, h.takeLocale = sig, out, i18n.Locale()
	h.takeRev++
	return out
}

// takeAssetSig is what a take's row is made of (takeAssets).
type takeAssetSig struct {
	p                         *core.Take
	id, text, model, voice, f string
	secs                      float64
	at                        time.Time
}

// otherAssets are the renders, exports, stems and imported files.
func (a *app) otherAssets() []asset {
	out := make([]asset, 0, len(a.lfRecent)+len(a.history.exports)+3*len(a.isoList)+len(a.trList)+len(a.dubList))
	for _, id := range a.lfRecent {
		r := a.lfRenders[id]
		if r == nil || r.rec.Audition || r.rec.State != core.RenderDone || r.body.Output == nil || r.body.Output.Book == "" {
			continue
		}
		kind, tool := assetStory, "/stories"
		if r.rec.Kind == core.ProjectAudiobook {
			kind, tool = assetBook, "/audiobook"
		}
		rec := r.rec
		out = append(out, asset{key: "render:" + rec.ID, kind: kind, title: firstOf(r.name, i18n.T("Untitled")), sub: a.renderRecipe(r),
			path: r.body.Output.Book, dur: rec.AudioSeconds, at: rec.UpdatedAt, tool: tool, render: rec.ID,
			open: func() { a.openRenderAsset(rec) }, del: func() { a.deleteRenderAsset(rec.ID) }})
	}
	for _, e := range a.history.exports {
		if as, ok := a.exportAsset(e); ok {
			out = append(out, as)
		}
	}
	for _, x := range a.isoList {
		x := x
		openIso := func() { a.navigate("/isolate/" + x.ID) }
		for _, s := range isoStems(x) {
			out = append(out, asset{key: "stem:" + x.ID + ":" + s.key, kind: assetIsolate, title: x.Title + " · " + s.name, sub: s.about,
				path: a.isoSvc.Path(x.ID, s.file), dur: x.Duration, at: x.UpdatedAt, tool: "/isolate", open: openIso})
		}
		if x.Input != "" {
			out = append(out, asset{key: "in:iso:" + x.ID, kind: assetImport, title: filepath.Base(x.Input), sub: inFolder(x.Input),
				path: x.Input, dur: x.Duration, at: x.CreatedAt, tool: "/isolate", open: openIso})
		}
	}
	for _, tr := range a.trList {
		if tr.Source == core.SourceDictation || a.trSvc == nil {
			continue
		}
		id := tr.ID
		path := tr.SourcePath
		if tr.Audio != "" {
			path = a.trSvc.AudioPath(tr)
		}
		if path == "" {
			continue
		}
		out = append(out, asset{key: "in:tr:" + id, kind: assetImport, title: transcriptTitle(tr), sub: trFirstWords(tr), path: path,
			dur: tr.Duration, at: tr.CreatedAt, tool: "/transcripts", open: func() { a.selectTranscript(id) }, studio: func() { a.trToStudio(id) }})
	}
	for _, r := range a.dubList {
		if r.Source == "" || dubSourceLabel(r.Source) != filepath.Base(r.Source) { // a link: no file here
			continue
		}
		id := r.ID
		out = append(out, asset{key: "in:dub:" + id, kind: assetImport, title: filepath.Base(r.Source), sub: inFolder(r.Source),
			path: r.Source, dur: r.Duration, at: r.CreatedAt, tool: "/dub", open: func() { a.openDub(id) }})
	}
	return out
}

// exportAsset is an export record as an asset: its file, filed under
// what it was exported from; false for what is not audio or video (a
// voice, captions, a transcript's text).
func (a *app) exportAsset(e core.Export) (asset, bool) {
	kind, tool := assetSpeech, "/studio"
	switch e.Kind {
	case "take":
	case "music":
		kind, tool = assetMusic, "/music"
	case "dub":
		kind, tool = assetDub, "/dub"
	case "story": // a sample's audio (samples_copy.go)
		kind, tool = assetStory, "/stories"
	case "book", "chapter", "stem":
		kind, tool = assetBook, "/audiobook"
		if r := a.lfRenders[e.SourceID]; r != nil && r.rec.Kind == core.ProjectStory {
			kind, tool = assetStory, "/stories"
		}
	default:
		return asset{}, false
	}
	id := e.ID
	as := asset{key: "export:" + id, kind: kind, title: firstOf(e.Title, filepath.Base(e.Path)), sub: i18n.T("Exported · %s", shortPath(e.Path)),
		path: e.Path, at: e.CreatedAt, tool: tool, delRecord: !a.sampleCopy(e.Path), del: func() { a.deleteExportRecord(id) }}
	switch kind {
	case assetDub:
		src := e.SourceID
		as.open = func() { a.openDub(src) }
	case assetSpeech:
		if tk := a.findTake(e.SourceID); tk != nil {
			as.open, as.text = func() { a.reuse(tk) }, tk.Text
		}
	case assetMusic:
		if tk := a.findTake(e.SourceID); tk != nil {
			as.open = func() { a.reuseMusic(tk) }
		}
	default:
		if e.ProjectID != "" {
			kind := projStory
			if as.kind == assetBook {
				kind = projBook
			}
			pid := e.ProjectID
			as.open = func() { a.openProj(projItem{kind: kind, id: pid, title: e.Title}) }
		}
	}
	if as.open == nil {
		as.open = func() { a.navigate(tool) }
	}
	return as, true
}

// oneLine is s on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// openRenderAsset opens a render's project (its page shows the render).
func (a *app) openRenderAsset(rec core.Render) {
	kind := projStory
	if rec.Kind == core.ProjectAudiobook {
		kind = projBook
	}
	if rec.ProjectID != "" {
		a.openProj(projItem{kind: kind, id: rec.ProjectID, title: rec.Title})
		return
	}
	p := a.lfPageOf(rec.Kind)
	p.render, p.opened, p.listing = rec.ID, true, false
	a.navigate("/" + lfRoute(rec.Kind))
}

// deleteRenderAsset deletes a render (its files too).
func (a *app) deleteRenderAsset(id string) {
	a.pl.Stop()
	svc := a.lib.svc.Longform
	a.background(func() {
		err := svc.Delete(context.Background(), id)
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not delete: %v", err))
				return
			}
			delete(a.lfRenders, id)
			a.lfRecent = slices.DeleteFunc(a.lfRecent, func(x string) bool { return x == id })
		})
	})
}

// deleteExportRecord removes an export from the list (the file stays).
func (a *app) deleteExportRecord(id string) {
	lib := a.lib.svc.Library
	a.background(func() {
		err := lib.DeleteExport(context.Background(), id)
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not delete: %v", err))
			}
			a.history.dirty = true
		})
	})
}

// playAsset plays or pauses an asset.
func (a *app) playAsset(as asset) {
	if as.take != nil {
		a.play(as.take)
		return
	}
	if err := a.pl.Toggle(as.key, as.path); err != nil {
		a.toastWarn(i18n.T("Can't play: %v", err))
	}
	a.releasePreview()
}

// assetPlaying reports whether an asset plays.
func (a *app) assetPlaying(as asset) bool {
	if as.take != nil {
		return a.pl.Playing(as.take.ID)
	}
	return a.pl.Playing(as.key)
}

// sendAsset hands an asset's file to a tool's composer (Speech to text,
// Dub, Voice isolator), or its script to Text to speech.
func (a *app) sendAsset(as asset, tool string) {
	if tool != "/studio" && !fileExists(as.path) {
		a.toast(i18n.T("The file is gone: %s", as.path))
		return
	}
	switch tool {
	case "/transcripts":
		a.trPend = as.path
	case "/dub":
		a.dubPend = as.path
	case "/isolate":
		a.isoPend = as.path
	case "/studio":
		if as.studio != nil {
			as.studio()
		} else {
			a.homeToStudio(as.text)
		}
		return
	}
	a.navigate(tool)
}

// saveAssetCopy saves a copy of an asset's file where the user chooses
// (a take has its Export… dialog).
func (a *app) saveAssetCopy(as asset) {
	if as.take != nil {
		a.openExport(as.take)
		return
	}
	a.exportCopy(as.path, filepath.Base(as.path), nil)
}

// assetIcon is a kind's icon.
func assetIcon(k assetKind) icons.Icon {
	switch k {
	case assetMusic:
		return musicIcon
	case assetStory:
		return storiesIcon
	case assetBook:
		return audiobookIcon
	case assetDub:
		return dubIcon
	case assetIsolate:
		return isolateIcon
	case assetImport:
		return icons.Import
	}
	return studioIcon
}

// inFolder is a file's place as its folder's name ("在 Downloads 中"),
// not its full path.
func inFolder(path string) string {
	return i18n.T("In %s", filepath.Base(filepath.Dir(path)))
}
