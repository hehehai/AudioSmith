package main

// The Stories and Audiobook pages' way in (0.5 F5, after ElevenLabs'
// tool pages): while no story or book is open, a composer over the list
// of them. The composer makes a project at once (a description or a
// script for a story; a manuscript and its narrator for a book) and
// opens it in the editor, whose header leads back here (「故事 /」, ‹).
// Going back saves what changed and closes it; while it renders it stays
// open behind the list.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/doc"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfEditing reports whether a page shows its editor: a document is open
// (made, opened, or holding text) and the list was not asked for.
func (a *app) lfEditing(p *lfPage) bool {
	if p.listing {
		return false
	}
	return p.opened || p.project != "" || !p.empty() || p.importing
}

// lfKindOf is the Projects list's kind of a page.
func lfKindOf(p *lfPage) projKind {
	if p.kind == core.ProjectAudiobook {
		return projBook
	}
	return projStory
}

// lfCreate makes a new project on page p (fill writes its content),
// saves it and opens it; the work open before is saved first.
func (a *app) lfCreate(p *lfPage, fill func()) bool {
	if a.lfLocked(p) {
		a.toast(i18n.T("Longform work is active: stop the render first."))
		return false
	}
	a.lfStash(p)
	a.newLf(p)
	if fill != nil {
		fill()
	}
	p.opened, p.listing = true, false
	a.saveLfWith(p, false, false, true)
	a.navigate("/" + lfRoute(p.kind))
	return true
}

// lfStash saves a page's unsaved work as it is now, to its project (or a
// new one), without touching the page: a project changed elsewhere since
// is kept, and this is saved as a copy.
func (a *app) lfStash(p *lfPage) {
	if !p.unsaved() || p.empty() {
		return
	}
	name := lfProjectName(p)
	doc := p.doc
	if doc.Title == "" {
		doc.Title = name
	}
	pr := core.Project{ID: p.project, Kind: p.kind, Title: name}
	var unchanged func(core.Project, services.LongformDoc) bool
	if base := p.savedJSON; pr.ID != "" && base != "" {
		unchanged = func(_ core.Project, cur services.LongformDoc) bool { return sameAsSaved(base, cur) }
	}
	lib := a.lib.svc.Library
	a.background(func() {
		ctx := context.Background()
		_, err := lib.SaveDocIf(ctx, pr, doc, unchanged)
		if errors.Is(err, services.ErrChanged) {
			pr.ID = ""
			_, err = lib.SaveDoc(ctx, pr, doc)
		}
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not save: %v", err))
			}
			a.projects.dirty = true
		})
	})
}

// lfClose goes back from the editor to the list: the work is saved and
// closed; while it renders it stays open behind the list.
func (a *app) lfClose(p *lfPage) {
	if a.lfLocked(p) {
		p.listing = true
		return
	}
	a.lfStash(p)
	a.newLf(p)
	p.opened, p.listing = false, false
}

// lfEntryNew opens a page's composer (「+ 新建」, ⌘K): the work open
// there is saved and closed first.
func (a *app) lfEntryNew(path string) {
	p := a.lfStories
	if path == "/audiobook" {
		p = a.lfBook
	}
	if a.lfEditing(p) {
		a.lfClose(p)
	}
	p.entryFocus = true
	a.navigate(path)
}

// lfEntryPage is a page's composer over its list.
func (a *app) lfEntryPage(p *lfPage) {
	c := ui.Current()
	t := c.Theme()
	if p.listing && !a.lfLocked(p) {
		a.lfClose(p) // its render ended: close it now
	}
	kind := lfKindOf(p)
	all := a.projItems(kind, "")
	q := strings.TrimSpace(p.entryQuery)
	items := all
	if q != "" {
		items = a.projItems(kind, q)
	}
	head := pageHead{title: pageTitle("/" + lfRoute(p.kind)), count: listCount(len(all), a.projects.loaded)}
	if len(all) > 0 {
		ph := i18n.T("Search stories")
		if p.kind == core.ProjectAudiobook {
			ph = i18n.T("Search audiobooks")
		}
		head.search = &headSearch{key: "lf-search-" + string(p.kind), value: &p.entryQuery, placeholder: ph}
	}
	pageHeaderBar(head)
	if len(all) == 0 {
		items = nil
	}
	narrow := a.toolNarrow()
	a.toolListPage(toolList{key: "lf-entry-" + string(p.kind), head: func() { a.lfComposer(p) },
		lead: func() {
			switch {
			case len(all) == 0:
				title, body := i18n.T("No stories yet"), i18n.T("Describe a story or paste a script above: it opens in the editor and shows here.")
				if p.kind == core.ProjectAudiobook {
					title, body = i18n.T("No audiobooks yet"), i18n.T("Paste or import a manuscript above: it opens in the editor and shows here.")
				}
				ghostRows(4, projKindIcon(kind), title, body)
			case len(items) == 0:
				ui.Column().Style(s.Padding(px(t, sp5)), s.Align(s.Center)).Children(func() { caption(i18n.T("No projects match.")) })
			}
		},
		n: len(items), keyOf: func(i int) any { return items[i].key() },
		row: func(i int) { a.projRow(items[i], false, narrow) }})
	a.projConfirm()
}

// lfComposer is the composer: the text (a story's description or script,
// a book's manuscript; files dropped on it are imported), then Import…,
// a book's narrator, the sample and 「新建」.
func (a *app) lfComposer(p *lfPage) {
	c := ui.Current()
	t := c.Theme()
	book := p.kind == core.ProjectAudiobook
	ph, create := i18n.T("Describe a story in a sentence, or paste a script…"), i18n.X("create", "New story")
	if book {
		ph, create = i18n.T("Paste a manuscript, or drop a TXT, Markdown, EPUB or DOCX file…"), i18n.X("create", "New audiobook")
	}
	toolComposer("lf-composer", func(files []string) { a.lfCreateFrom(p, files[0]) }, func() {
		box := ui.TextArea(usePtr(a, &p.entryText)).Placeholder(ph).Lines(3, 8).Key("lf-entry-text").Label(ph).Style(s.Width(s.Fill), s.MinHeight(0))
		if p.entryFocus {
			p.entryFocus = false
			box.Focus()
		}
		box.OnFileDrop(func(files []string) {
			if len(files) > 0 {
				a.lfCreateFrom(p, files[0])
			}
		})
	}, func() {
		if p.writing {
			a.storyWriteProgress(p) // stories_write.go
			return
		}
		narrow := a.toolNarrow()
		labelOrIcon(icons.Import, i18n.T("Import"), narrow).OnClick(a.lfAction(p, (*app).lfEntryImport))
		if book {
			if p.entryVoice == "" {
				p.entryVoice = p.doc.Voice
			}
			ui.Row().Style(s.MaxWidth(px(t, 240)), s.Shrink(1), s.MinWidth(0)).Children(func() {
				a.lfVoiceSelect("ab-entry-voice", &p.entryVoice, entryFor(p.doc.Model), i18n.T("Narrator voice"), false)
			})
		}
		if !book && a.storyWriteReady() {
			a.storyWriteToggle(p)
		}
		ghostButton(i18n.T("Load sample")).OnClick(func() {
			defer a.bump()
			a.lfCreate(p, func() { a.lfFillSample(p) })
		})
		ui.Spacer()
		primaryButton(create).OnClick(a.lfAction(p, (*app).lfSubmit))
	})
}

// lfSubmit makes a project of the composer's text.
func (a *app) lfSubmit(p *lfPage) {
	text := strings.TrimSpace(p.entryText)
	if p.kind == core.ProjectStory && p.helpWrite && text != "" && a.storyWriteReady() {
		a.storyWrite(p, text) // stories_write.go
		return
	}
	voice := p.entryVoice
	if a.lfCreate(p, func() {
		p.doc.Title = lfTitleFrom(text)
		if p.kind == core.ProjectAudiobook {
			if voice != "" {
				p.doc.Voice = voice
			}
			a.setManuscript(p, text)
			return
		}
		p.doc.ImportText = text // the review buffer: Auto-cast or Split from there
		p.open["review"] = true
	}) {
		p.entryText = ""
	}
}

// lfFillSample writes the sample into a page's new document.
func (a *app) lfFillSample(p *lfPage) {
	if p.kind == core.ProjectAudiobook {
		a.loadSample(p)
		return
	}
	a.loadSampleStory(p)
}

// lfTitleFrom names a project after its text's first line, when short.
func lfTitleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimFunc(strings.TrimSpace(line), func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
	r := []rune(line)
	if len(r) == 0 {
		return ""
	}
	if len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return line
}

// lfCreateFrom makes a project of a file: a story's script or a book.
func (a *app) lfCreateFrom(p *lfPage, path string) {
	if !a.lfCreate(p, func() { p.doc.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }) {
		return
	}
	if p.kind == core.ProjectAudiobook {
		a.importBookFrom(p, path)
	} else {
		a.importStoryFrom(p, path)
	}
}

// lfEntryImport asks for a file, then makes a project of it.
func (a *app) lfEntryImport(p *lfPage) {
	if a.win != nil {
		a.openFile(lfFileOptions(p), func(path string) { a.lfCreateFrom(p, path) })
	}
}

func lfFileOptions(p *lfPage) mygo.OpenDialogOptions {
	title, name, exts := i18n.T("Import a story"), i18n.T("Stories"), []string{"txt", "md", "srt", "vtt", "epub", "docx"}
	if p.kind == core.ProjectAudiobook {
		title, name, exts = i18n.T("Import a book"), i18n.T("Books"), []string{"txt", "md", "markdown", "epub", "docx"}
	}
	return mygo.OpenDialogOptions{Title: title, Filters: fileTypes(name, exts...)}
}

// readLfImport runs the shared file read off the UI thread. Apply the
// document to the story review buffer or book editor on the UI thread.
func (a *app) readLfImport(p *lfPage, path string, timeout time.Duration, apply func(*doc.Document)) {
	if p.importing {
		return
	}
	p.importing, p.opened, p.listing = true, true, false
	a.background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		d, err := doc.Open(ctx, path, doc.Limits{MaxFileBytes: maxBookBytes})
		a.post(func() {
			p.importing = false
			if err != nil {
				a.toastWarn(bookImportError(path, err))
				return
			}
			apply(d)
		})
	})
}

// lfEditorHead is an open story's or book's header: 「故事 /」 and its
// title, ‹ › (‹ and the list's name close it), what it holds, then the
// page's tools.
func (a *app) lfEditorHead(p *lfPage, count string, tools func(bool)) pageHead {
	title := strings.TrimSpace(p.doc.Title)
	if title == "" {
		title = lfProjectName(p)
	}
	return pageHead{title: title, parent: pageTitle("/" + lfRoute(p.kind)), up: "/" + lfRoute(p.kind), upFn: func() { a.lfClose(p); a.bump() },
		count: count, tools: tools}
}

// lfSaveItems are the editor's ⋯ items to save (the list replaced the
// old Project menu).
func (a *app) lfSaveItems(m *ui.Menu, p *lfPage) {
	save := i18n.T("Save")
	if p.project != "" && p.unsaved() {
		save = i18n.T("Save (unsaved changes)")
	}
	m.Item(save).OnClick(func() {
		defer a.bump()
		a.saveLf(p, false)
	})
	if p.project != "" {
		m.Item(i18n.T("Save a copy")).OnClick(func() {
			defer a.bump()
			a.saveLf(p, true)
		})
	}
	m.Item(i18n.T("All projects")).OnClick(a.navAction("/projects"))
	m.Separator()
}

// lfDeleteItem is the editor's ⋯ last item (thread #143): Delete project
// for a saved one, Discard draft for one never saved; asked first
// (lfConfirm "delete:<id>", "delete:" the draft). While the page is
// locked (a render runs, a book imports) it is off and says why.
func (a *app) lfDeleteItem(m *ui.Menu, p *lfPage, locked bool) {
	m.Separator()
	label := i18n.T("Delete project")
	if p.project == "" {
		label = i18n.T("Discard draft")
	}
	if locked {
		label = i18n.T("%s (stop the render first)", label)
	}
	m.Item(label).Disabled(locked).OnClick(func() {
		defer a.bump()
		p.confirm, p.confirmOpen = "delete:"+p.project, true
	})
}

// lfDeleteOpen deletes the project a page has open (or discards its
// draft) and goes back to the list (asked already).
func (a *app) lfDeleteOpen(p *lfPage, id string) {
	a.deleteProj(projItem{kind: lfKindOf(p), id: id, title: lfProjectName(p), draft: id == ""}) // it closes the page
}
