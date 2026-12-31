package redisx

import (
	"errors"
)

// ErrSecretNotFound is what a SecretStore returns for a key it does not
// hold.
var ErrSecretNotFound = errors.New("secret not found")

// SecretStore keeps connection secrets out of the profiles file: the
// system's credential store (the login Keychain on macOS through MyGo's
// Secrets, the Secret Service on Linux, the Credential Manager on
// Windows). Set one with SetSecretStore; while none is set, or when it
// fails, secrets stay in connections.json (which is owner-only, 0600).
type SecretStore interface {
	Set(key, value string) error
	// Get returns ErrSecretNotFound (or an error wrapping it) for a key
	// that was never stored.
	Get(key string) (string, error)
	Delete(key string) error
}

var secretStore SecretStore

// SetSecretStore sets the store SaveProfiles and LoadProfiles keep secrets
// in. Call it once at startup, before loading the profiles.
// Passing nil puts secrets back in the file.
func SetSecretStore(s SecretStore) { secretStore = s }

// secretKey is the key a profile's Redis password is kept under. The
// unsuffixed name is kept for compatibility with stores created by older
// versions; the other secrets use a suffix.
func secretKey(id string) string { return "connection." + id }

// secretFields lists every secret a profile can carry with the suffix of
// its store key ("" for the Redis password). All of them are redacted from
// exported JSON by ExportProfilesJSON.
func secretFields(p *Profile) []struct {
	field  *string
	suffix string
} {
	return []struct {
		field  *string
		suffix string
	}{
		{&p.Password, ""},
		{&p.SentinelPass, ".sentinelPassword"},
		{&p.SSHPassword, ".sshPassword"},
		{&p.SSHKeyPass, ".sshKeyPassphrase"},
	}
}

func storeKey(id, suffix string) string { return secretKey(id) + suffix }

// moveSecret moves *field into the store under key, emptying the field and
// reporting whether it went. A store that fails (a locked keyring, a
// signed-again app the user declined, a system without one) leaves the
// secret in the profile so the connection still works.
//
// The store is only written when it does not already hold this value:
// saving for an unrelated reason (a concurrency change, a rename) must
// not rewrite every keychain item.
func moveSecret(store SecretStore, key string, field *string) bool {
	if store == nil || *field == "" || key == "" {
		return false
	}
	if cur, err := store.Get(key); err == nil && cur == *field {
		*field = ""
		return true
	}
	if err := store.Set(key, *field); err != nil {
		return false
	}
	*field = ""
	return true
}

// restoreSecret fills an empty secret from the store, when the store holds
// one for the key.
func restoreSecret(store SecretStore, key string, field *string) {
	if store == nil || *field != "" || key == "" {
		return
	}
	if v, err := store.Get(key); err == nil {
		*field = v
	}
}

// secretsToStore moves p's secrets into the store, emptying the fields,
// and reports whether all of them went.
func (p *Profile) secretsToStore() bool {
	if secretStore == nil || p.ID == "" {
		return false
	}
	all := true
	for _, s := range secretFields(p) {
		if !moveSecret(secretStore, storeKey(p.ID, s.suffix), s.field) {
			all = false
		}
	}
	return all
}

// secretsFromStore fills empty secrets from the store, when it holds them.
func (p *Profile) secretsFromStore() {
	if secretStore == nil || p.ID == "" {
		return
	}
	for _, s := range secretFields(p) {
		restoreSecret(secretStore, storeKey(p.ID, s.suffix), s.field)
	}
}

// forgetSecrets deletes the stored secrets of profiles that are no longer
// saved. old holds the profile IDs the file had before.
func forgetSecrets(old []string, keep map[string]bool) {
	if secretStore == nil {
		return
	}
	for _, id := range old {
		if id == "" || keep[id] {
			continue
		}
		for _, suffix := range []string{"", ".sentinelPassword", ".sshPassword", ".sshKeyPassphrase"} {
			_ = secretStore.Delete(storeKey(id, suffix))
		}
	}
}
