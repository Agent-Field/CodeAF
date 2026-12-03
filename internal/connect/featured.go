package connect

type FeaturedWords struct {
	What string `json:"what"`
	Does string `json:"does"`
}

func Featured() ([]string, map[string]FeaturedWords) {
	return []string{GitHubID, "google", "slack", "notion", "sentry"}, map[string]FeaturedWords{
		GitHubID: {"Repositories, issues and pull requests", "GitHub's own tools. Afi reads your code, issues and pull requests; anything that changes them asks first. The Factory uses this same connection."},
		"google": {"Gmail and Calendar", "Afi searches and reads your mail, sees your calendar and adds events. Sending mail and inviting people ask first."},
		"slack":  {"Channels, threads and DMs", "Afi searches and reads your Slack across the workspaces you sign in to. Sending a message asks first."},
		"notion": {"Pages, databases and search", "Notion's own tools. Afi reads and searches your workspace; anything that changes a page asks first."},
		"sentry": {"Issues, events and releases", "Sentry's own tools. Afi reads the errors behind a bug and checks a release; anything that acts asks first."},
	}
}
