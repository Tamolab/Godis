package main

import (
	"errors"

	"github.com/egoist/mygo"

	"godis/internal/redisx"
)

// keychain keeps connection passwords in the system's credential store
// through MyGo's Secrets: the login Keychain on macOS, the Secret Service
// on Linux, the Credential Manager on Windows. When the store refuses (a
// locked keyring, a system without one), redisx puts the password back
// in connections.json, so a refused store never loses a connection.
type keychain struct {
	s mygo.SecretsModule
}

func (k keychain) Set(key, value string) error { return k.s.Set(key, []byte(value)) }

func (k keychain) Get(key string) (string, error) {
	b, err := k.s.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", redisx.ErrSecretNotFound
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (k keychain) Delete(key string) error { return k.s.Delete(key) }
