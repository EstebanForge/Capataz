package services

import (
	"testing"
)

func TestDefaultServices(t *testing.T) {
	list := Default()
	if len(list) != 6 {
		t.Fatalf("got %d services, want 6", len(list))
	}

	seenID := make(map[string]bool, len(list))
	for _, svc := range list {
		if svc.ID == "" || svc.Name == "" || svc.URL == "" {
			t.Fatalf("service has empty required field: %+v", svc)
		}
		if seenID[svc.ID] {
			t.Fatalf("duplicate service id: %q", svc.ID)
		}
		seenID[svc.ID] = true
		if svc.SessionName() == "" {
			t.Fatalf("empty session name for %q", svc.ID)
		}
		if svc.ID == "whatsapp" && svc.UserAgent != SafariMacUserAgent {
			t.Fatalf("whatsapp user agent = %q, want %q", svc.UserAgent, SafariMacUserAgent)
		}
	}
}

func TestParseUnreadCount(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  int
	}{
		{name: "empty", title: "", want: 0},
		{name: "no badge", title: "Inbox - user@example.com - Gmail", want: 0},
		{name: "prefix parens", title: "(3) WhatsApp", want: 3},
		{name: "prefix parens spaced", title: "(12) Slack | Workspace", want: 12},
		{name: "prefix with plus", title: "(99+) WhatsApp", want: 99},
		{name: "gmail inbox count", title: "Inbox (7) - user@example.com - Gmail", want: 7},
		{name: "asana count", title: "● My Tasks (4) - Asana", want: 4},
		{name: "bracket count", title: "[5] Slack", want: 5},
		{name: "zero count", title: "(0) Inbox", want: 0},
		{name: "non numeric parens", title: "Docs (Beta) - Asana", want: 0},
		{name: "year in parens", title: "Roadmap (2026) - Asana", want: 0},
		{name: "leading bullet and dot", title: "• (2) Slack", want: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseUnreadCount(tc.title)
			if got != tc.want {
				t.Errorf("ParseUnreadCount(%q) = %d, want %d", tc.title, got, tc.want)
			}
		})
	}
}

func TestParseVmRSSKB(t *testing.T) {
	tests := []struct {
		name   string
		status string
		want   int64
		wantOK bool
	}{
		{
			name:   "valid proc status",
			status: "Name:\tWebKitWebProces\nState:\tS (sleeping)\nVmRSS:\t  123456 kB\nThreads:\t12\n",
			want:   123456,
			wantOK: true,
		},
		{
			name:   "missing field",
			status: "Name:\tfoo\nVmSize:\t999999 kB\n",
			want:   0,
			wantOK: false,
		},
		{
			name:   "malformed value",
			status: "VmRSS:\tnotanumber kB\n",
			want:   0,
			wantOK: false,
		},
		{
			name:   "empty",
			status: "",
			want:   0,
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseVmRSSKB(tc.status)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("parseVmRSSKB() = (%d, %v), want (%d, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestSumUniqueRSSKB(t *testing.T) {
	read := func(pid int) (int64, bool) {
		switch pid {
		case 10:
			return 50000, true
		case 20:
			return 120000, true
		case 30:
			return 0, false
		default:
			return 0, false
		}
	}

	got := sumUniqueRSSKB([]int{0, -1, 10, 20, 10, 30, 20}, read)
	if got != 170000 {
		t.Fatalf("sumUniqueRSSKB() = %d, want 170000", got)
	}
}

func TestFormatMB(t *testing.T) {
	tests := []struct {
		kb   int64
		want string
	}{
		{kb: 0, want: "0 MB"},
		{kb: 512, want: "1 MB"},
		{kb: 1024 * 64, want: "64 MB"},
		{kb: 1024 * 1234, want: "1234 MB"},
	}

	for _, tc := range tests {
		if got := FormatMB(tc.kb); got != tc.want {
			t.Errorf("FormatMB(%d) = %q, want %q", tc.kb, got, tc.want)
		}
	}
}

func TestShortURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		max  int
		want string
	}{
		{name: "empty", raw: "", max: 40, want: ""},
		{name: "short kept", raw: "https://app.asana.com/", max: 40, want: "https://app.asana.com/"},
		{
			name: "long oauth stripped query and trimmed",
			raw:  "https://accounts.google.com/v3/signin/identifier?continue=https://mail.google.com/mail/u/0/&dsh=S-1234567890",
			max:  48,
			want: "accounts.google.com/v3/signin/identifier",
		},
		{
			name: "long path truncated",
			raw:  "https://example.com/a/very/long/path/that/exceeds/the/display/limit",
			max:  30,
			want: "example.com/a/very/long/pat...",
		},
		{name: "invalid url falls back", raw: "not a url", max: 5, want: "no..."},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShortURL(tc.raw, tc.max); got != tc.want {
				t.Errorf("ShortURL(%q, %d) = %q, want %q", tc.raw, tc.max, got, tc.want)
			}
		})
	}
}
