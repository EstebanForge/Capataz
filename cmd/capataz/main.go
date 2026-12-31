package main

import (
	"context"
	"fmt"
	"log"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/icons"
	"github.com/EstebanForge/Capataz/internal/mods"
	"github.com/EstebanForge/Capataz/internal/services"
)

type serviceEntry struct {
	// spec is owned by the main thread; runtime.UpdateSpec refreshes the
	// reactive name and disabled signals.
	spec     services.Spec
	session  *mygo.Session
	view     serviceView
	viewGen  uint64
	icon     *ui.Signal[ui.ImageSource]
	iconGray *ui.Signal[ui.ImageSource]
	title    *ui.Signal[string]
	name     *ui.Signal[string]
	disabled *ui.Signal[bool]
	// configError holds the setup problem that prevents the Service from
	// loading (empty when the URL resolves).
	configError    *ui.Signal[string]
	url            *ui.Signal[string]
	unread         *ui.Signal[int]
	suspended      *ui.Signal[bool]
	crashed        *ui.Signal[bool]
	muted          *ui.Signal[bool]
	audible        *ui.Signal[bool]
	pid            *ui.Signal[int]
	rssKB          *ui.Signal[int64]
	lastActiveAt   time.Time
	layoutGen      uint64
	quick          *ui.Signal[int]
	origin         *services.OriginMatcher
	sessionState   []byte
	iconLoading    bool
	adblockOn      bool
	suspendPending bool
	suspendFailed  bool
	authChain      bool
	lifecycle      serviceLifecycle
}

func (e *serviceEntry) applyLifecycle(ev serviceLifecycleEvent) {
	if e == nil {
		return
	}
	next, err := e.lifecycle.TransitionTo(ev)
	if err != nil {
		log.Printf("service=%s event=lifecycle_ignored cur=%s ev=%s err=%v", e.spec.ID, e.lifecycle.State(), ev, err)
		return
	}
	e.suspended.Set(next == serviceSuspended)
	e.crashed.Set(next == serviceCrashed)
}

type capatazApp struct {
	win             *mygo.Window
	tray            *mygo.Tray
	trayHost        *ui.Signal[trayHostState]
	trayProbeCancel context.CancelFunc
	bridge          *mods.Bridge
	notifications   *webNotificationHub
	appCfg          services.AppConfig
	runtime         *serviceRuntime
	catalog         *serviceCatalog
	adblock         *adblockController
	cmdHeld         *ui.Signal[bool]
	menuServices    []*mygo.MenuItem
	aboutOpen       *ui.Signal[bool]
	switcher        *switcherState
	panelMode       *ui.Signal[panelMode]
	panels          *panelState
	userAgent       string
	navigated       *ui.Signal[int]
	status          *ui.Signal[string]
	quitting        bool
	iconLoader      func(*serviceEntry, services.Spec)
	globalModsMu    sync.Mutex
	globalModsKey   string
	globalModsReady bool
	globalMods      []*mods.Mod
	modCacheMu      sync.Mutex
	modCache        map[string]modCacheEntry
}

type modCacheEntry struct {
	mod *mods.Mod
	err error
}

func newCapatazApp(specs []services.Spec, cfg services.AppConfig) *capatazApp {
	app := &capatazApp{
		appCfg:    cfg,
		adblock:   newAdblockController(),
		panelMode: ui.NewSignal(panelService),
		userAgent: cfg.EffectiveUserAgent(),
		navigated: ui.NewSignal(0),
		cmdHeld:   ui.NewSignal(false),
		aboutOpen: ui.NewSignal(false),
		status:    ui.NewSignal("Ready"),
		trayHost:  ui.NewSignal(trayHostUnknown),
		modCache:  make(map[string]modCacheEntry),
	}
	app.runtime = newServiceRuntime(specs, runtimeDeps{
		Views:   windowViewFactory{win: func() *mygo.Window { return app.win }},
		Adblock: app.adblock,
		Bridge: func() modBridge {
			if app.bridge == nil {
				return nil
			}
			return app.bridge
		},
		GlobalPreload:   app.buildGlobalModsPreload,
		Status:          func(msg string) { app.status.Set(msg) },
		RunOnMain:       mygo.RunOnMain,
		Now:             time.Now,
		AdBlockEnabled:  func() bool { return app.appCfg.AdBlockEnabled() },
		IdleSuspendMins: func() int { return app.appCfg.IdleSuspendMinutes },
		ZoomPercent:     func() int { return app.appCfg.EffectiveZoomPercent() },
		UserAgent:       func() string { return app.userAgent },
		OnActivated: func() {
			app.panelMode.Set(panelService)
			app.syncTrayProbe()
		},
		OnUnreadChanged: app.updateTraySummary,
		OnUnloaded: func(serviceID string) {
			if app.notifications != nil {
				app.notifications.clearService(serviceID)
			}
		},
		OnNavigated: func() {
			app.navigated.Update(func(n int) int { return n + 1 })
		},
		OpenExternal: func(target string) { _ = mygo.Shell.OpenExternal(target) },
		ParentWindow: func() *mygo.Window { return app.win },
		CanLoad:      func() bool { return app.win != nil && !app.quitting },
		SyncHiddenResize: func(view serviceView) {
			if mv, ok := view.(mygoView); ok {
				syncHiddenWebViewResize(mv.WebView)
			}
		},
	})
	app.notifications = newWebNotificationHub(app)
	app.catalog = newServiceCatalog(app.runtime)
	app.panels = newPanelState(app.runtime.Snapshot(), cfg, app.runtime.RailEntries())
	app.switcher = newSwitcherState()
	app.iconLoader = app.loadIcon
	return app
}

func (a *capatazApp) updateTraySummary() {
	if a.tray == nil {
		return
	}
	total := 0
	for _, e := range a.runtime.Snapshot() {
		total += e.unread.Peek()
	}
	if total > 0 {
		a.tray.SetToolTip(fmt.Sprintf("Capataz (%d unread)", total))
		a.tray.SetTitle(fmt.Sprintf("%d", total))
		return
	}
	a.tray.SetToolTip("Capataz")
	a.tray.SetTitle("")
}

func (a *capatazApp) canNav(fn func(*mygo.Page) bool) func() bool {
	return func() bool {
		a.navigated.Get()
		return a.runtime.CanNav(fn)
	}
}

func initial(name string) string {
	for _, r := range name {
		if r != ' ' {
			return strings.ToUpper(string(r))
		}
	}
	return "?"
}

func (a *capatazApp) startLoadIcon(e *serviceEntry) {
	if a.iconLoader == nil || e == nil || e.iconLoading {
		return
	}
	e.iconLoading = true
	spec := e.spec
	go a.iconLoader(e, spec)
}

func (a *capatazApp) loadIcon(e *serviceEntry, spec services.Spec) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := icons.FetchShadowed(ctx, spec.ID, spec.ResolvedURL())
	if err != nil {
		log.Printf("service=%s event=icon_missing err=%v", spec.ID, err)
		mygo.RunOnMain(func() { e.iconLoading = false })
		return
	}
	// Re-encoding the PNG is too slow for the UI thread.
	grayData, grayErr := icons.Grayscale(data)
	mygo.RunOnMain(func() {
		e.iconLoading = false
		src, err := ui.DecodeImage(data)
		if err != nil {
			log.Printf("service=%s event=icon_decode err=%v", spec.ID, err)
			return
		}
		// Gray first, so a suspended Service never flashes the color icon.
		if grayErr != nil {
			log.Printf("service=%s event=icon_gray_error err=%v", spec.ID, grayErr)
		} else if graySrc, err := ui.DecodeImage(grayData); err != nil {
			log.Printf("service=%s event=icon_gray_decode err=%v", spec.ID, err)
		} else {
			e.iconGray.Set(graySrc)
		}
		e.icon.Set(src)
		log.Printf("service=%s event=icon_loaded bytes=%d", spec.ID, len(data))
	})
}

func (e *serviceEntry) displayIcon() ui.ImageSource {
	if e.suspended.Get() {
		if gray := e.iconGray.Get(); gray != nil {
			return gray
		}
	}
	return e.icon.Get()
}

func (a *capatazApp) iconButton(e *serviceEntry) {
	ui.Row().Style(railSlotSt).Children(func() {
		ui.Show(func() bool { return a.runtime.ActiveID().Get() == e.spec.ID }, func() {
			ui.Box().Style(activeBarSt)
		})
		ui.Box().Style(iconWrapSt).Children(func() {
			ui.Box().Focusable().Role(ui.RoleButton).
				Label(func() string { return e.name.Get() }).
				Tooltip(func() string { return e.name.Get() }).
				TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 10}).
				Style(s.Dynamic(func() s.Attr {
					if a.runtime.ActiveID().Get() == e.spec.ID {
						return iconButtonActiveSt
					}
					return iconButtonSt
				})).
				OnClick(func() { a.runtime.Activate(e) }).
				Children(func() {
					ui.Show(func() bool { return e.icon.Get() != nil }, func() {
						ui.Image(e.displayIcon).Style(s.Width(30), s.Height(30))
					}, func() {
						ui.Text(func() string { return initial(e.name.Get()) }).Style(s.FontSize(16), s.FontWeight(s.Bold), s.Dynamic(func() s.Attr {
							if e.suspended.Get() {
								return s.Opacity(0.45)
							}
							return s.Opacity(1)
						}))
					})
				})
			ui.Show(func() bool { return a.cmdHeld.Get() && a.quickIndex(e) > 0 }, func() {
				ui.Box().Style(quickBadgeSt).PassThrough(true).Children(func() {
					ui.Text(func() string { return quickLabel(a.quickIndex(e)) }).Style(quickBadgeTextSt)
				})
			})
			ui.Show(func() bool { return e.unread.Get() > 0 }, func() {
				ui.Row().Style(smallBadgeSt).Children(func() {
					ui.Textf("%d", e.unread).Style(smallBadgeTextSt)
				})
			})
		})
	})
}

func (a *capatazApp) openAbout() {
	a.aboutOpen.Set(true)
}

func (a *capatazApp) aboutDialog() {
	ui.Dialog(a.aboutOpen, func(panel ui.Element) {
		panel.Style(dialogCardSt).Children(func() {
			title := "Capataz"
			if v := strings.TrimSpace(mygo.App.Version()); v != "" {
				title += " " + v
			}
			ui.Text("About Capataz").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Text("Desktop container for isolated web Services.").Style(mutedSt)
			ui.Text("MIT OR Apache-2.0").Style(metaSt)
			ui.Text("https://github.com/EstebanForge/Capataz").Style(metaSt)
			ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.ButtonBase().Style(primaryBtnSt).OnClick(func() {
					a.aboutOpen.Set(false)
				}).Children(func() { ui.Text("Close") })
			})
		})
	})
}

func (a *capatazApp) loadMod(serviceID string) (*mods.Mod, error) {
	a.modCacheMu.Lock()
	if entry, ok := a.modCache[serviceID]; ok && entry.mod != nil && entry.err == nil {
		a.modCacheMu.Unlock()
		return entry.mod, nil
	}
	a.modCacheMu.Unlock()
	m, err := mods.LoadForService(serviceID)
	if err == nil && m != nil {
		a.modCacheMu.Lock()
		if a.modCache == nil {
			a.modCache = make(map[string]modCacheEntry)
		}
		a.modCache[serviceID] = modCacheEntry{mod: m}
		a.modCacheMu.Unlock()
	}
	return m, err
}

func (a *capatazApp) resetModCaches() {
	a.modCacheMu.Lock()
	a.modCache = make(map[string]modCacheEntry)
	a.modCacheMu.Unlock()
	a.globalModsMu.Lock()
	a.globalModsReady = false
	a.globalModsKey = ""
	a.globalMods = nil
	a.globalModsMu.Unlock()
}

func (a *capatazApp) buildGlobalModsPreload(serviceURL string) string {
	ids := a.appCfg.GlobalMods
	if len(ids) == 0 {
		return ""
	}
	host := ""
	if u, err := neturl.Parse(serviceURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	key := strings.Join(ids, "\x00")
	a.globalModsMu.Lock()
	if !a.globalModsReady || a.globalModsKey != key {
		loaded := make([]*mods.Mod, 0, len(ids))
		for _, rawID := range ids {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			m, err := a.loadMod(id)
			if err != nil {
				log.Printf("global_mod=%s event=mod_error err=%v", id, err)
				continue
			}
			if m == nil {
				log.Printf("global_mod=%s event=mod_missing", id)
				continue
			}
			if len(m.Manifest.Capabilities) > 0 || len(m.Manifest.Secrets) > 0 || len(m.Manifest.InjectSecrets) > 0 {
				log.Printf("global_mod=%s event=mod_skipped reason=requires_bridge", id)
				continue
			}
			loaded = append(loaded, m)
		}
		a.globalMods = loaded
		a.globalModsKey = key
		a.globalModsReady = true
	}
	base := a.globalMods
	a.globalModsMu.Unlock()
	loaded := make([]*mods.Mod, 0, len(base))
	for _, m := range base {
		if len(m.Manifest.Hosts) > 0 && !m.HostAllowed(host) {
			continue
		}
		loaded = append(loaded, m)
	}
	return mods.BuildGlobalPreloadScript(loaded)
}

func (a *capatazApp) sidebar(bar ui.Reader[ui.TitleBar]) {
	ui.Column().DragWindow().Style(sidebarSt, s.Dynamic(func() s.Attr {
		b := bar.Get()
		top := float32(12)
		width := float32(68)
		if b.Left > 0 {
			top = max(top, b.Bottom+10)
			width = max(width, b.Left+b.ControlsLeft)
		}
		return s.Of(s.Width(width), s.Padding(top, 0, 12, 0))
	})).Children(func() {
		ui.For(a.runtime.RailEntries(), func(e *serviceEntry) string { return e.spec.ID }, func(entry *serviceEntry) {
			ui.Show(func() bool { return !entry.disabled.Get() }, func() {
				a.iconButton(entry)
			})
		})
		ui.Spacer()
		ui.Box().Focusable().Role(ui.RoleButton).
			Label("Menu").
			Tooltip("Menu").
			TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 10}).
			Style(gearButtonSt).
			PopoverMenuButton(func(m *ui.Menu) {
				m.Style(menuPanelSt)
				m.Item("Services").OnClick(func() { a.openServices() })
				m.Item("Settings").OnClick(func() { a.openSettings() })
				m.Item("Check for Updates…").OnClick(updater.CheckForUpdates)
				m.Separator()
				m.Item("About Capataz").OnClick(func() { a.openAbout() })
			}).
			Children(func() {
				ui.Icon(gearSVG).Style(s.Width(20), s.Height(20))
			})
	})
}

func (a *capatazApp) view() {
	ui.Current().SetTheme(capatazTheme())
	watchUIModifiers(a)
	a.registerShortcuts()
	bar := ui.Current().TitleBar()
	ui.Row().Style(fillStyle).Children(func() {
		a.sidebar(bar)

		ui.Column().Style(contentShellSt).Children(func() {
			ui.Column().Style(contentSt).Children(func() {
				ui.Show(func() bool { return a.panelMode.Get() == panelServices }, func() {
					a.panelHeader("Services & Mods", func() {
						ui.ButtonBase().Style(primaryBtnSt).OnClick(func() {
							a.panels.resetAddDialog()
							a.panels.addOpen.Set(true)
						}).Children(func() { ui.Text("+ Add Service") })
					})
				})
				ui.Show(func() bool { return a.panelMode.Get() == panelSettings }, func() {
					a.panelHeader("Settings", nil)
				})
				ui.Row().DragWindow().Hidden(func() bool { return a.panelMode.Get() != panelService }).Style(toolbarSt, s.Dynamic(func() s.Attr {
					b := bar.Get()
					right := float32(12)
					if b.Right > 0 {
						right = max(right, b.Right)
					}
					return s.Padding(8, right, 8, 12)
				})).Children(func() {
					ui.ButtonBase().Label("Back").Tooltip("Back").
						Style(toolIconBtnSt).
						Disabled(func() bool { return !a.canNav((*mygo.Page).CanGoBack)() }).
						OnClick(func() { a.runtime.DoActive((*mygo.Page).GoBack) }).
						Children(func() {
							ui.Icon(backSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Label("Forward").Tooltip("Forward").
						Style(toolIconBtnSt).
						Disabled(func() bool { return !a.canNav((*mygo.Page).CanGoForward)() }).
						OnClick(func() { a.runtime.DoActive((*mygo.Page).GoForward) }).
						Children(func() {
							ui.Icon(forwardSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Label("Reload").Tooltip("Reload").
						Style(toolIconBtnSt).
						OnClick(a.runtime.ReloadActive).
						Children(func() {
							ui.Icon(reloadSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Style(toolBtnSt).OnClick(func() { a.runtime.ToggleMute(a.runtime.ActivePeek()) }).Children(func() {
						ui.Icon(func() *ui.SVG {
							e := a.runtime.Active()
							if e != nil && e.muted.Get() {
								return unmuteSVG
							}
							return muteSVG
						}).Style(s.Width(14), s.Height(14))
						ui.Text(func() string {
							e := a.runtime.Active()
							if e != nil && e.muted.Get() {
								return "Unmute"
							}
							return "Mute"
						})
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(func() { a.runtime.ToggleSuspend(a.runtime.ActivePeek()) }).Children(func() {
						ui.Icon(func() *ui.SVG {
							e := a.runtime.Active()
							if e != nil && e.suspended.Get() {
								return playSVG
							}
							return pauseSVG
						}).Style(s.Width(14), s.Height(14))
						ui.Text(func() string {
							e := a.runtime.Active()
							if e != nil && e.suspended.Get() {
								return "Resume"
							}
							return "Suspend"
						})
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(func() { a.runtime.DoActive((*mygo.Page).ToggleDevTools) }).Children(func() {
						ui.Icon(devToolsSVG).Style(s.Width(14), s.Height(14))
						ui.Text("DevTools")
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
						e := a.runtime.ActivePeek()
						if e == nil {
							return
						}
						target := e.url.Peek()
						if target == "" {
							return
						}
						mygo.Clipboard.WriteText(target)
						a.status.Set("Copied URL")
					}).Children(func() {
						ui.Icon(copySVG).Style(s.Width(14), s.Height(14))
						ui.Text("Copy URL")
					})
					ui.Spacer()
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Box().Style(serviceDotSt)
						ui.Text(func() string {
							e := a.runtime.Active()
							if e == nil {
								return ""
							}
							return e.name.Get()
						}).Style(serviceTitleSt)
					})
				})

				ui.Show(func() bool { return a.panelMode.Get() == panelServices }, a.servicesPanel)
				ui.Show(func() bool { return a.panelMode.Get() == panelSettings }, a.settingsPanel)
				ui.Column().Hidden(func() bool { return a.panelMode.Get() != panelService }).Style(webviewWrapSt).Children(func() {
					ui.Show(func() bool {
						e := a.runtime.Active()
						return e != nil && e.configError.Get() != ""
					}, a.serviceSetupError)
					ui.Show(func() bool {
						e := a.runtime.Active()
						return e == nil || e.configError.Get() == ""
					}, func() {
						ui.For(a.runtime.Loaded(), func(e *serviceEntry) string { return loadedRowKey(a.runtime, e) }, func(e *serviceEntry) {
							ui.WebView(a.runtime.NativeView(e)).Style(webviewSt).Hidden(func() bool {
								return a.runtime.ActiveID().Get() != e.spec.ID
							})
						})
					})
				})

				ui.Row().Style(statusBarSt).Children(func() {
					ui.Text(func() string {
						e := a.runtime.Active()
						if e == nil {
							return ""
						}
						return formatStatusLeft(e.pid.Get(), e.rssKB.Get(), e.url.Get())
					}).Style(metaSt)
					ui.Spacer()
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Box().Style(statusDotSt)
						ui.Text(a.status).Style(metaSt)
					})
				})
			})
		})
		a.aboutDialog()
		a.quickSwitcherDialog()
	})
}

// serviceSetupError fills the service view with the setup problem when the
// active Service cannot load, so the fix is visible without the status bar.
func (a *capatazApp) serviceSetupError() {
	ui.Column().Style(setupErrorSt).Children(func() {
		ui.Column().Style(setupErrorCardSt).Children(func() {
			ui.Text(func() string {
				e := a.runtime.Active()
				if e == nil {
					return ""
				}
				return e.name.Get() + " needs setup"
			}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Hex("#dedcdc")))
			ui.Text(func() string {
				e := a.runtime.Active()
				if e == nil {
					return ""
				}
				return e.configError.Get()
			}).Style(s.FontSize(13), s.TextColor(s.Hex("#fed7a5")))
			ui.Text(func() string {
				e := a.runtime.Active()
				if e == nil {
					return ""
				}
				return "URL template: " + e.spec.URL
			}).Style(metaSt)
			ui.Text("Open Services & Mods to fill in the missing option, or edit services.json and restart Capataz.").Style(mutedSt)
			ui.Row().Style(s.Justify(s.Center)).Children(func() {
				ui.ButtonBase().Style(primaryBtnSt).OnClick(func() { a.openServices() }).Children(func() {
					ui.Text("Open Services & Mods")
				})
			})
		})
	})
}

func (a *capatazApp) setupTray() {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "Show Capataz",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if a.win != nil {
					a.win.Show()
					a.win.Focus()
				}
			},
		},
		{
			Label: "Hide Window",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if a.win != nil {
					a.win.Hide()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			Label: "Check for Updates…",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				updater.CheckForUpdates()
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			Label: "Quit",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				mygo.App.Quit()
			},
		},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "capataz-spike",
		Icon:           trayIconPNG(),
		IconIsTemplate: true,
		ToolTip:        "Capataz",
		Menu:           menu,
	})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	tray.OnClick(func() {
		if a.win == nil {
			return
		}
		if a.win.IsVisible() {
			a.win.Hide()
			return
		}
		a.win.Show()
		a.win.Focus()
	})
	a.tray = tray
}

func formatStatusLeft(pid int, svcRSSKB int64, rawURL string) string {
	short := services.ShortURL(rawURL, 64)
	if pid > 0 {
		pidText := fmt.Sprintf("PID %d", pid)
		if svcRSSKB > 0 {
			pidText = fmt.Sprintf("%s (%s)", pidText, services.FormatMB(svcRSSKB))
		}
		return fmt.Sprintf("%s | %s", pidText, short)
	}
	return short
}

func loadedRowKey(r *serviceRuntime, e *serviceEntry) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s#%d", e.spec.ID, r.ViewKey(e))
}

func serviceOrigin(rawURL string) string {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

func main() {
	mygo.App.SetName("Capataz")
	setDMABUFRenderer()
	mygo.Use(updater.Plugin)
	specs, cfgErr := services.Load()
	if cfgErr != nil {
		log.Printf("services config: %v", cfgErr)
	}
	appCfg, appCfgErr := services.LoadAppConfig()
	if appCfgErr != nil {
		log.Printf("app config: %v", appCfgErr)
	}
	mygo.Theme.SetSource(mygo.ThemeDark)
	app := newCapatazApp(specs, appCfg)
	mygo.BindAs("capatazui", &shortcutAPI{app: app})
	if cfgDir, err := os.UserConfigDir(); err == nil {
		app.bridge = mods.NewBridge(
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "secrets")),
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "storage")),
			func(serviceID string, count int) {
				mygo.RunOnMain(func() {
					app.runtime.SetUnread(serviceID, count)
				})
			},
			func(serviceID string, req mods.NotifyRequest) {
				if req.Title == "" && req.Body == "" {
					return
				}
				mygo.RunOnMain(func() {
					n := mygo.NewNotification(mygo.NotificationOptions{
						Title: req.Title,
						Body:  req.Body,
					})
					if err := n.Show(); err != nil {
						log.Printf("service=%s event=notify_error err=%v", serviceID, err)
					}
				})
			},
		)
		mygo.BindAs("capataz", mods.NewPageAPI(app.bridge))
	} else {
		log.Printf("mod bridge disabled: %v", err)
	}
	if cfgErr != nil {
		app.status.Set("Config error: " + cfgErr.Error())
	}
	if appCfgErr != nil {
		app.status.Set("Config error: " + appCfgErr.Error())
	}

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		app.stopTrayProbe()
		app.runtime.StopIdleTimer()
		app.adblock.Close()
		if app.tray != nil {
			app.tray.Destroy()
		}
	})
	mygo.App.OnMemoryWarning(func() {
		app.runtime.LowMemory()
	})
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		app.runtime.AttachPopup(w)
	})

	mygo.App.WhenReady(func() {
		if !mygo.WebViewAvailable() {
			log.Fatal("system webview is not available")
		}
		app.setupMenu()
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Capataz",
			Width:           1280,
			Height:          820,
			MinWidth:        720,
			MinHeight:       480,
			StateKey:        "capataz-spike",
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			TitleBarHeight:  46,
			BackgroundColor: windowBgCSS,
			Content:         ui.View(app.view),
		})
		app.win.OnClose(func(e *mygo.CloseEvent) {
			if shouldHideOnClose(app.quitting, app.appCfg.CloseToTray, app.tray != nil, app.trayHost.Peek()) {
				e.PreventDefault()
				app.win.Hide()
				return
			}
			if !app.quitting && app.appCfg.CloseToTray {
				log.Printf("tray event=close_to_tray_skipped reason=no_tray_host")
			}
		})
		app.win.OnBlur(func() { app.cmdHeld.Set(false) })
		app.win.OnFocus(func() { app.runtime.RefreshActiveRSS() })
		app.win.OnResize(func() { app.runtime.NoteWindowResized() })
		watchNativeModifier(app)
		app.syncTrayProbe()
		app.setupTray()
		app.startAdBlock()

		for _, entry := range app.runtime.Snapshot() {
			if entry.spec.Disabled {
				continue
			}
			app.startLoadIcon(entry)
		}

		if active := app.runtime.ActivePeek(); active != nil && !active.spec.Disabled {
			app.runtime.EnsureLoaded(active)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
