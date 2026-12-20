package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

const dataCollectionDeny = "deny"
const dataCollectionDenyJSON = `"` + dataCollectionDeny + `"`

// ErrGoogleZDRRequired is returned when a Google-data request to openrouter.ai
// would leave without both provider.zdr = true and provider.data_collection = "deny",
// so the request is refused before transport.
var ErrGoogleZDRRequired = errors.New("The request was not sent because zero data retention could not be set for Gmail or Calendar data.")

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

// applyDataPolicy enforces OpenRouter's data_collection and Google ZDR policy
// on every OpenRouter send (chat, document, media). Google-data requests to
// openrouter.ai fail closed if the final body cannot carry both provider.zdr = true
// and provider.data_collection = "deny".
func applyDataPolicy(ctx context.Context, cfg Config, baseURL string, body []byte) ([]byte, error) {
	zdr := hasGoogleData(ctx)
	if cfg.deniesDataCollection(baseURL) {
		if baseURL == cfg.BaseURL && !zdr {
			body = ensureDataCollectionDeny(body)
		} else {
			// The original body can have a tool schema with the same field name,
			// and Google data requests must also carry provider.zdr = true.
			body = rewriteDataPolicy(body, true, zdr)
		}
		if zdr && !hasGoogleZDRPolicy(body) {
			return nil, ErrGoogleZDRRequired
		}
		return body, nil
	}
	if baseURL != cfg.BaseURL && cfg.deniesDataCollection(cfg.BaseURL) {
		// A plan overflow can reuse a body built for the original door.
		body = rewriteDataPolicy(body, false, false)
	}
	return body, nil
}

// hasGoogleZDRPolicy verifies that the final JSON request body is an object
// carrying provider.zdr == true and provider.data_collection == "deny".
func hasGoogleZDRPolicy(body []byte) bool {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil || request == nil {
		return false
	}
	raw, ok := request["provider"]
	if !ok {
		return false
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(raw, &prefs); err != nil || prefs == nil {
		return false
	}
	var zdr bool
	if err := json.Unmarshal(prefs["zdr"], &zdr); err != nil || !zdr {
		return false
	}
	var collection string
	if err := json.Unmarshal(prefs["data_collection"], &collection); err != nil || collection != dataCollectionDeny {
		return false
	}
	return true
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
	lower := strings.ToLower(message)
	return strings.Contains(lower, "data policy") || strings.Contains(lower, "zero data retention")
}
