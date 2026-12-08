package factory

// ProfileAppearance identifies a person in the UI. Account handles remain the
// stable keys for sign-in, mentions, assignments and permissions.
type ProfileAppearance struct {
	ScreenName string `json:"screen_name,omitempty"`
	BadgeHue   *int   `json:"badge_hue,omitempty"`
}
