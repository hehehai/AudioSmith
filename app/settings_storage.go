package main

// Settings → Storage (M7a): what takes room (by category, the models, the
// free space), clearing the caches, opening the folders, moving the data
// folder (storage_move.go) and the reset tiers: the look, all settings,
// everything.

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/family"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/oplog"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
	"github.com/hehehai/AudioSmith/internal/volume"
)

// storageState is the Storage page's state.
type storageState struct {
	dataHome string // the default data folder (location.json lives there); "" = the one in use
	logDir   string

	stReport      *storageReport
	stLoading     bool
	stOrphansBusy bool // cleaning up what only uninstalled apps used (storage_family.go)
	stLoc         dataLocation

	moving     bool
	moveDone   int64
	moveTotal  int64
	moveTo     string
	moveErr    string
	moveCancel context.CancelFunc
	moveStage  string // moveChecking, moveCopying, moveRollingBack

	resetAsk   string // "settings" | "everything": the confirmation shown
	resetText  string // typed confirmation
	resetModel bool   // erase the downloaded models too
	resetKeys  bool   // and the Keychain items
	// resetKeeps lists the models other ActNow apps may use, which
	// erasing keeps (eraseKeeps); "" when none.
	resetKeeps string
}

// storageReport is what takes room.
type storageReport struct {
	cats      []storageCat
	data      int64 // the data folder, all of it
	models    []storageCat
	modelsAll int64 // the model folder, all of it
	ours      int64 // catalogue models in it
	free      int64 // free space on the data folder's disk
	freeModel int64 // and on the model folder's
	// The ActNow family (storage_family.go): AudioSmith's models only it
	// uses and shared, and those only uninstalled apps used.
	usage       family.Usage
	orphans     int
	orphanBytes int64
}

// storageCat is a category of files.
type storageCat struct {
	id, title string
	bytes     int64
	dir       string // to open; "" = none
}

// Test seams: relaunching the app, choosing a folder.
var (
	appRelaunch   = func() { mygo.App.Relaunch() }
	chooseMoveDir = func(a *app, then func(string)) {
		a.openFile(mygo.OpenDialogOptions{Title: i18n.T("Move the data folder to…"),
			Directory: true, CreateDirectories: true, ButtonLabel: i18n.T("Move here")}, then)
	}
)

func (a *app) dataDir() string  { return a.lib.store.Dir() }
func (a *app) cacheDir() string { return filepath.Dir(a.lib.peaks.Dir) }

// home is the default data folder.
func (a *app) home() string {
	if a.dataHome != "" {
		return a.dataHome
	}
	return a.dataDir()
}

// diskFree is the space free for the user on path's disk (with APFS's
// purgeable space, as Finder shows: code review 1103 M-3; a variable:
// the snapshot tests pin it, snapshot_env_test.go).
var diskFree = func(path string) int64 { return max(volume.Free(path), 0) }

// dataCategories are the data folder's parts, by folder.
func dataCategories() []storageCat {
	return []storageCat{
		{id: "takes", title: i18n.T("Takes"), dir: "clips"},
		{id: "voices", title: i18n.T("Voices"), dir: "voices"},
		{id: "references", title: i18n.T("Unsaved voice clips"), dir: "references"},
		{id: "renders", title: i18n.T("Stories and audiobooks"), dir: "renders"},
		{id: "chunks", title: i18n.T("Audiobook chunk cache"), dir: "longform-chunks"},
		{id: "covers", title: i18n.T("Covers"), dir: "covers"},
		{id: "dubs", title: i18n.T("Dubs"), dir: "dubs"},
		{id: "transcripts", title: i18n.T("Transcripts"), dir: "transcripts"},
		{id: "dictation", title: i18n.T("Dictation recordings"), dir: "dictation"},
		{id: "workflows", title: i18n.T("Workflows"), dir: "workflows"},
		{id: "tools", title: i18n.T("Tools (ffmpeg, yt-dlp)"), dir: "tools"},
		{id: "agents", title: i18n.T("Agent files"), dir: "mcp"},
	}
}

// loadStorage measures the folders in the background.
func (a *app) loadStorage() {
	if a.stLoading {
		return
	}
	a.stLoading = true
	data, cache, logs, models := a.dataDir(), a.cacheDir(), a.logDir, modelCache(a.prefs)
	a.stLoc = readLocation(a.home())
	a.background(func() {
		ctx := context.Background()
		r := &storageReport{}
		var known int64
		for _, c := range dataCategories() {
			dir := filepath.Join(data, c.dir)
			c.bytes, _ = treeSize(ctx, dir, nil)
			c.dir = dir
			known += c.bytes
			r.cats = append(r.cats, c)
		}
		var db int64
		if ents, err := os.ReadDir(data); err == nil {
			for _, e := range ents {
				if strings.HasPrefix(e.Name(), sqlitestore.FileName) {
					if fi, err := e.Info(); err == nil {
						db += fi.Size()
					}
				}
			}
		}
		r.cats = append(r.cats, storageCat{id: "database", title: i18n.T("Library database"), bytes: db})
		r.data, _ = treeSize(ctx, data, nil)
		r.cats = append(r.cats, storageCat{id: "other", title: i18n.T("Other"), bytes: max(r.data-known-db, 0), dir: data})
		cb := cacheBytes(ctx, cache) // storage_clean.go
		r.cats = append(r.cats, storageCat{id: "caches", title: i18n.T("Caches"), bytes: cb, dir: cache})
		if logs != "" {
			lb, _ := treeSize(ctx, logs, nil)
			r.cats = append(r.cats, storageCat{id: "logs", title: i18n.T("Logs"), bytes: lb, dir: logs})
		}
		seen := map[string]bool{}
		for _, e := range catalog.Builtin().Entries {
			repos := []string{e.Repo}
			for _, x := range e.Aux {
				repos = append(repos, x.Repo)
			}
			var n int64
			for _, repo := range repos {
				if seen[repo] {
					continue
				}
				seen[repo] = true
				s, _ := treeSize(ctx, hub.RepoDir(models, repo), nil)
				n += s
			}
			if n > 0 {
				r.models = append(r.models, storageCat{id: e.ID, title: e.DisplayName(), bytes: n, dir: hub.RepoDir(models, e.Repo)})
				r.ours += n
			}
		}
		slices.SortFunc(r.models, func(x, y storageCat) int { return int(y.bytes>>20) - int(x.bytes>>20) })
		r.modelsAll, _ = treeSize(ctx, models, nil)
		r.free, r.freeModel = diskFree(data), diskFree(models)
		a.measureFamily(r, models) // storage_family.go
		a.post(func() { a.stReport, a.stLoading = r, false })
	})
}

// removePrevious deletes the folder the data was moved from.
func (a *app) removePrevious() {
	home, loc := a.home(), a.stLoc
	if loc.Previous == "" {
		return
	}
	a.background(func() {
		var err error
		if filepath.Clean(loc.Previous) == filepath.Clean(home) {
			err = removeDataExcept(home)
		} else {
			err = os.RemoveAll(loc.Previous)
		}
		loc.Previous = ""
		if err == nil {
			err = writeJSON(filepath.Join(home, locationFile), loc)
		}
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not remove it: %v", err))
			}
			a.stLoc = loc
			a.stReport = nil
		})
	})
}

// dismissMoveFailure forgets the last failed move.
func (a *app) dismissMoveFailure() {
	loc := a.stLoc
	loc.Failed = ""
	a.stLoc = loc
	home := a.home()
	a.background(func() { oplog.Err("storage.location.write", writeJSON(filepath.Join(home, locationFile), loc)) })
}

// resetLook restores the appearance and the language.
func (a *app) resetLook() {
	d := settings.Defaults()
	a.updateSettings(func(s *settings.Settings) { s.Appearance, s.General.Language = d.Appearance, d.General.Language })
	a.sideW, a.navOpen = 0, nil
	a.toast(i18n.T("The look is back to its defaults"))
}

// resetSettings restores every setting (the setup stays done; keys stay
// in the Keychain).
func (a *app) resetSettings() {
	a.updateSettings(func(s *settings.Settings) {
		*s = settings.Defaults()
		s.Setup.Done = true
	})
	a.sideW, a.navOpen = 0, nil
	a.toast(i18n.T("Every setting is back to its default"))
}

// keychainAccounts are the Keychain items AudioSmith may have saved.
func (a *app) keychainAccounts() []string {
	acc := []string{"huggingface-token", "api.key", "mt.deepl", "mt.google", "mt.microsoft"}
	for _, p := range a.prefs.LLM.Providers {
		acc = append(acc, "llm."+p.ID)
	}
	for _, p := range []string{"openai", "anthropic", "gemini", "openrouter", "groq", "deepseek", "mistral", "together"} {
		acc = append(acc, "llm."+p)
	}
	return acc
}

// eraseAll removes the models (when asked) and the Keychain items (when
// asked) now, then restarts: the start erases the data, the caches and
// the logs (storage_move.go).
func (a *app) eraseAll() {
	if len(a.activeJobs()) > 0 {
		a.toast(i18n.T("Wait for the jobs in progress to finish, or cancel them, first."))
		return
	}
	models, keys := a.resetModel, a.resetKeys
	cache, home, logs := modelCache(a.prefs), a.home(), a.logDir
	accounts := a.keychainAccounts()
	a.resetAsk = ""
	stopAPI := a.apiStopper()
	fam := a.hubClient().Options().Family
	a.background(func() {
		if stopAPI != nil {
			stopAPI()
		}
		if models {
			// Not what other ActNow apps may use (spec §7.6 step 3).
			freed, kept, err := hub.RemoveLeftovers(context.Background(), cache, catalogRepos(), fam)
			a.familyErase(cache) // family_app.go
			log.Printf("erase: models freed %s, kept %d, err %v", humanBytes(freed), len(kept), err)
		}
		if keys {
			for _, acc := range accounts {
				hub.Secret(acc, "").Set("")
			}
			a.forgetFamilyKeys() // family_keys.go: shared keys stay for the other apps
		}
		err := writeJSON(filepath.Join(home, resetFile), pendingReset{Everything: true, Also: []string{a.cacheDir(), logs}})
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not erase: %v", err))
				return
			}
			appRelaunch()
		})
	})
}

// storageSettings is Settings → Storage.
func (a *app) storageSettings() {
	if a.stReport == nil && !a.stLoading {
		a.loadStorage()
	}
	a.stDataGroup()
	a.stRoomGroup(a.stReport)
	a.stModelsGroup(a.stReport)
	a.stResetGroup()
}

// stMuted is a muted line of Storage.
func stMuted(s string) {
	c := ui.Current()
	t := curTheme(c)
	ui.Text(s).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
}

// stOpen is an Open button that shows dir in the Finder (none without a
// folder or a window).
func (a *app) stOpen(key, dir string) {
	if dir != "" && a.win != nil {
		uiButton(i18n.T("Open")).Key(key).OnClick(func() {
			defer a.bump()
			mygo.Shell.OpenPath(dir)
		})
	}
}

// stDataGroup is Storage's data folder: where it is, Move, and what a
// move left behind.
func (a *app) stDataGroup() {
	settingGroup(i18n.T("Data folder"), func() {
		settingRow("st-data", shortPath(a.dataDir()), i18n.T("Your library: takes, voices, projects, dubs, transcripts and the database."), func() {
			a.stOpen("st-open-data", a.dataDir())
			uiButton(i18n.T("Move")).Key("st-move").Disabled(a.moving).OnClick(func() {
				defer a.bump()
				chooseMoveDir(a, a.startMove)
			})
		})
		if l := a.stLoc; l.Previous != "" {
			settingRowNote("st-prev", i18n.T("The previous data folder is still there"), shortPath(l.Previous), func() {
				uiButton(i18n.T("Remove it")).Key("st-prev-rm").OnClick(func() {
					defer a.bump()
					a.removePrevious()
				})
			})
		}
		if l := a.stLoc; l.Failed != "" {
			settingRowNote("st-failed", i18n.T("The last move did not happen"), l.Failed, func() {
				uiButton(i18n.T("Dismiss")).Key("st-failed-ok").OnClick(func() {
					defer a.bump()
					a.dismissMoveFailure()
				})
			})
		}
		if a.moveErr != "" {
			settingNote("st-move-err", a.moveErr).Style(style.TextColor(style.Palette.Danger))
		}
	})
}

// stRoomGroup is what takes room in the data folder (r nil: measuring).
func (a *app) stRoomGroup(r *storageReport) {
	c := ui.Current()
	t := c.Theme()
	settingGroupBlock(i18n.T("What takes room"), "st-room", func() {
		if r == nil {
			ui.Row().Style(style.Gap(px(t, 8))).Children(func() {
				ui.Spinner()
				stMuted(i18n.T("Measuring…"))
			})
		} else {
			stMuted(i18n.T("Data folder: %s · free on its disk: %s", humanBytes(r.data), humanBytes(r.free)))
			ui.Box().Key("st-cats").Style(style.Columns(style.Tracks(style.Fr(1), style.Fixed(px(t, 90)), style.Fixed(px(t, 80)))), style.GapX(px(t, 12)), style.GapY(px(t, 6))).Children(func() {
				for _, cat := range r.cats {
					ui.Text(cat.title)
					ui.Text(humanBytes(cat.bytes)).Style(style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
					ui.Row().Key("cat-" + cat.id).Children(func() {
						if !a.stClearButton(cat) { // storage_clean.go
							a.stOpen("open", cat.dir)
						}
					})
				}
			})
			stMuted(i18n.T("Caches are rebuilt when needed: waveforms, rendered chunks, voice previews."))
			stMuted(i18n.T("A dub frees its working files (the decoded audio, the separated stems) a week after its last export; they are made again when needed."))
		}
	})
}

// stModelsGroup is the model folder, its Time Machine switch and
// AudioSmith's models in it.
func (a *app) stModelsGroup(r *storageReport) {
	c := ui.Current()
	t := c.Theme()
	settingGroup(i18n.T("Models"), func() {
		shared := i18n.T("Change it in Settings → Models & network.")
		if len(a.famOthers) > 0 {
			shared = i18n.T("Shared by all ActNow apps. Change it in Settings → Models & network.") // spec §7.10.2
		}
		settingRow("st-models", shortPath(modelCache(a.prefs)), shared, func() {
			a.stOpen("st-open-models", modelCache(a.prefs))
		})
		if fam := a.lib.fam; fam != nil {
			// Time Machine (family spec §7.12): the family's models.backup,
			// off by default.
			on := fam.Backup()
			hint := i18n.T("Models can be downloaded again, so Time Machine leaves them out.")
			if len(a.famOthers) > 0 {
				hint = i18n.T("Models can be downloaded again, so Time Machine leaves them out. Applies to all ActNow apps.")
			}
			settingRow("st-models-backup", i18n.T("Back up models with Time Machine"), hint, func() {
				ui.Switch(localPtr(&on), "").Key("st-models-backup-switch").OnChange(func() {
					a.pullPtr(&on)
					defer a.bump()
					go func(on bool) {
						if err := fam.SetBackup(context.Background(), on); err != nil {
							log.Printf("family: Time Machine: %v", err)
						}
					}(on)
				})
			})
		}
		if r != nil {
			settingBlock("st-models-use", func() {
				stMuted(i18n.T("AudioSmith's models: %s of %s in the folder · free on its disk: %s", humanBytes(r.ours), humanBytes(r.modelsAll), humanBytes(r.freeModel)))
				ui.Box().Key("st-models-list").Style(style.Columns(style.Tracks(style.Fr(1), style.Fixed(px(t, 90)))), style.GapX(px(t, 12)), style.GapY(px(t, 4))).Children(func() {
					for i, m := range r.models {
						if i >= 8 {
							break
						}
						ui.Text(m.title).Style(style.FontSize(px(t, 12)))
						ui.Text(humanBytes(m.bytes)).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
					}
				})
			})
			a.familyStorage(r) // storage_family.go
		}
	})
}

// stResetGroup is Reset: the look, the settings, everything.
func (a *app) stResetGroup() {
	settingGroup(i18n.T("Reset"), func() {
		settingRow("st-reset-look", i18n.T("Reset the look"), i18n.T("Theme, colours, size, sidebar and language."), func() {
			uiButton(i18n.T("Reset")).Key("st-reset-look").OnClick(func() {
				defer a.bump()
				a.resetLook()
			})
		})
		settingRow("st-reset-settings", i18n.T("Reset all settings"), i18n.T("Every setting goes back to its default. Your library, models and saved keys stay."), func() {
			uiButton(i18n.T("Reset")).Key("st-reset-settings").OnClick(func() {
				defer a.bump()
				a.resetAsk = "settings"
			})
		})
		settingRow("st-erase", i18n.T("Erase everything"), i18n.T("Deletes your library (takes, voices, projects, dubs, transcripts), settings, caches and logs, then restarts AudioSmith as new."), func() {
			uiButton(i18n.T("Erase")).Key("st-erase").OnClick(func() {
				defer a.bump()
				a.resetAsk, a.resetText = "everything", ""
				a.eraseKeeps()
			})
		})
	})
}

// storageDialogs are the confirmations and the move's progress, mounted
// persistently from shell.go so bumps inside them never replay enter motion.
func (a *app) storageDialogs() {
	c := ui.Current()
	resetSig, eraseSig, movingSig := ui.NewSignal(a.resetAsk == "settings"), ui.NewSignal(a.resetAsk == "everything"), ui.NewSignal(a.moving)
	syncSig := func(sig *ui.Signal[bool], want bool) {
		if sig.Peek() != want {
			sig.Set(want)
		}
	}
	ui.Watch(a.rev.Get, func(_, _ int) {
		syncSig(resetSig, a.resetAsk == "settings")
		syncSig(eraseSig, a.resetAsk == "everything")
		syncSig(movingSig, a.moving)
	})
	watchReset := func(sig *ui.Signal[bool], kind string) {
		ui.Watch(sig.Get, func(v, was bool) {
			if was && !v && a.resetAsk == kind {
				a.resetAsk = ""
				a.bumpLater()
			}
		})
	}
	watchReset(resetSig, "settings")
	watchReset(eraseSig, "everything")
	modalDialog(resetSig, func(panel ui.Element) {
		panel.Key("st-reset-dialog")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if a.resetAsk != "settings" {
				return
			}
			t := c.Theme()
			ui.Text(i18n.T("Reset all settings?")).Style(style.FontWeight(style.Bold))
			ui.Text(i18n.T("Every setting goes back to its default. Your library, models and saved keys stay.")).Style(style.Width(px(t, 380)))
			ui.Row().Style(style.Gap(px(t, 8)), style.Justify(style.End)).Children(func() {
				uiButton(i18n.T("Cancel")).Key("st-ask-cancel").AutoFocus().OnClick(func() {
					a.resetAsk = ""
					resetSig.Set(false)
					a.bump()
				})
				uiButton(i18n.T("Reset the settings")).Key("st-ask-ok").OnClick(func() {
					a.resetAsk = ""
					resetSig.Set(false)
					a.resetSettings()
					a.bump()
				})
			})
		})
	})
	modalDialog(eraseSig, func(panel ui.Element) {
		panel.Key("st-erase-dialog")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if a.resetAsk != "everything" {
				return
			}
			t := c.Theme()
			ui.Text(i18n.T("Erase everything?")).Style(style.FontWeight(style.Bold))
			ui.Text(i18n.T("This deletes your takes, voices, projects, stories, audiobooks, dubs, transcripts and workflows, every setting, the caches and the logs. It cannot be undone. AudioSmith restarts as on its first day.")).Style(style.Width(px(t, 420)))
			ui.Checkbox(usePtr(a, &a.resetModel), i18n.T("Also delete the models AudioSmith downloaded")).Key("st-erase-models")
			if a.resetModel && a.resetKeeps != "" {
				ui.Text(a.resetKeeps).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted), style.Width(px(t, 420)))
			}
			ui.Checkbox(usePtr(a, &a.resetKeys), i18n.T("Also delete the tokens and keys saved in the Keychain")).Key("st-erase-keys")
			ui.Text(i18n.T("Type DELETE to confirm.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			eraseText := usePtr(a, &a.resetText)
			uiTextInput(eraseText).Placeholder("DELETE").Key("st-erase-text").Style(style.Width(px(t, 200))).Label(i18n.T("Type DELETE to confirm."))
			ui.Row().Style(style.Gap(px(t, 8)), style.Justify(style.End)).Children(func() {
				uiButton(i18n.T("Cancel")).Key("st-erase-cancel").AutoFocus().OnClick(func() {
					a.resetAsk = ""
					eraseSig.Set(false)
					a.bump()
				})
				uiButton(i18n.T("Erase and restart")).Key("st-erase-ok").Disabled(func() bool {
					return strings.TrimSpace(eraseText.Get()) != "DELETE"
				}).OnClick(func() {
					defer a.bump()
					a.eraseAll()
				})
			})
		})
	})
	modalDialogBase(movingSig, func(backdrop, panel ui.Element) {
		panel.Key("st-move-dialog").Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				return style.Of(
					style.Width(px(t, 440)),
					style.Radius(px(t, radiusDialog)),
					style.Background(style.Palette.Background),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Padding(px(t, 20)),
				)
			}),
			modalMotion(),
		).Label(i18n.T("Moving the data folder"))
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if !a.moving {
				return
			}
			t := c.Theme()
			ui.Column().Style(style.Gap(px(t, 10))).Children(func() {
				ui.Text(i18n.T("Moving the data folder")).Style(style.FontWeight(style.Bold))
				ui.Text(i18n.T("Copying to %s. AudioSmith restarts when the copy is checked, and finishes the move as it starts.", shortPath(a.moveTo))).Style(style.FontSize(px(t, 12)))
				frac := 0.0
				if a.moveTotal > 0 {
					frac = float64(a.moveDone) / float64(a.moveTotal)
				}
				if a.moveStage == moveCopying || a.moveStage == "" {
					ui.ProgressBar(frac)
				} else {
					ui.ProgressBar(-1)
				}
				status := fmt.Sprintf("%s / %s", humanBytes(a.moveDone), humanBytes(a.moveTotal))
				switch a.moveStage {
				case moveChecking:
					status = i18n.T("Measuring the data folder…")
				case moveRollingBack:
					status = i18n.T("Removing the partial copy…")
				}
				ui.Text(status).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Justify(style.End)).Children(func() {
					uiButton(i18n.T("Cancel")).Key("st-move-cancel").Disabled(a.moveCancel == nil).OnClick(func() {
						defer a.bump()
						if a.moveCancel != nil {
							a.moveCancel()
						}
					})
				})
			})
		})
	})
}
