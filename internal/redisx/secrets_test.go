package redisx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// memStore is a SecretStore in memory; fail makes Set fail, as a locked
// keyring would.
type memStore struct {
	mu   sync.Mutex
	vals map[string]string
	fail bool
	gets int
	dels []string
	sets int
}

func newMemStore() *memStore { return &memStore{vals: map[string]string{}} }

func (m *memStore) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("keyring locked")
	}
	m.sets++
	m.vals[key] = value
	return nil
}

func (m *memStore) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	if v, ok := m.vals[key]; ok {
		return v, nil
	}
	return "", ErrSecretNotFound
}

func (m *memStore) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dels = append(m.dels, key)
	delete(m.vals, key)
	return nil
}

func tempConfig(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
}

func TestPasswordsInSecretStore(t *testing.T) {
	tempConfig(t)
	store := newMemStore()
	SetSecretStore(store)
	t.Cleanup(func() { SetSecretStore(nil) })

	ps := []Profile{
		{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "s3cret"},
		{Name: "cache", Mode: ModeCluster, Addrs: []string{"10.0.0.1:7001"}},
	}
	for i := range ps {
		ps[i].Normalize()
	}
	if err := SaveProfiles(ps); err != nil {
		t.Fatal(err)
	}

	// The file holds no password any more; the store has it under the ID.
	data, err := os.ReadFile(ProfilesPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "s3cret") {
		t.Errorf("connections.json still holds the password:\n%s", data)
	}
	if got := store.vals[secretKey(ps[0].ID)]; got != "s3cret" {
		t.Errorf("store[%s] = %q", secretKey(ps[0].ID), got)
	}
	// Saving did not change the profile slice the caller holds.
	if ps[0].Password != "s3cret" {
		t.Errorf("SaveProfiles emptied the caller's password")
	}

	// Loading fills the password back from the store.
	got := LoadProfiles()
	if len(got) != 2 || got[0].Password != "s3cret" || got[1].Password != "" {
		t.Fatalf("loaded = %+v", got)
	}

	// A password the file still holds (written before a store was set) wins
	// and is not asked for from the store.
	SetSecretStore(nil)
	plain := []Profile{ps[0], ps[1]}
	plain[0].Password = "s3cret"
	if err := SaveProfiles(plain); err != nil {
		t.Fatal(err)
	} // no store: the password goes back into the file
	if data, _ := os.ReadFile(ProfilesPath()); !strings.Contains(string(data), "s3cret") {
		t.Fatalf("without a store the password should be in the file:\n%s", data)
	}
	SetSecretStore(store)
	got = LoadProfiles()
	if got[0].Password != "s3cret" {
		t.Fatalf("password from the file lost: %+v", got)
	}

	// Removing a profile deletes its stored password.
	if err := SaveProfiles([]Profile{got[1]}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.vals[secretKey(ps[0].ID)]; ok {
		t.Errorf("secret of the removed profile still in the store")
	}
	found := false
	for _, d := range store.dels {
		if d == secretKey(ps[0].ID) {
			found = true
		}
	}
	if !found {
		t.Errorf("store deletions = %v, want %s", store.dels, secretKey(ps[0].ID))
	}
}

func TestFailedSaveKeepsSecrets(t *testing.T) {
	tempConfig(t)
	store := newMemStore()
	SetSecretStore(store)
	t.Cleanup(func() { SetSecretStore(nil) })

	p := Profile{Name: "a", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "pw-a"}
	p.Normalize()
	if err := SaveProfiles([]Profile{p}); err != nil {
		t.Fatal(err)
	}
	if got := store.vals[secretKey(p.ID)]; got != "pw-a" {
		t.Fatalf("store = %v", store.vals)
	}

	// Make the save fail: a directory sits where the temp file goes.
	if err := os.Mkdir(ProfilesPath()+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	// Saving an empty list would delete p's secret — but only once the
	// new file is written, which fails here.
	if err := SaveProfiles(nil); err == nil {
		t.Fatal("SaveProfiles should fail when the temp file cannot be written")
	}
	if got := store.vals[secretKey(p.ID)]; got != "pw-a" {
		t.Errorf("a failed save dropped the stored password: %q", got)
	}
	if len(store.dels) != 0 {
		t.Errorf("a failed save deleted secrets: %v", store.dels)
	}
	if got := LoadProfiles(); len(got) != 1 || got[0].Password != "pw-a" {
		t.Errorf("profiles after a failed save = %+v", got)
	}
}

func TestSecretStoreFailureKeepsPasswordInFile(t *testing.T) {
	tempConfig(t)
	store := newMemStore()
	store.fail = true
	SetSecretStore(store)
	t.Cleanup(func() { SetSecretStore(nil) })

	ps := []Profile{{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "s3cret"}}
	ps[0].Normalize()
	if err := SaveProfiles(ps); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(ProfilesPath())
	if !strings.Contains(string(data), "s3cret") {
		t.Errorf("a refused store must leave the password in the file:\n%s", data)
	}
	if got := LoadProfiles(); len(got) != 1 || got[0].Password != "s3cret" {
		t.Fatalf("loaded = %+v", got)
	}
}

// Saving for a reason that did not touch the password (a concurrency
// change, a rename) must not write the store again: dragging a stepper
// saves many times a second.
func TestSaveSkipsUnchangedSecrets(t *testing.T) {
	tempConfig(t)
	store := newMemStore()
	SetSecretStore(store)
	t.Cleanup(func() { SetSecretStore(nil) })

	p := Profile{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "s3cret"}
	p.Normalize()
	if err := SaveProfiles([]Profile{p}); err != nil {
		t.Fatal(err)
	}
	if store.sets != 1 {
		t.Fatalf("sets after the first save = %d, want 1", store.sets)
	}

	got := LoadProfiles()
	if len(got) != 1 || got[0].Password != "s3cret" {
		t.Fatalf("loaded = %+v", got)
	}
	got[0].Concurrency = 9
	if err := SaveProfiles(got); err != nil {
		t.Fatal(err)
	}
	if store.sets != 1 {
		t.Errorf("an unrelated save rewrote the password: sets = %d, want 1", store.sets)
	}
	if data, _ := os.ReadFile(ProfilesPath()); strings.Contains(string(data), "s3cret") {
		t.Errorf("password leaked back into the file:\n%s", data)
	}

	// A changed password is written.
	got[0].Password = "n3wpass"
	if err := SaveProfiles(got); err != nil {
		t.Fatal(err)
	}
	if store.sets != 2 {
		t.Errorf("a changed password was not written: sets = %d, want 2", store.sets)
	}
	if v := store.vals[secretKey(p.ID)]; v != "n3wpass" {
		t.Errorf("store holds %q, want the new password", v)
	}
}

// Sentinel, SSH and key passphrase secrets get the same keychain treatment
// as the Redis password, not just the password field.
func TestAllSecretsInSecretStore(t *testing.T) {
	tempConfig(t)
	store := newMemStore()
	SetSecretStore(store)
	t.Cleanup(func() { SetSecretStore(nil) })

	p := Profile{
		Name: "prod", Mode: ModeSentinel, MasterName: "mymaster",
		Addrs:    []string{"127.0.0.1:26379"},
		Password: "redis-pw", SentinelPass: "sentinel-pw",
		SSH: true, SSHHost: "jump.example.com:22", SSHUser: "ubuntu",
		SSHPassword: "ssh-pw", SSHKeyPass: "key-pw",
	}
	p.Normalize()
	if err := SaveProfiles([]Profile{p}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ProfilesPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"redis-pw", "sentinel-pw", "ssh-pw", "key-pw"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("connections.json still holds %q:\n%s", secret, data)
		}
	}
	want := map[string]string{
		secretKey(p.ID):                       "redis-pw",
		secretKey(p.ID) + ".sentinelPassword": "sentinel-pw",
		secretKey(p.ID) + ".sshPassword":      "ssh-pw",
		secretKey(p.ID) + ".sshKeyPassphrase": "key-pw",
	}
	for k, v := range want {
		if store.vals[k] != v {
			t.Errorf("store[%s] = %q, want %q", k, store.vals[k], v)
		}
	}

	got := LoadProfiles()
	if len(got) != 1 || got[0].Password != "redis-pw" || got[0].SentinelPass != "sentinel-pw" ||
		got[0].SSHPassword != "ssh-pw" || got[0].SSHKeyPass != "key-pw" {
		t.Fatalf("loaded secrets = %+v", got)
	}
	// Unrelated saves do not rewrite the keychain items.
	sets := store.sets
	got[0].Concurrency = 8
	if err := SaveProfiles(got); err != nil {
		t.Fatal(err)
	}
	if store.sets != sets {
		t.Errorf("unrelated save wrote %d extra secrets", store.sets-sets)
	}
	// Removing the profile forgets every stored secret.
	if err := SaveProfiles(nil); err != nil {
		t.Fatal(err)
	}
	for k := range want {
		if _, ok := store.vals[k]; ok {
			t.Errorf("secret %q left in the store after removal", k)
		}
	}
}
