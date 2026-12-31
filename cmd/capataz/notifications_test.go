package main

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"github.com/EstebanForge/Capataz/internal/services"
)

type fakeNotification struct {
	opts    mygo.NotificationOptions
	showErr error
	shown   int
	closed  int
	onClick func()
}

func (f *fakeNotification) Show() error {
	f.shown++
	return f.showErr
}

func (f *fakeNotification) Close() {
	f.closed++
}

func (f *fakeNotification) OnClick(fn func()) func() {
	f.onClick = fn
	return func() { f.onClick = nil }
}

func TestServiceOriginNormalization(t *testing.T) {
	cases := map[string]string{
		"https://Web.WhatsApp.COM/":      "https://web.whatsapp.com",
		"https://mail.google.com:443/a":  "https://mail.google.com",
		"http://localhost:80/test":       "http://localhost",
		"https://app.slack.com:8443/foo": "https://app.slack.com:8443",
		"http://[::1]:8080/x":            "http://[::1]:8080",
		"not a url":                      "",
		"":                               "",
	}
	for in, want := range cases {
		if got := serviceOrigin(in); got != want {
			t.Errorf("serviceOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildNotificationPreload(t *testing.T) {
	if got := buildNotificationPreload(""); got != "" {
		t.Fatalf("empty origin should return empty preload, got %q", got)
	}
	if got := buildNotificationPreload("http://example.com"); got != "" {
		t.Fatalf("insecure origin should return empty preload, got %q", got)
	}
	if got := buildNotificationPreload("not a url"); got != "" {
		t.Fatalf("invalid origin should return empty preload, got %q", got)
	}

	preload := buildNotificationPreload("https://Web.WhatsApp.com:443")
	for _, want := range []string{
		`"https://web.whatsapp.com"`,
		"window.mygo.call",
		"capatazui.ShowNotification",
		"capatazui.CloseNotification",
		"__capatazNotifyClick",
		"extends EventTarget",
		"window.Notification",
		"requestPermission",
		"ServiceWorkerRegistration",
		"showNotification",
		"permissions",
	} {
		if !strings.Contains(preload, want) {
			t.Fatalf("preload missing %q:\n%s", want, preload)
		}
	}

	if buildNotificationPreload("http://localhost:3000") == "" {
		t.Fatal("localhost origin should be allowed")
	}
}

func TestServiceNotificationIDNoCollisions(t *testing.T) {
	a := serviceNotificationID("slack", webNotificationRequest{ID: "2-tag-x"})
	b := serviceNotificationID("slack-2", webNotificationRequest{Tag: "x"})
	if a == b {
		t.Fatalf("cross-service ID collision: both produced %q", a)
	}

	c := serviceNotificationID("wa", webNotificationRequest{Tag: "会話1"})
	d := serviceNotificationID("wa", webNotificationRequest{Tag: "1"})
	if c == d {
		t.Fatalf("non-ASCII tag collision: both produced %q", c)
	}

	e := serviceNotificationID("wa", webNotificationRequest{Tag: "same"})
	f := serviceNotificationID("wa", webNotificationRequest{Tag: "same"})
	if e != f {
		t.Fatalf("same tag should produce stable ID: %q != %q", e, f)
	}
}

func TestSanitizeNotification(t *testing.T) {
	if _, ok := sanitizeNotificationForOS("wa", "WhatsApp", webNotificationRequest{}, false); ok {
		t.Fatal("empty notification should be rejected")
	}
	if _, ok := sanitizeNotificationForOS("wa", "WhatsApp", webNotificationRequest{Title: "   \x00\x07  ", Body: "\x1b"}, false); ok {
		t.Fatal("control-char-only notification should be rejected")
	}

	longTitle := strings.Repeat("a", 200)
	longBody := strings.Repeat("b", 700)
	opts, ok := sanitizeNotificationForOS("wa", "WhatsApp", webNotificationRequest{
		Title:  "  " + longTitle + "\x00  ",
		Body:   "line1\nline2\t" + longBody + "\x07",
		Tag:    strings.Repeat("t", 200),
		Silent: true,
	}, false)
	if !ok {
		t.Fatal("valid notification should be accepted")
	}
	if utf8.RuneCountInString(opts.Title) != 120 {
		t.Fatalf("title rune length = %d, want 120", utf8.RuneCountInString(opts.Title))
	}
	if opts.Subtitle != "WhatsApp" {
		t.Fatalf("subtitle = %q, want WhatsApp", opts.Subtitle)
	}
	if !strings.HasPrefix(opts.Body, "line1\nline2\t") {
		t.Fatalf("body should preserve newline and tab, got %q", opts.Body[:20])
	}
	if utf8.RuneCountInString(opts.Body) != 500 {
		t.Fatalf("body rune length = %d, want 500", utf8.RuneCountInString(opts.Body))
	}
	if !opts.Silent {
		t.Fatal("silent flag should be preserved")
	}
	if opts.Group != "capataz-wa" {
		t.Fatalf("group = %q, want capataz-wa", opts.Group)
	}

	linuxOpts, ok := sanitizeNotificationForOS("wa", "A & B <1>", webNotificationRequest{
		Title: "Hi",
		Body:  "<b>bold</b> & more",
	}, true)
	if !ok {
		t.Fatal("linux notification should be accepted")
	}
	if linuxOpts.Subtitle != "A &amp; B &lt;1&gt;" {
		t.Fatalf("linux subtitle not escaped: %q", linuxOpts.Subtitle)
	}
	if linuxOpts.Body != "&lt;b&gt;bold&lt;/b&gt; &amp; more" {
		t.Fatalf("linux body not escaped: %q", linuxOpts.Body)
	}

	bodyOnly, ok := sanitizeNotificationForOS("gmail", "Gmail", webNotificationRequest{
		ID:   "msg-1",
		Body: "New message",
	}, false)
	if !ok {
		t.Fatal("body-only notification should be accepted")
	}
	if bodyOnly.Title != "Gmail" {
		t.Fatalf("title = %q, want Gmail", bodyOnly.Title)
	}
	if bodyOnly.Subtitle != "" {
		t.Fatalf("subtitle = %q, want empty", bodyOnly.Subtitle)
	}
}

func TestWebNotificationHubLifecycle(t *testing.T) {
	var created []*fakeNotification
	var clickedID string
	snap := webNotifyCallerSnapshot{
		serviceID:   "wa",
		serviceName: "WhatsApp",
		allowed:     true,
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	hub := &webNotificationHub{
		active:  make(map[string]trackedNotification),
		limiter: newNotifyLimiter(2, time.Minute),
		now:     func() time.Time { return now },
		send: func(opts mygo.NotificationOptions) activeNotification {
			n := &fakeNotification{opts: opts}
			created = append(created, n)
			return n
		},
		lookup: func(_ *mygo.Page) (webNotifyCallerSnapshot, bool) {
			return snap, true
		},
		onClick: func(_ webNotifyCallerSnapshot, clientID string) {
			clickedID = clientID
		},
	}

	// Empty notifications do not consume rate-limit quota.
	if err := hub.show(nil, webNotificationRequest{}); err != nil {
		t.Fatalf("empty notification returned error: %v", err)
	}
	if len(created) != 0 {
		t.Fatalf("empty notification should not call send")
	}

	if err := hub.show(nil, webNotificationRequest{ID: "m1", Title: "Alice", Body: "Hey"}); err != nil {
		t.Fatalf("show 1 failed: %v", err)
	}
	if err := hub.show(nil, webNotificationRequest{ID: "m2", Title: "Bob", Body: "Yo"}); err != nil {
		t.Fatalf("show 2 failed: %v", err)
	}
	if err := hub.show(nil, webNotificationRequest{ID: "m3", Title: "Carol", Body: "Hi"}); err == nil {
		t.Fatal("third notification inside rate window should fail")
	}

	// Close acts on the real stored notification object.
	if err := hub.close(nil, webNotificationRequest{ID: "m1"}); err != nil {
		t.Fatalf("close failed: %v", err)
	}
	if created[0].closed != 1 {
		t.Fatalf("expected stored notification m1 to be closed once, got %d", created[0].closed)
	}
	// Closing again is a no-op.
	if err := hub.close(nil, webNotificationRequest{ID: "m1"}); err != nil {
		t.Fatalf("second close failed: %v", err)
	}
	if created[0].closed != 1 {
		t.Fatalf("expected m1 close count to stay 1, got %d", created[0].closed)
	}

	// Click invokes callback with client ID and removes tracked entry.
	created[1].onClick()
	if clickedID != "m2" {
		t.Fatalf("clickedID = %q, want m2", clickedID)
	}
	if len(hub.active) != 0 {
		t.Fatalf("expected active map empty after close+click, got %d", len(hub.active))
	}
}

func TestWebNotificationHubErrorsAndClear(t *testing.T) {
	showErr := errors.New("denied")
	var last *fakeNotification
	currentSnap := webNotifyCallerSnapshot{serviceID: "wa", serviceName: "WhatsApp", allowed: true}
	hub := &webNotificationHub{
		active:  make(map[string]trackedNotification),
		limiter: newNotifyLimiter(10, time.Minute),
		now:     time.Now,
		send: func(opts mygo.NotificationOptions) activeNotification {
			last = &fakeNotification{opts: opts, showErr: showErr}
			return last
		},
		lookup: func(_ *mygo.Page) (webNotifyCallerSnapshot, bool) {
			if currentSnap.serviceID == "" {
				return webNotifyCallerSnapshot{}, false
			}
			return currentSnap, true
		},
	}

	// Show error is returned and entry is removed from active map.
	if err := hub.show(nil, webNotificationRequest{ID: "e1", Title: "Fail"}); !errors.Is(err, showErr) {
		t.Fatalf("expected showErr, got %v", err)
	}
	if len(hub.active) != 0 {
		t.Fatalf("failed show must not remain active, got %d", len(hub.active))
	}

	// Disallowed origin rejected.
	currentSnap.allowed = false
	if err := hub.show(nil, webNotificationRequest{ID: "e2", Title: "Blocked"}); err == nil {
		t.Fatal("disallowed origin should be rejected")
	}

	// Unknown page rejected.
	currentSnap.serviceID = ""
	if err := hub.show(nil, webNotificationRequest{ID: "e3", Title: "Unknown"}); err == nil {
		t.Fatal("unknown page should be rejected")
	}

	// clearService closes only that service's notifications.
	waNote := &fakeNotification{}
	slackNote := &fakeNotification{}
	hub.active["capataz:wa:i:1"] = trackedNotification{serviceID: "wa", note: waNote}
	hub.active["capataz:slack:i:1"] = trackedNotification{serviceID: "slack", note: slackNote}
	hub.clearService("wa")
	if waNote.closed != 1 || slackNote.closed != 0 {
		t.Fatalf("clearService closed wa=%d slack=%d, want 1/0", waNote.closed, slackNote.closed)
	}
}

func TestNotifyLimiter(t *testing.T) {
	lim := newNotifyLimiter(2, time.Minute)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	if !lim.allow("wa", now) {
		t.Fatal("first call should be allowed")
	}
	if !lim.allow("wa", now.Add(10*time.Second)) {
		t.Fatal("second call should be allowed")
	}
	if lim.allow("wa", now.Add(20*time.Second)) {
		t.Fatal("third call inside window should be denied")
	}
	if !lim.allow("slack", now.Add(20*time.Second)) {
		t.Fatal("different service should have independent quota")
	}
	if !lim.allow("wa", now.Add(61*time.Second)) {
		t.Fatal("call after window should be allowed")
	}
}

func TestEntryForPageNilAndMissing(t *testing.T) {
	r := newServiceRuntime([]services.Spec{
		{ID: "wa", Name: "WhatsApp", URL: "https://web.whatsapp.com"},
	}, runtimeDeps{
		Now: time.Now,
	})
	if got := r.EntryForPage(nil); got != nil {
		t.Fatalf("expected nil for nil page, got %v", got)
	}
}
