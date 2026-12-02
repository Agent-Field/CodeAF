package store

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type AfiSourceGrant struct {
	ID     string
	Rev    int
	Scopes []string
	Sealed string
	// Account is the address the provider's profile gave for this grant at
	// its last read; a new grant starts without one.
	Account string `json:",omitempty"`
}

type AfiSourceToken struct {
	Access  string
	Refresh string
	Expiry  time.Time
}

func (g AfiSourceGrant) aad(owner, source string) []byte {
	return []byte(strings.Join([]string{"factory-afi-source-v1", factory.NormalizeHandle(owner), source, g.ID, strconv.Itoa(g.Rev)}, "\x00"))
}

func (g *AfiSourceGrant) Seal(key []byte, owner, source string, token AfiSourceToken) error {
	plain, err := json.Marshal(token)
	if err != nil {
		return err
	}
	defer zero(plain)
	g.Sealed, err = sealGCM(key, plain, g.aad(owner, source))
	return err
}

func (g AfiSourceGrant) Open(key []byte, owner, source string) (AfiSourceToken, error) {
	var token AfiSourceToken
	plain, err := openGCM(key, g.Sealed, g.aad(owner, source))
	if err != nil {
		return token, err
	}
	defer zero(plain)
	err = json.Unmarshal(plain, &token)
	return token, err
}
