package github

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

// ReadGrant is an app-provided credential kept separately from every write credential.
type ReadGrant struct {
	// An explicit disconnect must not fall back to the host profile after restart.
	Disconnected   bool      `json:"disconnected,omitempty"`
	ClientID       string    `json:"client_id,omitempty"`
	SessionID      string    `json:"session_id,omitempty"`
	Refresh        string    `json:"refresh_token,omitempty"`
	Expires        time.Time `json:"expires,omitempty"`
	RefreshExpires time.Time `json:"refresh_expires,omitempty"`
	Expired        bool      `json:"expired,omitempty"`
	Token          string    `json:"token"`
	Login          string    `json:"login"`
	GrantedAt      time.Time `json:"granted_at"`
}

// GrantPath places the private read credential beside the host's access configuration.
func GrantPath(tokensPath string) string {
	if tokensPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(tokensPath), "github-grant.json")
}

var errInvalidGrant = errors.New("invalid factory GitHub read grant")

// LoadReadGrant treats a missing grant as disconnected and refuses malformed state.
func LoadReadGrant(path string) (ReadGrant, error) {
	var grant ReadGrant
	if path == "" {
		return grant, nil
	}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return grant, nil
	}
	if err != nil {
		return grant, err
	}
	var envelope sealedGrant
	if json.Unmarshal(body, &envelope) != nil {
		return ReadGrant{}, errInvalidGrant
	}
	if envelope.Sealed != nil {
		aead, err := SessionCipher(path, false)
		if err != nil {
			return ReadGrant{}, err
		}
		n := aead.NonceSize()
		if len(envelope.Sealed) < n {
			return ReadGrant{}, errInvalidGrant
		}
		body, err = aead.Open(nil, envelope.Sealed[:n], envelope.Sealed[n:], []byte(grantPurpose))
		if err != nil {
			return ReadGrant{}, errors.New("could not decrypt GitHub grant")
		}
	}
	err = json.Unmarshal(body, &grant)
	if err != nil {
		return ReadGrant{}, errInvalidGrant
	}
	if grant.Disconnected {
		if grant != (ReadGrant{Disconnected: true}) {
			return ReadGrant{}, errInvalidGrant
		}
		return grant, nil
	}
	if grant.ClientID != "" && (envelope.Sealed == nil || grant.SessionID == "" || !grant.Expired && (grant.Refresh == "" || grant.Expires.IsZero())) {
		return ReadGrant{}, errInvalidGrant
	}
	if grant.Expired != (grant.Token == "") || grant.Login == "" || grant.GrantedAt.IsZero() || grant.Expired && grant.ClientID == "" {
		return ReadGrant{}, errInvalidGrant
	}
	return grant, err
}

// A shared grant remains encrypted after the originating session ends.
// Distinct associated data prevents swapping a grant with a session row.
const grantPurpose = "factory GitHub read grant"

type sealedGrant struct {
	Sealed []byte `json:"sealed"`
}

// SaveReadGrant replaces a private file so concurrent readers see complete credentials.
func SaveReadGrant(path string, grant ReadGrant) error {
	_, err := ReplaceReadGrant(path, grant, nil)
	return err
}

// ReplaceReadGrant lets the server persist the outgoing session's credentials
// before replacing its reader. A busy caller retries after the returned
// channel closes, releasing the session lock before waiting.
func ReplaceReadGrant(path string, grant ReadGrant, preserve func(ReadGrant) (<-chan struct{}, error)) (<-chan struct{}, error) {
	grantMu.Lock()
	defer grantMu.Unlock()
	if preserve != nil {
		state := renewals[path]
		if state.exchanging != nil {
			return state.exchanging, nil
		}
		var previous ReadGrant
		if state.pending != nil {
			previous = *state.pending
		} else {
			var err error
			previous, err = LoadReadGrant(path)
			// An explicit operator grant can repair malformed state. Preserve
			// storage errors and require a valid predecessor for App rotation.
			if err != nil && !(grant.ClientID == "" && errors.Is(err, errInvalidGrant)) {
				return nil, err
			}
		}
		if wait, err := preserve(previous); wait != nil || err != nil {
			return wait, err
		}
	}
	if err := saveReadGrant(path, grant); err != nil {
		return nil, err
	}
	delete(renewals, path)
	return nil, nil
}

func saveReadGrant(path string, grant ReadGrant) error {
	body, err := json.Marshal(grant)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if grant.ClientID != "" {
		aead, err := SessionCipher(path, true)
		if err != nil {
			return err
		}
		nonce := make([]byte, aead.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		sealed := aead.Seal(nonce, nonce, body, []byte(grantPurpose))
		body, err = json.Marshal(sealedGrant{sealed})
		if err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".github-grant-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(body); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := fsreplace.Rename(f.Name(), path); err != nil {
		return err
	}
	return fsreplace.SyncDir(filepath.Dir(path))
}

// ReadTokenAt preserves explicit host overrides; write callers still use TokenAt.
func ReadTokenAt(ctx context.Context, profileDir, path string) (string, string, error) {
	credential, via, err := ReadCredentialAt(ctx, profileDir, path, http.Client{}, time.Now)
	return credential.Token, via, err
}

// ReadCredentialAt resolves access and its cache identity from one snapshot.
func ReadCredentialAt(ctx context.Context, profileDir, path string, client http.Client, now func() time.Time) (ReadGrant, string, error) {
	// A CONFIGURED GITHUB APP IS THE ORGANIZATION'S GITHUB. Its installation
	// decides what the organization reads, so a shell token or a person's grant
	// never stands in for it, not even while GitHub refuses it.
	if app := ServerApp(); app != nil {
		token, err := app.Token(ctx)
		if err != nil {
			return ReadGrant{}, ViaApp, err
		}
		return ReadGrant{Token: token}, ViaApp, nil
	}
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(env.Value(name)); token != "" {
			return ReadGrant{Token: token}, "env", nil
		}
	}
	grant, err := CurrentGrant(ctx, path, client, now)
	if grant.ClientID != "" {
		return grant, ViaSharedApp, err
	}
	if err != nil {
		return ReadGrant{}, "", err
	}
	if grant.Disconnected {
		return ReadGrant{}, "", nil
	}
	if grant.Token != "" {
		return grant, "grant", nil
	}
	token, via := TokenAt(ctx, profileDir)
	return ReadGrant{Token: token}, via, nil
}
