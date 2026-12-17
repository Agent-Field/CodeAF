package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const dataCollectionDeny = "deny"
const dataCollectionDenyJSON = `"` + dataCollectionDeny + `"`

type googleDataContextKey struct{}

// WithGoogleData marks a request context as carrying Google user data so
// openrouter.ai requests require Zero Data Retention endpoints at send time.
func WithGoogleData(ctx context.Context) context.Context {
	if ctx == nil || hasGoogleData(ctx) {
		return ctx
	}
	return context.WithValue(ctx, googleDataContextKey{}, true)
}

func hasGoogleData(ctx context.Context) bool {
	return ctx != nil && ctx.Value(googleDataContextKey{}) == true
}

func (cfg Config) deniesDataCollection(base string) bool {
	return !cfg.Direct && hostIn(base, []string{"openrouter.ai"})
}

func withDeniedDataCollection(prefs *providerPrefs) *providerPrefs {
	return withDataPolicy(prefs, false)
}

func withDataPolicy(prefs *providerPrefs, zdr bool) *providerPrefs {
	var denied providerPrefs
	if prefs != nil {
		denied = *prefs
	}
	denied.DataCollection = dataCollectionDeny
	if zdr {
		yes := true
		denied.ZDR = &yes
	}
	return &denied
}

// ensureDataCollectionDeny also covers requests built outside the chat encoder.
func ensureDataCollectionDeny(body []byte) []byte {
	if bytes.Contains(body, []byte(`"data_collection":`+dataCollectionDenyJSON)) {
		return body
	}
	return rewriteDataPolicy(body, true, false)
}

// rewriteDataPolicy preserves the other preferences and the numeric values in
// request bodies, including on a dispatch to a different billing door.
func rewriteDataPolicy(body []byte, deny, zdr bool) []byte {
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
		if zdr {
			prefs["zdr"] = json.RawMessage("true")
		}
	} else {
		_, hasDC := prefs["data_collection"]
		_, hasZDR := prefs["zdr"]
		if !hasDC && !hasZDR {
			return body
		}
		delete(prefs, "data_collection")
		delete(prefs, "zdr")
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
