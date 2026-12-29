package services

import (
	"regexp"
	"strings"
)

var placeholderRe = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

// Catalog returns the built-in service presets.
func Catalog() []Spec {
	return []Spec{
		{
			ID:   "whatsapp",
			Name: "WhatsApp",
			URL:  "https://web.whatsapp.com/",
		},
		{
			ID:         "telegram",
			Name:       "Telegram",
			URL:        "https://web.telegram.org/a/",
			InAppHosts: []string{"telegram.org"},
		},
		{
			ID:         "slack",
			Name:       "Slack",
			URL:        "https://app.slack.com/client",
			InAppHosts: []string{"slack.com"},
		},
		{
			ID:         "discord",
			Name:       "Discord",
			URL:        "https://discord.com/app",
			InAppHosts: []string{"discord.com"},
		},
		{
			ID:         "gmail",
			Name:       "Gmail",
			URL:        "https://mail.google.com/",
			InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
		},
		{
			ID:         "outlook",
			Name:       "Outlook",
			URL:        "https://outlook.office.com/mail/",
			InAppHosts: []string{"login.microsoftonline.com", "login.live.com", "outlook.live.com", "account.microsoft.com"},
		},
		{
			ID:         "microsoft-teams",
			Name:       "Microsoft Teams",
			URL:        "https://teams.microsoft.com/",
			InAppHosts: []string{"login.microsoftonline.com", "login.live.com", "account.microsoft.com"},
		},
		{
			ID:         "notion",
			Name:       "Notion",
			URL:        "https://www.notion.so/",
			InAppHosts: []string{"notion.so"},
		},
		{
			ID:         "todoist",
			Name:       "Todoist",
			URL:        "https://todoist.com/app/",
			InAppHosts: []string{"todoist.com", "app.todoist.com"},
		},
		{
			ID:         "trello",
			Name:       "Trello",
			URL:        "https://trello.com/",
			InAppHosts: []string{"id.atlassian.com", "www.atlassian.com"},
		},
		{
			ID:         "harvest",
			Name:       "Harvest",
			URL:        "https://{{workspace}}.harvestapp.com/",
			InAppHosts: []string{"id.getharvest.com"},
		},
		{
			ID:         "asana-harvest",
			Name:       "Asana",
			URL:        "https://app.asana.com/",
			InAppHosts: []string{"accounts.google.com"},
		},
		{
			ID:         "jira",
			Name:       "Jira",
			URL:        "https://{{site}}.atlassian.net/",
			InAppHosts: []string{"id.atlassian.com", "auth.atlassian.com", "*.atlassian.net"},
		},
		{
			ID:         "github",
			Name:       "GitHub",
			URL:        "https://github.com/",
			InAppHosts: []string{"github.com"},
		},
		{
			ID:         "google-calendar",
			Name:       "Google Calendar",
			URL:        "https://calendar.google.com/",
			InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
		},
		{
			ID:         "google-drive",
			Name:       "Google Drive",
			URL:        "https://drive.google.com/",
			InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
		},
		{
			ID:         "google-chat",
			Name:       "Google Chat",
			URL:        "https://chat.google.com/",
			InAppHosts: []string{"accounts.google.com", "mail.google.com", "workspace.google.com"},
		},
		{
			ID:         "gemini",
			Name:       "Gemini",
			URL:        "https://gemini.google.com/",
			InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
		},
		{
			ID:         "bitbucket",
			Name:       "Bitbucket",
			URL:        "https://bitbucket.org/",
			InAppHosts: []string{"id.atlassian.com", "auth.atlassian.com", "*.atlassian.com", "*.atlassian.net", "*.bitbucket.org"},
		},
		{
			ID:         "antigravity",
			Name:       "Antigravity",
			URL:        "https://antigravity.google.com/remote",
			InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
		},
		{
			ID:             "figma",
			Name:           "Figma",
			URL:            "https://www.figma.com/",
			InAppHosts:     []string{"figma.com", "*.figma.com", "accounts.google.com"},
			AuthPopupPaths: []string{"sso"},
		},
		{
			ID:         "penpot",
			Name:       "Penpot",
			URL:        "https://penpot.app/",
			InAppHosts: []string{"penpot.app", "*.penpot.app", "accounts.google.com"},
		},
		{
			ID:         "gitlab",
			Name:       "GitLab",
			URL:        "https://gitlab.com/",
			InAppHosts: []string{"gitlab.com"},
		},
		{
			ID:         "miro",
			Name:       "Miro",
			URL:        "https://miro.com/",
			InAppHosts: []string{"miro.com", "*.miro.com", "accounts.google.com"},
		},
	}
}

func catalogSpec(id string) Spec {
	for _, spec := range Catalog() {
		if spec.ID == id {
			return spec
		}
	}
	return Spec{}
}

// presetFor returns the built-in preset for id, including legacy aliases and
// second instances named "<preset>-N" (AllocID appends -N to later copies),
// or the zero Spec when id names a custom service.
func presetFor(id string) Spec {
	if spec := catalogSpec(id); spec.ID != "" {
		return spec
	}
	if legacy := legacySpec(id); legacy.ID != "" {
		return legacy
	}
	if i := strings.LastIndexByte(id, '-'); i > 0 && allDigits(id[i+1:]) {
		base := id[:i]
		if spec := catalogSpec(base); spec.ID != "" {
			return spec
		}
		return legacySpec(base)
	}
	return Spec{}
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func legacySpec(id string) Spec {
	if id == "gmail-2" {
		spec := catalogSpec("gmail")
		spec.ID = "gmail-2"
		spec.Name = "Gmail 2"
		return spec
	}
	return Spec{}
}

// Placeholders returns the unique placeholder names in the URL template, in
// order of first appearance. The result is empty and non-nil when the URL has
// no placeholder.
func (s Spec) Placeholders() []string {
	return Placeholders(s.URL)
}

// Placeholders returns the unique placeholder names in rawURL, in order of
// first appearance.
func Placeholders(rawURL string) []string {
	matches := placeholderRe.FindAllStringSubmatch(rawURL, -1)
	seen := make(map[string]struct{}, len(matches))
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		if _, dup := seen[m[1]]; dup {
			continue
		}
		seen[m[1]] = struct{}{}
		names = append(names, m[1])
	}
	return names
}
