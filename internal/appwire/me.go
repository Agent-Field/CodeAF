package appwire

import "encoding/json"

// FeatureMe: me.get answers who this computer reaches GitHub as, so a
// Personal window can show its own sources as @handle without an
// organization.
const FeatureMe = "me.get"

// Me is me.get: the GitHub login (normalized, no "@") of the token this
// computer's profile reads GitHub with, and how it was found ("gh", "token",
// "env"). Both are empty when no token resolves; a token GitHub refuses is an
// error, never a guessed handle.
type Me struct {
	Handle string `json:"handle,omitempty"`
	Via    string `json:"via,omitempty" enum:"gh,token,env"`
}

// MeReader serves me.get.
type MeReader interface {
	Me() (Me, error)
}

func init() {
	methods["me.get"] = shaped[Empty, Me](func(e Engine, raw json.RawMessage) (*Me, error) {
		r, ok := e.(MeReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve me.get")
		}
		var p Empty
		if len(raw) > 0 && string(raw) != "null" {
			if err := decodeStrict("me.get", raw, &p); err != nil {
				return nil, err
			}
		}
		out, err := r.Me()
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
