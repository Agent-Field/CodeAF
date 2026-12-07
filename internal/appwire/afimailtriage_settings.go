package appwire

// FeatureSettingsAfiMailTriage announces the live Afi mail triage switch.
const FeatureSettingsAfiMailTriage = "settings.afi_mail_triage"

// AfiMailTriageSettingsServer marks an engine that serves the switch, including
// when mail triage is off.
type AfiMailTriageSettingsServer interface{ AfiMailTriageSettings() }

func withAfiMailTriageSettingsFeature(h Hello, e Engine) Hello {
	if _, ok := e.(AfiMailTriageSettingsServer); !ok {
		return h
	}
	return withFeature(h, FeatureSettingsAfiMailTriage)
}
