package services

// Preset is a common service offered in the Add Service modal.
type Preset struct {
	ID         string
	Name       string
	URL        string
	InAppHosts []string
}

// PopularPresets returns the common services offered in the Add Service modal.
func PopularPresets() []Preset {
	return []Preset{
		{
			ID:   "whatsapp",
			Name: "WhatsApp",
			URL:  "https://web.whatsapp.com/",
		},
		{
			ID:         "telegram",
			Name:       "Telegram",
			URL:        "https://web.telegram.org/",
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
			ID:         "harvest",
			Name:       "Harvest",
			URL:        "https://{{workspace}}.harvestapp.com/",
			InAppHosts: []string{"*.harvestapp.com", "id.getharvest.com"},
		},
		{
			ID:         "trello",
			Name:       "Trello",
			URL:        "https://trello.com/",
			InAppHosts: []string{"id.atlassian.com", "www.atlassian.com"},
		},
		{
			ID:         "asana",
			Name:       "Asana",
			URL:        "https://app.asana.com/",
			InAppHosts: []string{"accounts.google.com"},
		},
		{
			ID:         "jira",
			Name:       "Jira",
			URL:        "https://id.atlassian.com/login",
			InAppHosts: []string{"id.atlassian.com", "start.atlassian.com", "*.atlassian.net"},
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
	}
}

// PresetByID returns the preset with id, if any.
func PresetByID(id string) (Preset, bool) {
	for _, p := range PopularPresets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
