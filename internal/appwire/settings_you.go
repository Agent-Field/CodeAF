package appwire

// FeatureSettingsYou announces settings.get's `you`: the person this engine
// runs for, by the name their computer account carries. It gives a
// personal-mode window a name for "Hi <name>" without a sign-in.
const FeatureSettingsYou = "settings.you"

// SettingsYou is the computer account's full name, or its login when the
// account has no full name (Source says which).
type SettingsYou struct {
	Name   string `json:"name"`
	Source string `json:"source" enum:"account_name,login"`
}

// YouSettingsServer marks an engine whose settings.get carries `you`.
type YouSettingsServer interface{ YouSettings() }

func withYouSettingsFeature(h Hello, e Engine) Hello {
	if _, ok := e.(YouSettingsServer); !ok {
		return h
	}
	return withFeature(h, FeatureSettingsYou)
}
