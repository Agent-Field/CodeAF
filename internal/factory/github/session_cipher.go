package github

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// SessionCipher uses a private random key beside tokens.json. File permissions
// match the host config; AES-GCM keeps access and refresh tokens out of JSON.
// A missing key for an existing ciphertext is an error, never a new identity.
func SessionCipher(file string, create bool) (cipher.AEAD, error) {
	path := filepath.Join(filepath.Dir(file), "sessions.key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && create {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		// The factory owns one serving process. Exclusive creation still
		// protects the key if two handlers initialize at the same instant.
		f, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(openErr, os.ErrExist) {
			key, err = os.ReadFile(path)
		} else if openErr != nil {
			return nil, openErr
		} else {
			_, err = f.Write(key)
			if err == nil {
				err = f.Sync()
			}
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid factory session key")
	}
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if info.Mode().Perm() != 0600 {
		if err := os.Chmod(path, 0600); err != nil {
			return nil, err
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
