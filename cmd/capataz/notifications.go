package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	neturl "net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	webNotifyPerMinute = 20
	webNotifyMaxTitle  = 120
	webNotifyMaxBody   = 500
	webNotifyMaxIDPart = 128
)

var linuxMarkupEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
)

type webNotificationRequest struct {
	ID     string `json:"id,omitempty"`
	Title  string `json:"title,omitempty"`
	Body   string `json:"body,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Silent bool   `json:"silent,omitempty"`
}

type activeNotification interface {
	Show() error
	Close()
	OnClick(func()) func()
}

type mygoActiveNotification struct {
	*mygo.Notification
}

type webNotifyCallerSnapshot struct {
	serviceID   string
	serviceName string
	entry       *serviceEntry
	page        *mygo.Page
	allowed     bool
}

type trackedNotification struct {
	serviceID string
	note      activeNotification
}

type webNotificationHub struct {
	mu      sync.Mutex
	active  map[string]trackedNotification
	limiter *notifyLimiter
	now     func() time.Time
	send    func(opts mygo.NotificationOptions) activeNotification
	lookup  func(page *mygo.Page) (webNotifyCallerSnapshot, bool)
	onClick func(snap webNotifyCallerSnapshot, clientID string)
}

func newWebNotificationHub(app *capatazApp) *webNotificationHub {
	return &webNotificationHub{
		active:  make(map[string]trackedNotification),
		limiter: newNotifyLimiter(webNotifyPerMinute, time.Minute),
		now:     time.Now,
		send: func(opts mygo.NotificationOptions) activeNotification {
			return mygoActiveNotification{mygo.NewNotification(opts)}
		},
		lookup: func(page *mygo.Page) (webNotifyCallerSnapshot, bool) {
			if app == nil || page == nil {
				return webNotifyCallerSnapshot{}, false
			}
			var snap webNotifyCallerSnapshot
			var found bool
			done := make(chan struct{})
			mygo.RunOnMain(func() {
				defer close(done)
				entry := app.runtime.EntryForPage(page)
				if entry == nil {
					return
				}
				origin := serviceOrigin(entry.url.Peek())
				snap = webNotifyCallerSnapshot{
					serviceID:   entry.spec.ID,
					serviceName: entry.spec.Name,
					entry:       entry,
					page:        page,
					allowed:     permissionGrantedWith(entry.originMatcher(), origin, []mygo.Permission{mygo.PermissionNotifications}),
				}
				found = true
			})
			<-done
			return snap, found
		},
		onClick: func(snap webNotifyCallerSnapshot, clientID string) {
			mygo.RunOnMain(func() {
				if app == nil || app.runtime.ByID(snap.serviceID) != snap.entry || snap.entry.spec.Disabled {
					return
				}
				if app.win != nil && !app.win.IsDestroyed() {
					app.win.Show()
					app.win.Focus()
				}
				app.runtime.Activate(snap.entry)
				if clientID == "" || snap.page == nil {
					return
				}
				v := app.runtime.View(snap.entry)
				if v == nil || v.Page() != snap.page {
					return
				}
				idJSON, err := json.Marshal(clientID)
				if err != nil {
					return
				}
				code := "window.__capatazNotifyClick && window.__capatazNotifyClick(" + string(idJSON) + ")"
				go func(p *mygo.Page, js string) {
					_, _ = p.Eval(js)
				}(snap.page, code)
			})
		},
	}
}

func (h *webNotificationHub) show(page *mygo.Page, req webNotificationRequest) error {
	if h == nil {
		return nil
	}
	snap, ok := h.lookup(page)
	if !ok {
		return errors.New("notifications: unknown service page")
	}
	if !snap.allowed {
		return errors.New("notifications: origin not allowed")
	}
	opts, valid := sanitizeNotificationForOS(snap.serviceID, snap.serviceName, req, runtime.GOOS == "linux")
	if !valid {
		return nil
	}
	if !h.limiter.allow(snap.serviceID, h.now()) {
		return errors.New("notifications: rate limit exceeded")
	}
	note := h.send(opts)
	note.OnClick(func() {
		h.deleteIfMatch(opts.ID, note)
		if h.onClick != nil {
			h.onClick(snap, req.ID)
		}
	})
	if opts.ID != "" {
		h.mu.Lock()
		h.active[opts.ID] = trackedNotification{serviceID: snap.serviceID, note: note}
		h.mu.Unlock()
	}
	if err := note.Show(); err != nil {
		h.deleteIfMatch(opts.ID, note)
		log.Printf("service=%s event=web_notify_error err=%v", snap.serviceID, err)
		return err
	}
	return nil
}

func (h *webNotificationHub) close(page *mygo.Page, req webNotificationRequest) error {
	if h == nil {
		return nil
	}
	snap, ok := h.lookup(page)
	if !ok {
		return nil
	}
	id := serviceNotificationID(snap.serviceID, req)
	if id == "" {
		return nil
	}
	h.mu.Lock()
	tracked, exists := h.active[id]
	if exists && tracked.serviceID == snap.serviceID {
		delete(h.active, id)
	} else {
		exists = false
	}
	h.mu.Unlock()
	if exists && tracked.note != nil {
		tracked.note.Close()
	}
	return nil
}

func (h *webNotificationHub) clearService(serviceID string) {
	if h == nil || serviceID == "" {
		return
	}
	var toClose []activeNotification
	h.mu.Lock()
	for id, tracked := range h.active {
		if tracked.serviceID == serviceID {
			toClose = append(toClose, tracked.note)
			delete(h.active, id)
		}
	}
	h.mu.Unlock()
	for _, note := range toClose {
		if note != nil {
			note.Close()
		}
	}
}

func (h *webNotificationHub) deleteIfMatch(id string, note activeNotification) {
	if id == "" {
		return
	}
	h.mu.Lock()
	if cur, ok := h.active[id]; ok && cur.note == note {
		delete(h.active, id)
	}
	h.mu.Unlock()
}

type notifyLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newNotifyLimiter(max int, window time.Duration) *notifyLimiter {
	return &notifyLimiter{
		max:    max,
		window: window,
		hits:   make(map[string][]time.Time),
	}
}

func (l *notifyLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	prev := l.hits[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func sanitizeNotifyText(s string, maxRunes int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 0x20 {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return s
}

func sanitizeNotifyIDPart(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 0x21 && r <= 0x7e {
			return r
		}
		return -1
	}, strings.TrimSpace(s))
	if len(s) > webNotifyMaxIDPart {
		return s[:webNotifyMaxIDPart]
	}
	return s
}

func hashTag(tag string) string {
	sum := sha256.Sum256([]byte(tag))
	return hex.EncodeToString(sum[:8])
}

func serviceNotificationIDPrefix(serviceID string) string {
	return "capataz:" + neturl.QueryEscape(serviceID) + ":"
}

func serviceNotificationID(serviceID string, req webNotificationRequest) string {
	prefix := serviceNotificationIDPrefix(serviceID)
	if tag := strings.TrimSpace(req.Tag); tag != "" {
		return prefix + "t:" + hashTag(tag)
	}
	if id := sanitizeNotifyIDPart(req.ID); id != "" {
		return prefix + "i:" + id
	}
	return ""
}

func sanitizeNotification(serviceID, serviceName string, req webNotificationRequest) (mygo.NotificationOptions, bool) {
	return sanitizeNotificationForOS(serviceID, serviceName, req, runtime.GOOS == "linux")
}

func sanitizeNotificationForOS(serviceID, serviceName string, req webNotificationRequest, escapeMarkup bool) (mygo.NotificationOptions, bool) {
	title := sanitizeNotifyText(req.Title, webNotifyMaxTitle)
	body := sanitizeNotifyText(req.Body, webNotifyMaxBody)
	if title == "" && body == "" {
		return mygo.NotificationOptions{}, false
	}
	subtitle := serviceName
	if title == "" {
		title = serviceName
		subtitle = ""
	}
	if escapeMarkup {
		subtitle = linuxMarkupEscaper.Replace(subtitle)
		body = linuxMarkupEscaper.Replace(body)
	}
	return mygo.NotificationOptions{
		ID:       serviceNotificationID(serviceID, req),
		Title:    title,
		Subtitle: subtitle,
		Body:     body,
		Silent:   req.Silent,
		Group:    "capataz-" + serviceID,
	}, true
}

func buildNotificationPreload(origin string) string {
	norm := serviceOrigin(origin)
	if norm == "" || !securePermissionOrigin(norm) {
		return ""
	}
	originJSON, err := json.Marshal(norm)
	if err != nil {
		return ""
	}
	return `(function() {
  'use strict';
  if (window.location.origin !== ` + string(originJSON) + `) return;
  if (!window.mygo || typeof window.mygo.call !== 'function') return;
  var mygoCall = window.mygo.call.bind(window.mygo);
  var run = Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 8);
  var seq = 0;
  var active = Object.create(null);

  function emit(target, type) {
    var ev = typeof Event === 'function' ? new Event(type) : { type: type };
    var handler = target['on' + type];
    if (typeof handler === 'function') {
      try { handler.call(target, ev); } catch (err) {}
    }
    target.dispatchEvent(ev);
  }

  function sendClose(payload) {
    try {
      var p = mygoCall('capatazui.CloseNotification', payload);
      if (p && typeof p.catch === 'function') p.catch(function() {});
    } catch (err) {}
  }

  window.__capatazNotifyClick = function(id) {
    var note = active[id];
    if (!note) return;
    delete active[id];
    emit(note, 'click');
  };

  class CapatazNotification extends EventTarget {
    constructor(title, options) {
      super();
      var opts = options && typeof options === 'object' ? options : {};
      seq += 1;
      this._id = run + '-' + String(seq);
      this._closed = false;
      this.title = title === undefined ? '' : String(title);
      this.body = opts.body === undefined ? '' : String(opts.body);
      this.tag = opts.tag === undefined ? '' : String(opts.tag);
      this.dir = opts.dir === undefined ? 'auto' : String(opts.dir);
      this.lang = opts.lang === undefined ? '' : String(opts.lang);
      this.icon = opts.icon === undefined ? '' : String(opts.icon);
      this.badge = opts.badge === undefined ? '' : String(opts.badge);
      this.data = opts.data === undefined ? null : opts.data;
      this.silent = !!opts.silent;
      this.requireInteraction = !!opts.requireInteraction;
      this.renotify = !!opts.renotify;
      this.timestamp = typeof opts.timestamp === 'number' ? opts.timestamp : Date.now();
      this.onclick = null;
      this.onclose = null;
      this.onerror = null;
      this.onshow = null;

      var self = this;
      active[self._id] = self;
      try {
        var p = mygoCall('capatazui.ShowNotification', {
          id: self._id,
          title: self.title,
          body: self.body,
          tag: self.tag,
          silent: self.silent,
        });
        if (p && typeof p.then === 'function') {
          p.then(function() {
            if (!self._closed) emit(self, 'show');
          }, function() {
            delete active[self._id];
            if (!self._closed) emit(self, 'error');
          });
        } else {
          setTimeout(function() {
            if (!self._closed) emit(self, 'show');
          }, 0);
        }
      } catch (err) {
        delete active[self._id];
        setTimeout(function() {
          if (!self._closed) emit(self, 'error');
        }, 0);
      }
    }

    close() {
      if (this._closed) return;
      this._closed = true;
      delete active[this._id];
      sendClose({ id: this._id, tag: this.tag });
      emit(this, 'close');
    }

    static get permission() { return 'granted'; }
    static get maxActions() { return 0; }
    static requestPermission(cb) {
      if (typeof cb === 'function') {
        try { cb('granted'); } catch (err) {}
      }
      return Promise.resolve('granted');
    }
  }

  try {
    Object.defineProperty(window, 'Notification', {
      value: CapatazNotification,
      writable: true,
      configurable: true,
    });
  } catch (err) {
    window.Notification = CapatazNotification;
  }

  if (typeof ServiceWorkerRegistration === 'function' && ServiceWorkerRegistration.prototype) {
    ServiceWorkerRegistration.prototype.showNotification = function(title, options) {
      var opts = options && typeof options === 'object' ? options : {};
      try {
        var p = mygoCall('capatazui.ShowNotification', {
          id: '',
          title: title === undefined ? '' : String(title),
          body: opts.body === undefined ? '' : String(opts.body),
          tag: opts.tag === undefined ? '' : String(opts.tag),
          silent: !!opts.silent,
        });
        if (p && typeof p.then === 'function') return p.then(function() {});
      } catch (err) {
        return Promise.reject(err);
      }
      return Promise.resolve();
    };
  }

  if (navigator.permissions && typeof navigator.permissions.query === 'function') {
    var origQuery = navigator.permissions.query.bind(navigator.permissions);
    navigator.permissions.query = function(desc) {
      if (desc && desc.name === 'notifications') {
        return Promise.resolve({
          name: 'notifications',
          state: 'granted',
          onchange: null,
          addEventListener: function() {},
          removeEventListener: function() {},
          dispatchEvent: function() { return true; },
        });
      }
      return origQuery(desc);
    };
  }
})();
`
}

func (s *shortcutAPI) ShowNotification(ctx context.Context, req webNotificationRequest) error {
	if s == nil || s.app == nil || s.app.notifications == nil {
		return nil
	}
	return s.app.notifications.show(mygo.CallerPage(ctx), req)
}

func (s *shortcutAPI) CloseNotification(ctx context.Context, req webNotificationRequest) error {
	if s == nil || s.app == nil || s.app.notifications == nil {
		return nil
	}
	return s.app.notifications.close(mygo.CallerPage(ctx), req)
}
