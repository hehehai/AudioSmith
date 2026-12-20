package main

// The window shell: the window, the sidebar and the router of pages, and
// the overlays every page shares (command palette, the shortcut sheet,
// the engine quick switch, the licence dialog), and the theme, in the
// ActNow family's window layout (no status bar: what goes on is counted
// by the sidebar's bell), organised as 0.5 F1 has it
// (plan/ui-overhaul-plan.md §2: places, tools, Home). There is no bar
// over the pages (0.5 H): each page's top is its own header
// (ui_page_header.go: title, ‹ ›, count, the page's tools). Its parts:
//
//	shell_pages.go        sidebar places, tools and pages, titles, badges, the router
//	shell_routes.go       old paths and where they go now, the sidebar item of a path
//	shell_nav.go          the sidebar, "··· More", its foot and the icon rail
//	shell_search.go       the sidebar's search (⌘F; it opens the ⌘K palette)
//	shell_bell.go         the tasks bell at the sidebar's foot and its popover
//	shell_activity.go     the activity cards (the bell's popover, the Tasks page)
//	shell_tasks.go        the Tasks page: every job that runs or waits
//	shell_commands.go     command registry, ⌘K palette, ? sheet, native menu, deep links
//	shell_status.go       jobs, notification centre, ⌘E quick switch
//	shell_logs.go         logs page and panel
//	shell_settings.go     settings service wiring, language, theme
//	settings_dialog.go    the settings dialog, its sections' router, rows and titles
//	settings_general.go   Settings → General, Appearance, Models, Engine, Studio
//	shell_models.go       Models state, downloads, licence gate and dialog
//	shell_models_view.go  Models page

import (
	"context"
	"io"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/logs"
	"github.com/hehehai/AudioSmith/internal/notify"
	"github.com/hehehai/AudioSmith/internal/oplog"
	"github.com/hehehai/AudioSmith/internal/settings"
)

const (
	titleBarHeight = 52
	// pageTop is where a page's content starts in the window: under its
	// header (ui_page_header.go), titleBarHeight tall. Drawers and pages
	// that size themselves by the window use it.
	pageTop        = titleBarHeight
	sidebarWidth   = 200
	inspectorWidth = 300
	// lfInspectorWidth is a story's or a book's inspector (user, 11-01:
	// a little wider than the others).
	lfInspectorWidth = 340
)

// baseFontSize is the platform's text size at 100 %: px scales sizes
// designed for it with the UI scale (settings.Appearance.Scale).
var baseFontSize = ui.LightTheme().FontSize

// px scales a size in DIPs designed at 100 % to the theme in use:
// ui.Text(c, s).FontSize(px(t, 12)).
func px(t *ui.Theme, n float32) float32 { return n * t.FontSize / baseFontSize }

// shellState is the shell's view state and the services it owns.
type shellState struct {
	router *shellRouter
	// nav is the sidebar's choice; navShown the router path it was last
	// synced from (see syncNav).
	nav, navShown string
	lastSettings  string    // settings section shown last
	stopOpLog     func()    // stops the operations log's watcher (ops_watch.go)
	quitStart     time.Time // when the quit began (quit.go's log)
	// The settings dialog (0.3): open, and the router of its sections
	// ("/general"), which navigate drives from "/settings/…" paths.
	settingsOpen bool
	setRouter    *shellRouter
	sectionW     float32 // while a section builds, its width (pageWidth)
	sectionH     float32 // the height a section shows in
	// settingsReveal is the part a section scrolls to (an old section's
	// id: revealAnchor), "" none.
	settingsReveal string
	// floats are the floating panels' lives, by key (ui_panels.go).
	floats map[string]*floatState
	// testMotion lets a test without a window see motion (the floating
	// panels' tests); other tests show every change at once.
	testMotion bool

	bus      *core.Bus
	settings settings.Service
	prefs    settings.Settings // the settings, as this thread last saw them
	notes    *notify.Center
	notices  []core.Notification // newest first
	logs     *logs.Ring
	licences *licence.Gate
	accepted []core.LicenceAcceptance

	version string // the app's, for Settings → About; "" in tests

	paletteOpen   bool
	paletteQuery  string
	paletteSel    int
	sheetOpen     bool
	switchOpen    bool
	jobList       map[string]jobs.Job // unfinished jobs of every owner, by id
	activityState                     // shell_activity.go: the cards at the sidebar's foot
	noticesOpen   bool
	logsPanel     bool
	logsSource    string
	logsQuery     string
	logSel        logSelection // the lines selected (shell_logs_select.go)
	logsHeight    float32
	logsDirty     atomic.Bool // a redraw for new lines is on its way

	modelsState
	navState        // shell_nav.go (M7a)
	mediaToolsState // ffmpeg_settings.go (M7a): the optional ffmpeg
	storageState    // settings_storage.go (M7a)
	networkState    // settings_network.go (M7a)
	aboutState      // settings_about.go (M7a)
	feedbackState   // feedback_page.go (thread #84): Settings → Feedback
	onboardingState // onboarding.go (M7a): the first-run wizard
	settingsForm
	licenceDialog
	menuLocale string // locale the native menu was built in
	hasMenu    bool   // the app runs (not a test): it has a menu bar to build
}

func newShellState() shellState {
	return shellState{
		router:       newShellRouter("/home"),
		setRouter:    newShellRouter("/general"),
		lastSettings: "general",
		logsHeight:   220,
		prefs:        settings.Defaults(),
		aboutState:   aboutState{updates: &appUpdates{}},
	}
}

// openShell wires the shell to the library: its bus, the settings and
// the licence gate it keeps in the database, and the notification centre,
// which keeps info and warnings there too (document "notifications").
// Logs stay in memory until main's wiring (connectShell) adds the files.
func (a *app) openShell(lib *library) {
	a.bus = lib.bus
	a.router.Transition = ui.PageFade
	a.settings = lib.settings
	a.prefs = lib.settings.Get()
	notes, err := notify.Open(context.Background(), lib.store.Documents(), a.bus)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	a.notes = notes
	a.notices, _ = notes.List(context.Background())
	a.logs = logs.New(logs.Options{Bus: a.bus})
	a.stopOpLog = useOpLog(a.logs, a.bus) // ops_watch.go (#108)
	a.licences = lib.licences
	a.models = map[string]*modelState{}
	a.jobList = map[string]jobs.Job{}
	a.jobOrder = nil
	a.loadSettingsForm()

	core.On(a.bus, func(ev core.NotificationPosted) {
		a.post(func() { a.noticePosted(ev.Notification) })
	})
	core.On(a.bus, func(ev settings.Changed) {
		a.post(func() { a.settingsChanged(ev.Old, ev.New) })
	})
	core.On(a.bus, func(core.LicenceChanged) { a.loadAcceptances() })
	core.On(a.bus, func(core.LogAppended) {
		// Many lines may come at once: one redraw for all of them, and
		// only when a logs view is visible (never bumping a.rev to tear
		// down the sidebar or open popovers on background log traffic).
		if a.logsDirty.CompareAndSwap(false, true) {
			a.post(func() {
				a.logsDirty.Store(false)
				a.markNoRefresh()
				if a.logsVisible() {
					a.queueLogsRefresh()
				}
			})
		}
	})
	a.applyLocale()
	a.loadAcceptances()
	a.loadMediaTool()          // M7a: ffmpeg_settings.go
	a.migrateRemovedSettings() // models_removed.go (thread #43)
}

// connectShell adds what only the real app has: log files in logDir (the
// Go log package writes there too), the app's version, the system
// language and deep links. main calls it before App.Run.
func (a *app) connectShell(logDir string) {
	a.logDir = logDir // M7a: Settings → Storage, Diagnostics
	if logDir != "" {
		a.logs.Close()
		a.logs = logs.New(logs.Options{Dir: logDir, Bus: a.bus})
		a.stopOpLog()
		a.stopOpLog = useOpLog(a.logs, a.bus)
		log.SetOutput(io.MultiWriter(os.Stderr, a.logs.Writer("app")))
	}
	mygo.App.OnOpenURL(func(u string) { a.post(func() { a.openURL(u) }) })
	oplog.Info("app.start", "version", mygo.App.Version(), "pid", os.Getpid())
	logSettingsMigrations(a.lib.settings.Migrations())
}

// logSettingsMigrations logs the stored settings the start migrated
// (settings.Open), e.g. #109's idle limit 0 → 30 minutes.
func logSettingsMigrations(ms []settings.Migration) {
	for _, m := range ms {
		oplog.Info("settings.migrate", "field", m.Field, "from", m.From, "to", m.To)
	}
}

// navigate goes to a router path ("/models"); it does nothing when that
// page shows already. "/settings/general" opens the settings dialog at
// that section, over the page, and "/settings" at the section shown last;
// any other path closes it.
func (a *app) navigate(path string) {
	if to, ok := routeAlias(path); ok { // an old path (shell_routes.go)
		path = to
	}
	if path == "/settings" || path == "/settings/" {
		path = "/settings/" + a.lastSettings
	}
	if rest, ok := strings.CutPrefix(path, "/settings/"); ok && rest != "" {
		a.lastSettings, _, _ = strings.Cut(rest, "/")
		a.openSettings("/" + rest)
		return
	}
	a.settingsOpen = false
	if path == a.router.Path() {
		a.router.move = 0
		if path == "/developers" || strings.HasPrefix(path, "/developers/") {
			a.refreshIntegStatus(false)
		}
		a.bump()
		return
	}
	a.leavePage()
	a.router.stage(path, false)
	a.syncNav(ui.Untrack(a.router.Path))
	if path == "/developers" || strings.HasPrefix(path, "/developers/") {
		a.integNavPath = path
		a.refreshIntegStatus(true)
	}
	a.bump()
}

// showPage goes to a page by name ("studio", "assets", "settings";
// "models" opens Settings → Models & network). Other areas navigate only
// through it (and read currentPage).
func (a *app) showPage(name string) { a.navigate("/" + name) }

// goBack and goForward go through the window's history (the headers'
// ‹ ›, ⌘[ ⌘]): the page before or after, closing Settings.
func (a *app) goBack() {
	a.settingsOpen = false
	a.leavePage()
	a.router.travel(-1)
	a.bump()
}

func (a *app) goForward() {
	a.settingsOpen = false
	a.leavePage()
	a.router.travel(1)
	a.bump()
}

// leavePage keeps what the page shown has open for editing before
// another shows: a dub's line being edited.
func (a *app) leavePage() {
	a.stopPeaks()
	a.stopTakeQueries()
	if strings.HasPrefix(a.router.Path(), "/dub/") {
		a.dubCommitEdit()
	}
}

// currentPage is the name of the page shown: the first part of its path.
func (a *app) currentPage() string { return section(a.router.Path())[1:] }

// section is the first part of a path: "/settings/models" → "/settings".
func section(path string) string {
	if i := strings.IndexByte(path[1:], '/'); i >= 0 {
		return path[:i+1]
	}
	return path
}

// openWindow opens the main window; it runs in App.WhenReady.
func (a *app) openWindow() {
	a.version = mygo.App.Version()
	a.systemLocale = systemLanguage()
	a.hasMenu = true
	a.applyLocale() // the system's language, unless the settings name one
	a.buildMenu()
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:          "AudioSmith",
		Width:          1100,
		Height:         720,
		MinWidth:       820,
		MinHeight:      520,
		StateKey:       "main",
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: titleBarHeight,
		Content:        ui.View(a.view),
	})
	a.connectMainRefresh()
	a.refreshModels()
	a.connectUpdates() // updates.go (thread #50)
	a.maybeOnboard()   // M7a: a fresh install opens the setup (onboarding.go)
}

func (a *app) view() {
	c := ui.Current()
	a.uiCtx = c
	a.postCtx.Store(c)
	a.bumpQueued = false
	a.initUI()
	a.watchMainRefresh(c)
	textScale := ui.Untrack(c.Preferences).TextScale
	a.applyTheme(textScale)
	a.lastTheme, a.lastColorTheme, a.lastScale, a.lastRedMot = a.prefs.Appearance.Theme, a.prefs.Appearance.ColorTheme, a.prefs.Appearance.Scale, a.prefs.Appearance.ReduceMotion
	if (a.win == nil && !a.testMotion) || a.prefs.Appearance.ReduceMotion {
		c.DisableAnimations()
	}
	ui.Effect(func() {
		_ = a.toastRev.Get()
		if a.uiCtx != c || a.refresh.paused {
			return
		}
		for _, m := range a.toasts {
			c.Toast(m)
		}
		a.toasts = nil
		for _, ts := range a.actionToasts {
			c.AddToast(ts)
		}
		a.actionToasts = nil
	})
	a.shortcuts()
	a.playbackShortcuts()
	a.buildActivity()
	a.actShape = a.activityShape() // live.go
	a.syncNav(ui.Untrack(a.router.Path))
	ui.Effect(func() {
		_ = a.rev.Get()
		if a.uiCtx != c {
			return
		}
		if scale := c.Preferences().TextScale; scale != textScale || a.prefs.Appearance.Theme != a.lastTheme || a.prefs.Appearance.ColorTheme != a.lastColorTheme || a.prefs.Appearance.Scale != a.lastScale || a.prefs.Appearance.ReduceMotion != a.lastRedMot {
			a.lastTheme, a.lastColorTheme, a.lastScale, a.lastRedMot = a.prefs.Appearance.Theme, a.prefs.Appearance.ColorTheme, a.prefs.Appearance.Scale, a.prefs.Appearance.ReduceMotion
			textScale = scale
			a.applyTheme(scale)
		}
		a.buildActivity()
		a.actShape = a.activityShape() // live.go
		a.syncNav(a.router.Path())
		headerNav.canBack, headerNav.canForward = a.router.CanGoBack(), a.router.CanGoForward()
	})
	headerNav.app = a
	headerNav.canBack, headerNav.canForward = ui.Untrack(a.router.CanGoBack), ui.Untrack(a.router.CanGoForward)
	headerNav.back, headerNav.forward = a.goBack, a.goForward
	headerNav.open, headerNav.pageW = a.navigate, a.pageWidth

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputPointerUp, ui.InputKeyDown, ui.InputKeyUp:
			c.Post(func() { a.syncTextInputFocus(c) })
		}
	}).Children(func() {
		a.sidebarFrame(func() {
			a.pages()
			ui.Show(func() bool {
				_ = a.rev.Get()
				return a.logsPanel
			}, func() {
				ui.Divider()
				ui.Column().Key("logs-panel").Style(
					style.Height(func() float32 {
						_ = a.rev.Get()
						return px(c.Theme(), a.logsHeight)
					}),
					style.NoShrink(true),
				).Children(func() {
					ui.Dynamic(func() {
						_ = a.rev.Get()
						_ = a.logsRev.Get()
						_ = c.Theme()
						a.logsView(true)
					})
				})
			})
		})
	})
	// Mount modal dialogs persistently outside a.rev/Size Dynamic so
	// a.bump() and window resizes never tear down DialogBase or replay
	// modal enter transitions.
	a.settingsDialog()
	a.updatePanel()
	a.historyDialog()
	a.palette()
	a.sampleAskDialog()
	a.introDialog()
	a.quickSwitchDialog()
	a.shortcutSheet()
	a.onboarding()
	a.licenceModal()
	a.characterAskModal()
	a.exportDialog()
	a.shortcutConflictCard()
	a.modelsAlerts()
	a.keyAlerts()
	a.removedAlert()
	a.musicStyleLibrary()
	a.musicWriterDialog()
	a.musicPolishView()
	a.dubDialogs()
	a.callDialogs()
	a.voiceDeleteAlert()
	a.personaDialogs()
	a.skillAskDialog()
	a.storageDialogs()
	a.toastsView()
}

func (a *app) toastsView() {
	c := ui.Current()
	winSize := c.Size()
	ui.ToastViewportBase(func(vp ui.Element) {
		vp.PassThrough(true).Style(
			// MyGo 1.0: the column fills its layer, or End would be its
			// top: the toasts showed at the top of the window.
			style.Width(style.Fill), style.Height(style.Fill),
			style.Align(style.Center),
			style.Dynamic(func() style.Attr {
				_ = a.rev.Get()
				t := c.Theme()
				sz := winSize.Get()
				w, h := sz.Width, sz.Height
				page := a.pageWidth()
				switch {
				case a.settingsOpen:
					dh := min(h-2*px(t, sp6), px(t, settingsH))
					return style.Of(
						style.Gap(px(t, sp2)),
						style.Justify(style.End),
						style.Padding(0, px(t, sp4), (h-dh)/2+px(t, sp4)),
					)
				case a.toastsTop():
					return style.Of(
						style.Gap(px(t, sp2)),
						style.Justify(style.Start),
						style.Padding(max(px(t, 4), (titleBarHeight-px(t, 36))/2), px(t, sp4), 0, w-page+px(t, sp4)),
					)
				default:
					return style.Of(
						style.Gap(px(t, sp2)),
						style.Justify(style.End),
						style.Padding(0, px(t, sp4), px(t, sp6), w-page+px(t, sp4)),
					)
				}
			}),
		)
	}, func(p ui.ToastParts) {
		t := curTheme(c)
		k := tok(t)
		page := a.pageWidth()
		p.Root.Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Gap(px(t, sp3)),
			style.Padding(px(t, 9), px(t, 14)),
			style.Radius(px(t, radiusControl)),
			style.MaxWidth(min(px(t, 480), page-px(t, sp8))),
			style.Background(k.Ink),
			style.TextColor(k.OnInk),
			style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: style.RGBA(0, 0, 0, 0.22)}),
		)
		ui.Text(p.Title).Style(style.MinWidth(0), style.Shrink(1))
		if p.Action == "" {
			return
		}
		b := p.ActionButton().Label(p.Action).Style(
			style.Padding(px(t, 3), px(t, 8)),
			style.Radius(px(t, radiusTag)),
			style.TextColor(k.OnInk),
			style.FontWeight(600),
			style.Shrink(0),
			style.Hover(style.Background(k.OnInk.Alpha(0.14))),
		)
		b.Children(func() { ui.Text(p.Action).Style(style.SingleLine(true)) })
	})
}

// toastsTop reports whether the page shown has a bar of its own along its
// foot, which toasts at the bottom would cover: they go to its header.
func (a *app) toastsTop() bool {
	switch section(a.router.Path()) {
	case "/studio", "/stories", "/audiobook":
		return true
	case "/dub":
		return strings.HasPrefix(a.router.Path(), "/dub/") // the editor, not the list
	}
	return false
}

// orDash shows "—" for an empty value.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// showFatal explains, in a dialog, why AudioSmith cannot start (its
// library did not open), then quits. It runs instead of the app.
func showFatal(err error) {
	log.Print(err)
	mygo.App.WhenReady(func() {
		i18n.SetLocale(mygo.App.Locale())
		go func() {
			dataDir, _ := mygo.App.Path(mygo.PathUserData)
			res, _ := mygo.Dialog.Message(mygo.MessageOptions{
				Type:    mygo.MessageError,
				Title:   "AudioSmith",
				Message: i18n.T("AudioSmith cannot open its library"),
				Detail: i18n.T("Your takes and settings are kept in a database in %s. It could not be opened: %v", dataDir, err) +
					"\n\n" + i18n.T("If a newer AudioSmith created it, use that version. Nothing was changed."),
				Buttons: []string{i18n.T("Quit"), i18n.T("Show the folder")},
			})
			if res.Button == 1 {
				mygo.Shell.OpenPath(dataDir)
			}
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
