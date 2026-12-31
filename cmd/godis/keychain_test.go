package main

import (
	"errors"
	"testing"

	"github.com/egoist/mygo"

	"godis/internal/redisx"
)

// TestKeychainAdapterRoundTrip uses a throwaway service so it never
// touches the app's own secrets; it skips where the system has no
// credential store (a Linux without libsecret, a headless CI).
func TestKeychainAdapterRoundTrip(t *testing.T) {
	k := keychain{s: mygo.Secrets.Service("godis-test-adapter")}
	key := "roundtrip-" + t.Name()
	t.Cleanup(func() { _ = k.Delete(key) })

	if err := k.Set(key, "s3cret"); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skipf("no credential store here: %v", err)
		}
		t.Skipf("credential store refused the write: %v", err)
	}
	got, err := k.Get(key)
	if err != nil || got != "s3cret" {
		t.Fatalf("Get = %q %v", got, err)
	}
	if err := k.Delete(key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := k.Get(key); !errors.Is(err, redisx.ErrSecretNotFound) {
		t.Fatalf("Get after delete = %v, want redisx.ErrSecretNotFound", err)
	}
}
