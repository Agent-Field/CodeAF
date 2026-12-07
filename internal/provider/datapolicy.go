package provider

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

const dataCollectionDeny = "deny"
const dataCollectionDenyJSON = `"` + dataCollectionDeny + `"`

func (cfg Config) deniesDataCollection(base string) bool {
	return !cfg.Direct && hostIn(base, []string{"openrouter.ai"})
}

func withDeniedDataCollection(prefs *providerPrefs) *providerPrefs {
	var denied providerPrefs
	if prefs != nil {
		denied = *prefs
	}
	denied.DataCollection = dataCollectionDeny
	return &denied
}

// ensureDataCollectionDeny also covers requests built outside the chat encoder.
func ensureDataCollectionDeny(body []byte) []byte {
	if bytes.Contains(body, []byte(`"data_collection":`+dataCollectionDenyJSON)) {
		return body
	}
	return rewriteDataCollection(body, true)
}

// rewriteDataCollection preserves the other preferences and the numeric values
// in request bodies, including on a dispatch to a different billing door.
func rewriteDataCollection(body []byte, deny bool) []byte {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil || request == nil {
		return body
	}
	var prefs map[string]json.RawMessage
	if raw := request["provider"]; raw != nil {
		if err := json.Unmarshal(raw, &prefs); err != nil {
			return body
		}
	}
	if deny {
		if prefs == nil {
			prefs = make(map[string]json.RawMessage)
		}
		prefs["data_collection"] = json.RawMessage(dataCollectionDenyJSON)
	} else {
		if _, present := prefs["data_collection"]; !present {
			return body
		}
		delete(prefs, "data_collection")
	}
	if len(prefs) == 0 {
		delete(request, "provider")
	} else {
		encoded, err := json.Marshal(prefs)
		if err != nil {
			return body
		}
		request["provider"] = encoded
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return body
	}
	return encoded
}

// DataPolicyRefusal reads a router phrase as a hint for the ending sentence.
// Classification and retries still use structural evidence.
func DataPolicyRefusal(err error) bool {
	refusal, ok := RefusalFrom(err)
	if !ok || (refusal.Status != http.StatusNotFound && refusal.Status != http.StatusBadRequest) {
		return false
	}
	message := strings.TrimSpace(refusal.Message)
	if message == "" {
		message = refusal.Body
	}
	return strings.Contains(strings.ToLower(message), "data policy")
}
