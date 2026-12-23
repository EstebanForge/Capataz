package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/icons"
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
	rss       *ui.Signal[string]
	pid       *ui.Signal[int]
}

type spikeApp struct {
	win       *mygo.Window
	tray      *mygo.Tray
	entries   []*serviceEntry
	loaded    *ui.Signal[[]*serviceEntry]
	activeID  *ui.Signal[string]
	collapsed *ui.Signal[bool]
	userAgent string
	navigated *ui.Signal[int]
	totalRAM  *ui.Signal[string]
	ramLabel  *ui.Signal[string]
	status    *ui.Signal[string]
	stopCh    chan struct{}
	stopOnce  sync.Once
	mu        sync.Mutex
	byID      map[string]*serviceEntry
}

var (
	fillStyle          = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	sidebarSt          = s.Of(s.Width(220), s.Shrink(0), s.Padding(12, 10), s.Gap(6), s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	sidebarCollapsedSt = s.Of(s.Width(68), s.Shrink(0), s.Padding(10, 8), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	iconButtonSt       = s.Of(s.Width(48), s.Height(48), s.Position(s.Relative), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.Border)))
	iconButtonActiveSt = s.Of(iconButtonSt, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
	smallBadgeSt       = s.Of(s.Position(s.Absolute), s.Top(2), s.Right(2), s.Padding(1, 4), s.Radius(8), s.Background(s.RGB(220, 38, 38)))
	smallBadgeTextSt   = s.Of(s.TextColor(s.RGB(255, 255, 255)), s.FontSize(10), s.FontWeight(s.Bold))
	itemBase           = s.Of(s.Padding(8, 10), s.Radius(8), s.Gap(2), s.Hover(s.Background(s.Palette.Border)))
	itemActive         = s.Of(itemBase, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
	toolbarSt          = s.Of(s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	contentSt          = s.Of(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch))
	webviewSt          = s.Of(s.Grow(1), s.MinWidth(0))
	badgeSt            = s.Of(s.Padding(2, 6), s.Radius(10), s.Background(s.RGB(220, 38, 38)))
	badgeTextSt        = s.Of(s.TextColor(s.RGB(255, 255, 255)), s.FontSize(11), s.FontWeight(s.Bold))
	mutedSt            = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
	titleSt            = s.Of(s.FontSize(14), s.FontWeight(s.Bold))
	metaSt             = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(11))
	metaOnSt           = s.Of(s.TextColor(s.Palette.AccentText), s.FontSize(11))
	statusBarSt        = s.Of(s.Padding(4, 12), s.Gap(12), s.Align(s.Center), s.Background(s.Palette.Surface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
)

func newSpikeApp(specs []services.Spec, cfg services.AppConfig) *spikeApp {
	entries := make([]*serviceEntry, 0, len(specs))
	byID := make(map[string]*serviceEntry, len(specs))
	for _, spec := range specs {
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
			rss:       ui.NewSignal("-"),
			pid:       ui.NewSignal(0),
		}
		entries = append(entries, entry)
		byID[spec.ID] = entry
	}
	return &spikeApp{
		entries:   entries,
		byID:      byID,
		loaded:    ui.NewSignalFunc[[]*serviceEntry](nil, nil),
		activeID:  ui.NewSignal(entries[0].spec.ID),
		collapsed: ui.NewSignal(cfg.SidebarCollapsedValue()),
		userAgent: cfg.EffectiveUserAgent(),
		navigated: ui.NewSignal(0),
		totalRAM:  ui.NewSignal("-"),
		ramLabel:  ui.NewSignal("Total RAM"),
		status:    ui.NewSignal("Ready"),
		stopCh:    make(chan struct{}),
	}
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

	url := e.spec.ResolvedURL()
	if url == "" {
		msg := fmt.Sprintf("%s needs service options in services.json", e.spec.Name)
		log.Printf("service=%s event=missing_options", e.spec.ID)
		a.status.Set(msg)
		return
	}

	view, err := a.win.NewWebView(mygo.WebViewOptions{
		URL: url,
		Page: mygo.PageOptions{
			Session:              e.session,
			UserAgent:            e.spec.EffectiveUserAgent(a.userAgent),
			DevTools:             mygo.DevToolsEnabled,
			BackgroundThrottling: mygo.ThrottlingOn,
		},
	})
	if err != nil {
		msg := fmt.Sprintf("Failed to load %s: %v", e.spec.Name, err)
		log.Print(msg)
		a.status.Set(msg)
		return
	}

	page := view.Page()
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
	a.refreshMemory()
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
		a.refreshMemory()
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

func (a *spikeApp) loadAll() {
	for _, e := range a.entries {
		a.ensureLoaded(e)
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
		a.refreshMemory()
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
		a.refreshMemory()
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

func (a *spikeApp) refreshMemory() {
	pids := []int{os.Getpid()}
	hasWebPID := false
	for _, e := range a.entries {
		if e.view == nil {
			continue
		}
		p := e.view.Page()
		wpid := p.ProcessID()
		gpid := p.GPUProcessID()
		if wpid > 0 {
			hasWebPID = true
		}
		pids = append(pids, wpid, gpid)
		e.pid.Set(wpid)
		if kb, ok := services.ProcessRSSKB(wpid); ok {
			e.rss.Set(services.FormatMB(kb))
		} else {
			e.rss.Set("-")
		}
	}
	total := services.SumUniqueRSSKB(pids)
	if hasWebPID {
		a.ramLabel.Set("Total RAM")
	} else {
		a.ramLabel.Set("App RAM")
	}
	if total > 0 {
		a.totalRAM.Set(services.FormatMB(total))
		return
	}
	a.totalRAM.Set("n/a")
}

func (a *spikeApp) startMemoryLoop() {
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.stopCh:
				return
			case <-ticker.C:
				mygo.RunOnMain(a.refreshMemory)
			}
		}
	}()
}

func (a *spikeApp) stopLoops() {
	a.stopOnce.Do(func() {
		close(a.stopCh)
	})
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

func (a *spikeApp) stateLabel(e *serviceEntry) string {
	switch {
	case e.view == nil:
		return "idle"
	case e.suspended.Get():
		return "suspended"
	case e.audible.Get():
		return "audio"
	default:
		return e.rss.Get()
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
	ui.Box().Focusable().Role(ui.RoleButton).
		Tooltip(e.spec.Name).
		Style(s.Dynamic(func() s.Attr {
			if a.activeID.Get() == e.spec.ID {
				return iconButtonActiveSt
			}
			return iconButtonSt
		})).
		OnClick(func() { a.selectService(e) }).
		Children(func() {
			ui.Show(func() bool { return e.icon.Get() != nil }, func() {
				ui.Image(func() ui.ImageSource { return e.icon.Get() }).Style(s.Width(28), s.Height(28))
			}, func() {
				ui.Text(initial(e.spec.Name)).Style(s.FontSize(16), s.FontWeight(s.Bold))
			})
			ui.Show(func() bool { return e.unread.Get() > 0 }, func() {
				ui.Row().Style(smallBadgeSt).Children(func() {
					ui.Textf("%d", e.unread).Style(smallBadgeTextSt)
				})
			})
		})
}

func (a *spikeApp) serviceItem(e *serviceEntry) {
	ui.Box().Focusable().Role(ui.RoleButton).
		Style(s.Dynamic(func() s.Attr {
			if a.activeID.Get() == e.spec.ID {
				return itemActive
			}
			return itemBase
		})).
		OnClick(func() { a.selectService(e) }).
		Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(e.spec.Name).Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Bold))
				ui.Show(func() bool { return e.unread.Get() > 0 }, func() {
					ui.Row().Style(badgeSt).Children(func() {
						ui.Textf("%d", e.unread).Style(badgeTextSt)
					})
				})
			})
			ui.Text(func() string {
				return fmt.Sprintf("%s  %s", e.spec.SessionName(), a.stateLabel(e))
			}).Style(s.Dynamic(func() s.Attr {
				if a.activeID.Get() == e.spec.ID {
					return metaOnSt
				}
				return metaSt
			}))
		})
}

func (a *spikeApp) sidebar() {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		if a.collapsed.Get() {
			return sidebarCollapsedSt
		}
		return sidebarSt
	})).Children(func() {
		ui.Show(func() bool { return a.collapsed.Get() }, func() {
			ui.Button("›").Label("Show service names").Tooltip("Show service names").
				OnClick(func() { a.collapsed.Set(false) })
			for _, entry := range a.entries {
				a.iconButton(entry)
			}
		}, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text("Capataz").Style(titleSt)
				ui.Spacer()
				ui.Button("‹").Label("Show icons only").Tooltip("Show icons only").
					OnClick(func() { a.collapsed.Set(true) })
			})
			ui.Text(func() string {
				return a.ramLabel.Get() + ": " + a.totalRAM.Get()
			}).Style(mutedSt)
			for _, entry := range a.entries {
				a.serviceItem(entry)
			}
			ui.Spacer()
			ui.Button(fmt.Sprintf("Load all %d", len(a.entries))).OnClick(a.loadAll)
			ui.Button("Refresh RAM").OnClick(a.refreshMemory)
			ui.Button("Check for Updates").OnClick(updater.CheckForUpdates)
		})
	})
}

func (a *spikeApp) view() {
	ui.Row().Style(fillStyle).Children(func() {
		a.sidebar()

		ui.Column().Style(contentSt).Children(func() {
			ui.Row().Style(toolbarSt).Children(func() {
				ui.Button("‹").Label("Back").
					Disabled(func() bool { return !a.canNav((*mygo.Page).CanGoBack)() }).
					OnClick(a.doActive((*mygo.Page).GoBack))
				ui.Button("›").Label("Forward").
					Disabled(func() bool { return !a.canNav((*mygo.Page).CanGoForward)() }).
					OnClick(a.doActive((*mygo.Page).GoForward))
				ui.Button("Reload").OnClick(a.doActive((*mygo.Page).Reload))
				ui.Button(func() string {
					e := a.active()
					if e != nil && e.muted.Get() {
						return "Unmute"
					}
					return "Mute"
				}).OnClick(a.toggleMute)
				ui.Button(func() string {
					e := a.active()
					if e != nil && e.suspended.Get() {
						return "Resume"
					}
					return "Suspend"
				}).OnClick(a.toggleSuspend)
				ui.Button("DevTools").OnClick(a.doActive((*mygo.Page).ToggleDevTools))
				ui.Button("Open URL").OnClick(func() {
					e := ui.Untrack(a.active)
					if e == nil {
						return
					}
					target := e.url.Peek()
					if strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "http://") {
						if err := mygo.Shell.OpenExternal(target); err != nil {
							a.status.Set("Open external failed: " + err.Error())
						}
					}
				})
				ui.Spacer()
				ui.Text(func() string {
					e := a.active()
					if e == nil {
						return ""
					}
					return e.spec.Name
				}).Style(mutedSt)
			})

			ui.Column().Style(webviewSt).Children(func() {
				ui.For(a.loaded, func(e *serviceEntry) string { return e.spec.ID }, func(e *serviceEntry) {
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
				ui.Text(a.status).Style(metaSt)
			})
		})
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
		ID:      "capataz-spike",
		Icon:    trayIconPNG(),
		ToolTip: "Capataz",
		Menu:    menu,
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
	theme := appCfg.ThemeValue()
	if env := os.Getenv("CAPATAZ_THEME"); env != "" {
		theme = env
	}
	switch theme {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
	app := newSpikeApp(specs, appCfg)
	if cfgErr != nil {
		app.status.Set("Config error: " + cfgErr.Error())
	}
	if appCfgErr != nil {
		app.status.Set("Config error: " + appCfgErr.Error())
	}

	mygo.App.WhenReady(func() {
		if !mygo.WebViewAvailable() {
			log.Fatal("system webview is not available")
		}
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Capataz",
			Width:     1280,
			Height:    820,
			MinWidth:  720,
			MinHeight: 480,
			StateKey:  "capataz-spike",
			Content:   ui.View(app.view),
		})
		app.win.OnClosed(app.stopLoops)
		app.setupTray()

		for _, entry := range app.entries {
			go app.loadIcon(entry)
		}

		// Start with two embedded webviews and two persistent sessions per spike step 1.
		app.ensureLoaded(app.entries[0])
		app.ensureLoaded(app.entries[1])
		app.startMemoryLoop()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
