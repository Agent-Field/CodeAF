package phonepush

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
)

type APNS struct {
	Topic, Team, KeyID string
	Development        bool
	Key                *ecdsa.PrivateKey

	mu     sync.Mutex
	token  string
	issued time.Time
}

func FromEnvironment() Sender {
	if env.Get("CODEAF_PHONE_PUSH_DEV") == "1" {
		return DevSink(log.Printf)
	}
	path := env.Get("CODEAF_APNS_KEY_FILE")
	if path == "" {
		return nil
	}
	topic, team, keyID := env.Get("CODEAF_APNS_TOPIC"), env.Get("CODEAF_APNS_TEAM"), env.Get("CODEAF_APNS_KEY_ID")
	raw, err := os.ReadFile(path)
	block, _ := pem.Decode(raw)
	if err == nil && block != nil && topic != "" && team != "" && keyID != "" {
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if ec, ok := key.(*ecdsa.PrivateKey); err == nil && ok && ec.Curve == elliptic.P256() {
			return &APNS{Topic: topic, Team: team, KeyID: keyID, Key: ec, Development: env.Get("CODEAF_APNS_SANDBOX") == "1"}
		}
	}
	log.Print("phone push is unavailable: check the APNs key file, topic, team and key ID")
	return nil
}

func (a *APNS) bearer(now time.Time) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && now.Sub(a.issued) < 45*time.Minute {
		return a.token, nil
	}
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": a.KeyID})
	claims, _ := json.Marshal(map[string]any{"iss": a.Team, "iat": now.Unix()})
	encode := base64.RawURLEncoding.EncodeToString
	body := encode(header) + "." + encode(claims)
	hash := sha256.Sum256([]byte(body))
	r, s, err := ecdsa.Sign(rand.Reader, a.Key, hash[:])
	if err != nil {
		return "", err
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	a.token, a.issued = body+"."+encode(sig[:]), now
	return a.token, nil
}

func (a *APNS) Send(ctx context.Context, m Message) error {
	bearer, err := a.bearer(time.Now())
	if err != nil {
		return err
	}
	host := "https://api.push.apple.com"
	if a.Development {
		host = "https://api.sandbox.push.apple.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/3/device/"+m.Token, bytes.NewReader(m.Payload))
	if err != nil {
		return err
	}
	topic, priority := a.Topic, "5"
	switch m.Type {
	case "alert":
		priority = "10"
	case "liveactivity":
		topic += ".push-type.liveactivity"
	}
	req.Header.Set("authorization", "bearer "+bearer)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", m.Type)
	req.Header.Set("apns-priority", priority)
	req.Header.Set("apns-collapse-id", m.CollapseID)
	req.Header.Set("apns-expiration", strconv.FormatInt(m.Expires.Unix(), 10))
	req.Header.Set("content-type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("APNs delivery unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusGone {
		return ErrUnregistered
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("APNs status %d", res.StatusCode)
	}
	return nil
}
