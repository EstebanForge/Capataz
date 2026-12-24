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
	"sync/atomic"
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
	spec      services.Spec
	session   *mygo.Session
	view      *mygo.WebView
	icon      *ui.Signal[ui.ImageSource]
	title     *ui.Signal[string]
	url       *ui.Signal[string]
	unread    *ui.Signal[int]
	suspended *ui.Signal[bool]
	muted     *ui.Signal[bool]
	audible   *ui.Signal[bool]
	pid       *ui.Signal[int]
}

type spikeApp struct {
	win          *mygo.Window
	tray         *mygo.Tray
	bridge       *mods.Bridge
	appCfg       services.AppConfig
	entries      []*serviceEntry
	railEntries  *ui.Signal[[]*serviceEntry]
	loaded       *ui.Signal[[]*serviceEntry]
	activeID     *ui.Signal[string]
	cmdHeld      *ui.Signal[bool]
	menuServices []*mygo.MenuItem
	aboutOpen    *ui.Signal[bool]
	switcher     *switcherState
	panelMode    *ui.Signal[panelMode]
	panels       *panelState
	userAgent    string
	navigated    *ui.Signal[int]
	status       *ui.Signal[string]
	quitting     bool
	mu           sync.Mutex
	byID         map[string]*serviceEntry
	adMu         sync.Mutex
	adRules      []*mygo.ContentRules
	adReady      chan struct{}
	adOnce       sync.Once
	adStatus     *ui.Signal[[]adListStatus]
	adTimedOut   atomic.Bool
	loading      map[string]bool
}

func (a *spikeApp) newEntry(spec services.Spec) *serviceEntry {
	entry := &serviceEntry{
		spec:      spec,
		session:   mygo.NewSession(spec.SessionName()),
		icon:      ui.NewSignal[ui.ImageSource](nil),
		title:     ui.NewSignal(spec.Name),
		url:       ui.NewSignal(spec.ResolvedURL()),
		unread:    ui.NewSignal(0),
		suspended: ui.NewSignal(false),
		muted:     ui.NewSignal(false),
		audible:   ui.NewSignal(false),
		pid:       ui.NewSignal(0),
	}
	a.mu.Lock()
	a.byID[spec.ID] = entry
	a.mu.Unlock()
	return entry
}

func newSpikeApp(specs []services.Spec, cfg services.AppConfig) *spikeApp {
	app := &spikeApp{
		appCfg:    cfg,
		byID:      make(map[string]*serviceEntry, len(specs)),
		adReady:   make(chan struct{}),
		adStatus:  ui.NewSignalFunc[[]adListStatus](nil, nil),
		loading:   make(map[string]bool),
		loaded:    ui.NewSignalFunc[[]*serviceEntry](nil, nil),
		panelMode: ui.NewSignal(panelService),
		userAgent: cfg.EffectiveUserAgent(),
		navigated: ui.NewSignal(0),
		cmdHeld:   ui.NewSignal(false),
		aboutOpen: ui.NewSignal(false),
		status:    ui.NewSignal("Ready"),
	}
	entries := make([]*serviceEntry, 0, len(specs))
	for _, spec := range specs {
		entries = append(entries, app.newEntry(spec))
	}
	app.entries = entries
	app.railEntries = ui.NewSignalFunc(append([]*serviceEntry(nil), entries...), nil)
	activeID := ""
	for _, e := range entries {
		if !e.spec.Disabled {
			activeID = e.spec.ID
			break
		}
	}
	app.activeID = ui.NewSignal(activeID)
	app.panels = newPanelState(entries, cfg)
	app.switcher = newSwitcherState()
	return app
}

func (a *spikeApp) active() *serviceEntry {
	id := a.activeID.Get()
	return a.byID[id]
}

func (a *spikeApp) ensureLoaded(e *serviceEntry) {
	if e == nil || a.win == nil {
		return
	}
	a.mu.Lock()
	if e.view != nil {
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	if a.adBlockPending(e) {
		a.mu.Lock()
		if a.loading[e.spec.ID] {
			a.mu.Unlock()
			return
		}
		a.loading[e.spec.ID] = true
		a.mu.Unlock()
		go func() {
			select {
			case <-a.adReady:
			case <-time.After(10 * time.Second):
				a.adTimedOut.Store(true)
			}
			mygo.RunOnMain(func() {
				a.mu.Lock()
				delete(a.loading, e.spec.ID)
				a.mu.Unlock()
				a.ensureLoaded(e)
			})
		}()
		return
	}

	url := e.spec.ResolvedURL()
	if url == "" {
		msg := fmt.Sprintf("%s needs service options in services.json", e.spec.Name)
		log.Printf("service=%s event=missing_options", e.spec.ID)
		a.status.Set(msg)
		return
	}

	pageOpts := mygo.PageOptions{
		Session:              e.session,
		UserAgent:            e.spec.EffectiveUserAgent(a.userAgent),
		DevTools:             mygo.DevToolsEnabled,
		BackgroundThrottling: mygo.ThrottlingOn,
		ContentRules:         a.contentRulesFor(e),
	}
	origin := serviceOrigin(url)
	if origin != "" {
		pageOpts.TrustedOrigins = []string{origin}
	}
	preload := quickSwitchPreload
	var mod *mods.Mod
	if !e.spec.ModDisabled {
		var modErr error
		mod, modErr = mods.LoadForService(e.spec.ID)
		if modErr != nil {
			log.Printf("service=%s event=mod_error err=%v", e.spec.ID, modErr)
			a.status.Set(fmt.Sprintf("%s mod error: %v", e.spec.Name, modErr))
		}
		if mod != nil && origin != "" {
			if modPreload := mod.BuildPreloadScript(); modPreload != "" {
				preload += "\n" + modPreload
				if a.bridge != nil {
					a.bridge.RegisterToken(e.spec.ID, mod.Token(), mod)
				}
			}
		}
	}
	if globalPreload := a.buildGlobalModsPreload(url); globalPreload != "" {
		preload += "\n" + globalPreload
	}
	pageOpts.PreloadScript = preload

	view, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:  url,
		Page: pageOpts,
	})
	if err != nil {
		msg := fmt.Sprintf("Failed to load %s: %v", e.spec.Name, err)
		log.Print(msg)
		a.status.Set(msg)
		return
	}

	page := view.Page()
	if mod != nil && a.bridge != nil {
		a.bridge.RegisterPage(page, mod)
		log.Printf("service=%s event=mod_loaded id=%s version=%s", e.spec.ID, mod.Manifest.ID, mod.Manifest.Version)
	}
	m := mod
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if m != nil && m.PopupAllowed(req.URL) {
			w, h := req.Width, req.Height
			if w <= 0 {
				w = 560
			}
			if h <= 0 {
				h = 720
			}
			return &mygo.WindowOptions{
				Parent: a.win,
				Title:  e.spec.Name,
				Width:  w,
				Height: h,
			}
		}
		if e.spec.InAppAllowed(req.URL) {
			target := req.URL
			mygo.RunOnMain(func() {
				if err := page.LoadURL(target); err != nil {
					log.Printf("service=%s event=in_app_nav_error url=%s err=%v", e.spec.ID, target, err)
				}
			})
			return nil
		}
		if u, parseErr := neturl.Parse(req.URL); parseErr == nil && (u.Scheme == "http" || u.Scheme == "https") && req.UserInitiated {
			go func(target string) { _ = mygo.Shell.OpenExternal(target) }(req.URL)
		}
		return nil
	})
	a.wirePage(e, page)

	a.mu.Lock()
	e.view = view
	a.mu.Unlock()

	a.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, len(cur)+1)
		copy(out, cur)
		out[len(cur)] = e
		return out
	})
	a.status.Set(fmt.Sprintf("Loaded %s (session %s)", e.spec.Name, e.spec.SessionName()))
	log.Printf("service=%s session=%s event=loaded url=%s", e.spec.ID, e.spec.SessionName(), url)
}

func (a *spikeApp) wirePage(e *serviceEntry, page *mygo.Page) {
	page.SetPermissionHandler(func(req mygo.PermissionRequest) bool {
		grant := false
		for _, perm := range req.Permissions {
			switch perm {
			case mygo.PermissionCamera, mygo.PermissionMicrophone, mygo.PermissionNotifications:
				grant = true
			}
		}
		log.Printf("service=%s event=permission origin=%s kinds=%v granted=%v", e.spec.ID, req.Origin, req.Permissions, grant)
		a.status.Set(fmt.Sprintf("%s permission %v from %s: %v", e.spec.Name, req.Permissions, req.Origin, grant))
		return grant
	})

	page.OnPageTitleUpdated(func(ev *mygo.TitleEvent) {
		e.title.Set(ev.Title)
		count := services.ParseUnreadCount(ev.Title)
		if count != e.unread.Peek() {
			e.unread.Set(count)
			a.updateTraySummary()
		}
	})

	page.OnDidNavigate(func(u string) {
		e.url.Set(u)
		a.navigated.Update(func(n int) int { return n + 1 })
	})

	page.OnDidFinishLoad(func() {
		e.pid.Set(page.ProcessID())
		log.Printf("service=%s event=finish_load pid=%d gpu_pid=%d ua=%q", e.spec.ID, page.ProcessID(), page.GPUProcessID(), page.UserAgent())
	})

	page.OnDidFailLoad(func(err *mygo.LoadError) {
		msg := fmt.Sprintf("%s load error: %v", e.spec.Name, err)
		log.Printf("service=%s event=fail_load err=%v", e.spec.ID, err)
		a.status.Set(msg)
	})

	page.OnRenderProcessGone(func(reason string) {
		msg := fmt.Sprintf("%s renderer exited: %s", e.spec.Name, reason)
		log.Printf("service=%s event=renderer_gone reason=%s", e.spec.ID, reason)
		a.status.Set(msg)
	})

	page.OnAudibleChanged(func(audible bool) {
		e.audible.Set(audible)
	})

	page.OnCaptureStateChanged(func(kind mygo.CaptureKind, state mygo.CaptureState) {
		log.Printf("service=%s event=capture kind=%v state=%v", e.spec.ID, kind, state)
	})
}

func (a *spikeApp) selectService(e *serviceEntry) {
	a.panelMode.Set(panelService)
	a.activeID.Set(e.spec.ID)
	a.ensureLoaded(e)
	if e.view != nil && e.suspended.Peek() {
		e.view.Page().Resume()
		e.suspended.Set(false)
		a.status.Set("Resumed " + e.spec.Name)
	}
	if e.view != nil {
		e.view.Focus()
	}
}

func (a *spikeApp) toggleSuspend() {
	e := ui.Untrack(a.active)
	if e == nil || e.view == nil {
		return
	}
	page := e.view.Page()
	if page.IsSuspended() || e.suspended.Peek() {
		page.Resume()
		e.suspended.Set(false)
		a.status.Set("Resumed " + e.spec.Name)
		log.Printf("service=%s event=resumed", e.spec.ID)
		return
	}
	page.Suspend(func(err error) {
		if err != nil {
			msg := fmt.Sprintf("Suspend %s failed: %v", e.spec.Name, err)
			log.Print(msg)
			a.status.Set(msg)
			return
		}
		e.suspended.Set(true)
		a.status.Set("Suspended " + e.spec.Name)
		log.Printf("service=%s event=suspended", e.spec.ID)
	})
}

func (a *spikeApp) toggleMute() {
	e := ui.Untrack(a.active)
	if e == nil || e.view == nil {
		return
	}
	next := !e.muted.Peek()
	e.view.Page().SetAudioMuted(next)
	e.muted.Set(next)
}

func (a *spikeApp) updateTraySummary() {
	if a.tray == nil {
		return
	}
	total := 0
	for _, e := range a.entries {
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

func (a *spikeApp) canNav(fn func(*mygo.Page) bool) func() bool {
	return func() bool {
		a.navigated.Get()
		e := a.active()
		return e != nil && e.view != nil && fn(e.view.Page())
	}
}

func (a *spikeApp) doActive(fn func(*mygo.Page)) func() {
	return func() {
		e := ui.Untrack(a.active)
		if e != nil && e.view != nil {
			fn(e.view.Page())
		}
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

func (a *spikeApp) loadIcon(e *serviceEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := icons.Fetch(ctx, e.spec.ID, e.spec.ResolvedURL())
	if err != nil {
		log.Printf("service=%s event=icon_missing err=%v", e.spec.ID, err)
		return
	}
	if bordered, err := icons.WithWhiteBorder(data, 3); err == nil {
		data = bordered
	} else {
		log.Printf("service=%s event=icon_border err=%v", e.spec.ID, err)
	}
	if shadowed, err := icons.WithDropShadow(data); err == nil {
		data = shadowed
	} else {
		log.Printf("service=%s event=icon_shadow err=%v", e.spec.ID, err)
	}
	mygo.RunOnMain(func() {
		src, err := ui.DecodeImage(data)
		if err != nil {
			log.Printf("service=%s event=icon_decode err=%v", e.spec.ID, err)
			return
		}
		e.icon.Set(src)
		log.Printf("service=%s event=icon_loaded bytes=%d", e.spec.ID, len(data))
	})
}

func (a *spikeApp) iconButton(e *serviceEntry) {
	ui.Row().Style(railSlotSt).Children(func() {
		ui.Show(func() bool { return a.activeID.Get() == e.spec.ID }, func() {
			ui.Box().Style(activeBarSt)
		})
		ui.Box().Style(iconWrapSt).Children(func() {
			ui.Box().Focusable().Role(ui.RoleButton).
				Label(e.spec.Name).
				Tooltip(e.spec.Name).
				TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 10}).
				Style(s.Dynamic(func() s.Attr {
					if a.activeID.Get() == e.spec.ID {
						return iconButtonActiveSt
					}
					return iconButtonSt
				})).
				OnClick(func() { a.selectService(e) }).
				Children(func() {
					ui.Show(func() bool { return e.icon.Get() != nil }, func() {
						ui.Image(func() ui.ImageSource { return e.icon.Get() }).Style(s.Width(32), s.Height(32))
					}, func() {
						ui.Text(initial(e.spec.Name)).Style(s.FontSize(16), s.FontWeight(s.Bold))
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

func (a *spikeApp) openAbout() {
	a.aboutOpen.Set(true)
}

func (a *spikeApp) aboutDialog() {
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

func (a *spikeApp) buildGlobalModsPreload(serviceURL string) string {
	ids := a.appCfg.GlobalMods
	if len(ids) == 0 {
		return ""
	}
	host := ""
	if u, err := neturl.Parse(serviceURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	loaded := make([]*mods.Mod, 0, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		m, err := mods.LoadByID(id)
		if err != nil {
			log.Printf("global_mod=%s event=mod_error err=%v", id, err)
			continue
		}
		if m == nil {
			log.Printf("global_mod=%s event=mod_missing", id)
			continue
		}
		if len(m.Manifest.Hosts) > 0 && !m.HostAllowed(host) {
			continue
		}
		if len(m.Manifest.Capabilities) > 0 || len(m.Manifest.Secrets) > 0 || len(m.Manifest.InjectSecrets) > 0 {
			log.Printf("global_mod=%s event=mod_skipped reason=requires_bridge", id)
			continue
		}
		loaded = append(loaded, m)
	}
	return mods.BuildGlobalPreloadScript(loaded)
}

func (a *spikeApp) reloadLoadedServices() {
	loaded := append([]*serviceEntry(nil), a.loaded.Peek()...)
	for _, e := range loaded {
		a.unloadService(e)
	}
	for _, e := range loaded {
		if e.spec.Disabled {
			continue
		}
		a.ensureLoaded(e)
		if a.activeID.Peek() == e.spec.ID && e.view != nil {
			e.view.Focus()
		}
	}
}

func (a *spikeApp) unloadService(e *serviceEntry) {
	if e == nil {
		return
	}
	a.mu.Lock()
	view := e.view
	e.view = nil
	a.mu.Unlock()

	if a.bridge != nil {
		a.bridge.UnregisterToken(e.spec.ID)
		if view != nil {
			a.bridge.UnregisterPage(view.Page())
		}
	}
	if view == nil {
		return
	}
	a.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, 0, len(cur))
		for _, item := range cur {
			if item.spec.ID != e.spec.ID {
				out = append(out, item)
			}
		}
		return out
	})
	e.pid.Set(0)
	e.suspended.Set(false)
	e.audible.Set(false)
	view.Destroy()
}

func (a *spikeApp) sidebar(bar ui.Reader[ui.TitleBar]) {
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
		ui.For(a.railEntries, func(e *serviceEntry) string { return e.spec.ID }, func(entry *serviceEntry) {
			ui.Show(func() bool { return !entry.spec.Disabled }, func() {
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

func (a *spikeApp) view() {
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
						OnClick(a.doActive((*mygo.Page).GoBack)).
						Children(func() {
							ui.Icon(backSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Label("Forward").Tooltip("Forward").
						Style(toolIconBtnSt).
						Disabled(func() bool { return !a.canNav((*mygo.Page).CanGoForward)() }).
						OnClick(a.doActive((*mygo.Page).GoForward)).
						Children(func() {
							ui.Icon(forwardSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Label("Reload").Tooltip("Reload").
						Style(toolIconBtnSt).
						OnClick(a.doActive((*mygo.Page).Reload)).
						Children(func() {
							ui.Icon(reloadSVG).Style(s.Width(14), s.Height(14))
						})
					ui.ButtonBase().Style(toolBtnSt).OnClick(a.toggleMute).Children(func() {
						ui.Icon(func() *ui.SVG {
							e := a.active()
							if e != nil && e.muted.Get() {
								return unmuteSVG
							}
							return muteSVG
						}).Style(s.Width(14), s.Height(14))
						ui.Text(func() string {
							e := a.active()
							if e != nil && e.muted.Get() {
								return "Unmute"
							}
							return "Mute"
						})
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(a.toggleSuspend).Children(func() {
						ui.Icon(func() *ui.SVG {
							e := a.active()
							if e != nil && e.suspended.Get() {
								return playSVG
							}
							return pauseSVG
						}).Style(s.Width(14), s.Height(14))
						ui.Text(func() string {
							e := a.active()
							if e != nil && e.suspended.Get() {
								return "Resume"
							}
							return "Suspend"
						})
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(a.doActive((*mygo.Page).ToggleDevTools)).Children(func() {
						ui.Icon(devToolsSVG).Style(s.Width(14), s.Height(14))
						ui.Text("DevTools")
					})
					ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
						e := ui.Untrack(a.active)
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
							e := a.active()
							if e == nil {
								return ""
							}
							return e.spec.Name
						}).Style(serviceTitleSt)
					})
				})

				ui.Show(func() bool { return a.panelMode.Get() == panelServices }, a.servicesPanel)
				ui.Show(func() bool { return a.panelMode.Get() == panelSettings }, a.settingsPanel)
				ui.Column().Hidden(func() bool { return a.panelMode.Get() != panelService }).Style(webviewWrapSt).Children(func() {
					ui.For(a.loaded, loadedRowKey, func(e *serviceEntry) {
						ui.WebView(e.view).Style(webviewSt).Hidden(func() bool {
							return a.activeID.Get() != e.spec.ID
						})
					})
				})

				ui.Row().Style(statusBarSt).Children(func() {
					ui.Text(func() string {
						e := a.active()
						if e == nil {
							return ""
						}
						pidText := "PID n/a"
						if p := e.pid.Get(); p > 0 {
							pidText = fmt.Sprintf("PID %d", p)
						}
						return fmt.Sprintf("%s | %s", pidText, services.ShortURL(e.url.Get(), 64))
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

func (a *spikeApp) setupTray() {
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

func loadedRowKey(e *serviceEntry) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s#%p", e.spec.ID, e.view)
}

func serviceOrigin(rawURL string) string {
	u, err := neturl.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func main() {
	mygo.App.SetName("Capataz")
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
	app := newSpikeApp(specs, appCfg)
	mygo.BindAs("capatazui", &shortcutAPI{app: app})
	if cfgDir, err := os.UserConfigDir(); err == nil {
		app.bridge = mods.NewBridge(
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "secrets")),
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "storage")),
			func(serviceID string, count int) {
				mygo.RunOnMain(func() {
					if e := app.byID[serviceID]; e != nil {
						e.unread.Set(count)
						app.updateTraySummary()
					}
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
			if !app.quitting && app.appCfg.CloseToTray {
				e.PreventDefault()
				app.win.Hide()
			}
		})
		app.win.OnBlur(func() { app.cmdHeld.Set(false) })
		watchNativeModifier(app)
		app.setupTray()
		app.startAdBlock()

		for _, entry := range app.entries {
			go app.loadIcon(entry)
		}

		// Start with two embedded webviews and two persistent sessions per spike step 1.
		preloaded := 0
		for _, entry := range app.entries {
			if entry.spec.Disabled {
				continue
			}
			app.ensureLoaded(entry)
			preloaded++
			if preloaded == 2 {
				break
			}
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
