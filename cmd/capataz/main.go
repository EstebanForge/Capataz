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
	spec           services.Spec
	session        *mygo.Session
	view           *mygo.WebView
	icon           *ui.Signal[ui.ImageSource]
	title          *ui.Signal[string]
	url            *ui.Signal[string]
	unread         *ui.Signal[int]
	suspended      *ui.Signal[bool]
	crashed        *ui.Signal[bool]
	muted          *ui.Signal[bool]
	audible        *ui.Signal[bool]
	pid            *ui.Signal[int]
	rssKB          *ui.Signal[int64]
	lastActiveAt   time.Time
	suspendPending bool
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
	win          *mygo.Window
	tray         *mygo.Tray
	bridge       *mods.Bridge
	appCfg       services.AppConfig
	registry     *serviceRegistry
	adblock      *adblockController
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
	iconLoader   func(*serviceEntry)
}

func newCapatazApp(specs []services.Spec, cfg services.AppConfig) *capatazApp {
	reg := newServiceRegistry(specs)
	app := &capatazApp{
		appCfg:    cfg,
		registry:  reg,
		adblock:   newAdblockController(),
		panelMode: ui.NewSignal(panelService),
		userAgent: cfg.EffectiveUserAgent(),
		navigated: ui.NewSignal(0),
		cmdHeld:   ui.NewSignal(false),
		aboutOpen: ui.NewSignal(false),
		status:    ui.NewSignal("Ready"),
	}
	app.panels = newPanelState(reg.Snapshot(), cfg)
	app.switcher = newSwitcherState()
	app.iconLoader = app.loadIcon
	return app
}

func (a *capatazApp) active() *serviceEntry {
	return a.registry.Active()
}

func (a *capatazApp) ensureLoaded(e *serviceEntry) {
	if e == nil || a.win == nil {
		return
	}
	if a.registry.HasView(e) {
		return
	}

	if a.adblock.Pending(e, a.appCfg.AdBlockEnabled()) {
		if !a.registry.BeginLoading(e.spec.ID) {
			return
		}
		e.applyLifecycle(eventAdBlockWaitStarted)
		readyCh := a.adblock.ReadyChan()
		go func() {
			select {
			case <-readyCh:
			case <-time.After(10 * time.Second):
				a.adblock.MarkTimedOut(readyCh)
			}
			mygo.RunOnMain(func() {
				a.registry.EndLoading(e.spec.ID)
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
		e.applyLifecycle(eventServiceUnloaded)
		return
	}

	pageOpts := mygo.PageOptions{
		Session:              e.session,
		UserAgent:            e.spec.EffectiveUserAgent(a.userAgent),
		DevTools:             mygo.DevToolsEnabled,
		BackgroundThrottling: mygo.ThrottlingOn,
		ContentRules:         a.adblock.ContentRulesFor(e, a.appCfg.AdBlockEnabled()),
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
		e.applyLifecycle(eventServiceUnloaded)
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

	a.registry.SetView(e, view)
	a.touchServiceActivity(e, time.Now())
	e.applyLifecycle(eventWebViewCreated)

	a.registry.MarkLoaded(e)
	a.status.Set(fmt.Sprintf("Loaded %s (session %s)", e.spec.Name, e.spec.SessionName()))
	log.Printf("service=%s session=%s event=loaded url=%s", e.spec.ID, e.spec.SessionName(), url)
}

func (a *capatazApp) wirePage(e *serviceEntry, page *mygo.Page) {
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
		e.applyLifecycle(eventRendererExited)
		msg := fmt.Sprintf("%s renderer exited (%s) — click Reload to recover", e.spec.Name, reason)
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

func (a *capatazApp) selectService(e *serviceEntry) {
	now := time.Now()
	if prev := a.active(); prev != nil && prev != e {
		a.touchServiceActivity(prev, now)
	}
	a.panelMode.Set(panelService)
	a.registry.activeID.Set(e.spec.ID)
	a.touchServiceActivity(e, now)
	if e.lifecycle.State() == serviceCrashed {
		a.unloadService(e)
	}
	a.ensureLoaded(e)
	view := a.registry.View(e)
	if view != nil && e.lifecycle.State() == serviceSuspended {
		view.Page().Resume()
		e.applyLifecycle(eventServiceResumed)
		a.status.Set("Resumed " + e.spec.Name)
	}
	if view != nil {
		view.Focus()
	}
}

func (a *capatazApp) reloadOrRecoverActive() {
	e := ui.Untrack(a.active)
	if e == nil {
		return
	}
	view := a.registry.View(e)
	if e.lifecycle.State() == serviceCrashed || view == nil {
		a.unloadService(e)
		a.ensureLoaded(e)
		if v := a.registry.View(e); v != nil {
			v.Focus()
		}
		return
	}
	view.Page().Reload()
}

func (a *capatazApp) toggleSuspend() {
	e := ui.Untrack(a.active)
	view := a.registry.View(e)
	if e == nil || view == nil {
		return
	}
	page := view.Page()
	if page.IsSuspended() || e.lifecycle.State() == serviceSuspended {
		page.Resume()
		if e.lifecycle.State() == serviceSuspended {
			e.applyLifecycle(eventServiceResumed)
		}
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
		e.applyLifecycle(eventServiceSuspended)
		a.status.Set("Suspended " + e.spec.Name)
		log.Printf("service=%s event=suspended", e.spec.ID)
	})
}

func (a *capatazApp) toggleMute() {
	e := ui.Untrack(a.active)
	view := a.registry.View(e)
	if e == nil || view == nil {
		return
	}
	next := !e.muted.Peek()
	view.Page().SetAudioMuted(next)
	e.muted.Set(next)
}

func (a *capatazApp) touchServiceActivity(e *serviceEntry, now time.Time) {
	if e == nil {
		return
	}
	a.registry.mu.Lock()
	e.lastActiveAt = now
	a.registry.mu.Unlock()
}

func (a *capatazApp) idleSuspendCandidates(now time.Time, idleMinutes int) []*serviceEntry {
	if idleMinutes <= 0 {
		return nil
	}
	if idleMinutes > services.MaxIdleSuspendMinutes {
		idleMinutes = services.MaxIdleSuspendMinutes
	}
	threshold := time.Duration(idleMinutes) * time.Minute
	activeID := a.registry.activeID.Peek()
	entries := a.registry.Snapshot()
	var candidates []*serviceEntry
	a.registry.mu.Lock()
	defer a.registry.mu.Unlock()
	for _, e := range entries {
		if e == nil || e.spec.ID == activeID || e.view == nil {
			continue
		}
		if e.lifecycle.State() != serviceActive || e.audible.Peek() {
			continue
		}
		if !e.lastActiveAt.IsZero() && now.Sub(e.lastActiveAt) >= threshold {
			candidates = append(candidates, e)
		}
	}
	return candidates
}

func (a *capatazApp) pollResourcesAndIdle(now time.Time) {
	for _, e := range a.registry.Snapshot() {
		pid := e.pid.Peek()
		if pid <= 0 {
			continue
		}
		if kb, ok := services.ProcessRSSKB(pid); ok {
			e.rssKB.Set(kb)
		}
	}
	for _, e := range a.idleSuspendCandidates(now, a.appCfg.IdleSuspendMinutes) {
		entry := e
		view := a.registry.View(entry)
		if view == nil || !a.registry.BeginSuspend(entry) {
			continue
		}
		view.Page().Suspend(func(err error) {
			defer a.registry.EndSuspend(entry)
			if err != nil {
				log.Printf("service=%s event=idle_suspend_failed err=%v", entry.spec.ID, err)
				return
			}
			if a.registry.View(entry) != view {
				return
			}
			if a.registry.activeID.Peek() == entry.spec.ID {
				view.Page().Resume()
				return
			}
			entry.applyLifecycle(eventServiceSuspended)
			log.Printf("service=%s event=idle_suspended", entry.spec.ID)
		})
	}
}

func (a *capatazApp) startResourceMonitor(stop <-chan struct{}) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				mygo.RunOnMain(func() {
					a.pollResourcesAndIdle(now)
				})
			}
		}
	}()
}

func (a *capatazApp) updateTraySummary() {
	if a.tray == nil {
		return
	}
	total := 0
	for _, e := range a.registry.Snapshot() {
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
		e := a.active()
		view := a.registry.View(e)
		return e != nil && view != nil && fn(view.Page())
	}
}

func (a *capatazApp) doActive(fn func(*mygo.Page)) func() {
	return func() {
		e := ui.Untrack(a.active)
		if view := a.registry.View(e); view != nil {
			fn(view.Page())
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

func (a *capatazApp) startLoadIcon(e *serviceEntry) {
	if a.iconLoader == nil || e == nil {
		return
	}
	go a.iconLoader(e)
}

func (a *capatazApp) loadIcon(e *serviceEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := icons.FetchShadowed(ctx, e.spec.ID, e.spec.ResolvedURL())
	if err != nil {
		log.Printf("service=%s event=icon_missing err=%v", e.spec.ID, err)
		return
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

func (a *capatazApp) iconButton(e *serviceEntry) {
	ui.Row().Style(railSlotSt).Children(func() {
		ui.Show(func() bool { return a.registry.activeID.Get() == e.spec.ID }, func() {
			ui.Box().Style(activeBarSt)
		})
		ui.Box().Style(iconWrapSt).Children(func() {
			ui.Box().Focusable().Role(ui.RoleButton).
				Label(e.spec.Name).
				Tooltip(e.spec.Name).
				TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 10}).
				Style(s.Dynamic(func() s.Attr {
					if a.registry.activeID.Get() == e.spec.ID {
						return iconButtonActiveSt
					}
					return iconButtonSt
				})).
				OnClick(func() { a.selectService(e) }).
				Children(func() {
					ui.Show(func() bool { return e.icon.Get() != nil }, func() {
						ui.Image(func() ui.ImageSource { return e.icon.Get() }).Style(s.Width(30), s.Height(30))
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

func (a *capatazApp) buildGlobalModsPreload(serviceURL string) string {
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

func (a *capatazApp) reloadLoadedServices() {
	loaded := append([]*serviceEntry(nil), a.registry.loaded.Peek()...)
	for _, e := range loaded {
		a.unloadService(e)
	}
	for _, e := range loaded {
		if e.spec.Disabled {
			continue
		}
		a.ensureLoaded(e)
		if view := a.registry.View(e); view != nil && a.registry.activeID.Peek() == e.spec.ID {
			view.Focus()
		}
	}
}

func (a *capatazApp) unloadService(e *serviceEntry) {
	if e == nil {
		return
	}
	view := a.registry.TakeView(e)

	if a.bridge != nil {
		a.bridge.UnregisterToken(e.spec.ID)
		if view != nil {
			a.bridge.UnregisterPage(view.Page())
		}
	}
	a.registry.MarkUnloaded(e)
	e.pid.Set(0)
	e.rssKB.Set(0)
	e.audible.Set(false)
	e.applyLifecycle(eventServiceUnloaded)
	if view == nil {
		return
	}
	view.Destroy()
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
		ui.For(a.registry.railEntries, func(e *serviceEntry) string { return e.spec.ID }, func(entry *serviceEntry) {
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
						OnClick(a.reloadOrRecoverActive).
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
					ui.For(a.registry.loaded, func(e *serviceEntry) string { return loadedRowKey(a.registry, e) }, func(e *serviceEntry) {
						ui.WebView(a.registry.View(e)).Style(webviewSt).Hidden(func() bool {
							return a.registry.activeID.Get() != e.spec.ID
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
							if kb := e.rssKB.Get(); kb > 0 {
								pidText = fmt.Sprintf("%s (%s)", pidText, services.FormatMB(kb))
							}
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

func loadedRowKey(r *serviceRegistry, e *serviceEntry) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s#%p", e.spec.ID, r.View(e))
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
	app := newCapatazApp(specs, appCfg)
	mygo.BindAs("capatazui", &shortcutAPI{app: app})
	if cfgDir, err := os.UserConfigDir(); err == nil {
		app.bridge = mods.NewBridge(
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "secrets")),
			mods.NewStore(filepath.Join(cfgDir, "Capataz", "storage")),
			func(serviceID string, count int) {
				mygo.RunOnMain(func() {
					if e := app.registry.ByID(serviceID); e != nil {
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

	stopMonitor := make(chan struct{})
	var stopOnce sync.Once
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
		stopOnce.Do(func() { close(stopMonitor) })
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
		app.startResourceMonitor(stopMonitor)

		for _, entry := range app.registry.Snapshot() {
			app.startLoadIcon(entry)
		}

		// Start with two embedded webviews and two persistent sessions per spike step 1.
		preloaded := 0
		for _, entry := range app.registry.Snapshot() {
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
