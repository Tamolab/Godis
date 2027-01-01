package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
	"godis/internal/updatecheck"
)

// The key type index is scope-qualified: a key in one database must not
// take the type of a same-named key from another database.
func TestKeyTypeIndexIsScoped(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.setKeys(redisx.Scope{ID: "db0\x00"}, []redisx.KeySummary{{Key: "foo", Type: "string"}})

	db0 := &TreeNode{scopeID: "db0\x00", path: "foo", keyType: ui.NewSignal("")}
	if got := a.nodeKeyType(db0); got != "string" {
		t.Fatalf("db0 foo type = %q, want string", got)
	}
	db1 := &TreeNode{scopeID: "db1\x00", path: "foo", keyType: ui.NewSignal("")}
	if got := a.nodeKeyType(db1); got != "" {
		t.Fatalf("db1 foo type = %q, want empty (not db0's type)", got)
	}
	// A type filled in by the loader (e.g. after opening the value) wins.
	db1.keyType.Set("hash")
	if got := a.nodeKeyType(db1); got != "hash" {
		t.Fatalf("db1 foo type after load = %q, want hash", got)
	}
}

func TestMergeKeySummaries(t *testing.T) {
	prev := []redisx.KeySummary{{Key: "a", Type: "string"}, {Key: "c", Type: "list"}}
	next := []redisx.KeySummary{{Key: "c", Type: "hash"}, {Key: "b", Type: "set"}, {Key: "b", Type: "zset"}}
	got := mergeKeySummaries(prev, next)
	want := []redisx.KeySummary{{Key: "a", Type: "string"}, {Key: "b", Type: "set"}, {Key: "c", Type: "hash"}}
	if len(got) != len(want) {
		t.Fatalf("merged %d keys, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merged[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// syncFilterNodes reuses the built rows until the filter, scope or key
// list actually changes.
func TestFilterNodesCached(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.curScope = redisx.Scope{ID: "db0\x00"}
	a.filter.Set("user")
	a.setKeys(a.curScope, []redisx.KeySummary{{Key: "user:1", Type: "string"}, {Key: "user:2", Type: "string"}})

	a.syncFilterNodes()
	first := a.filterNodes
	if len(first) != 2 {
		t.Fatalf("filter rows = %d, want 2", len(first))
	}
	a.syncFilterNodes()
	if len(a.filterNodes) != 2 || a.filterNodes[0] != first[0] {
		t.Fatal("filter rows were rebuilt although nothing changed")
	}
	a.setKeys(a.curScope, []redisx.KeySummary{{Key: "user:1", Type: "string"}})
	a.syncFilterNodes()
	if len(a.filterNodes) != 1 {
		t.Fatalf("filter rows after keys change = %d, want 1", len(a.filterNodes))
	}
	if a.filterNodes[0].id != tree.NodeID("db0\x00", "user:1") {
		t.Fatalf("unexpected filter row id %q", a.filterNodes[0].id)
	}
}

// Toggling the theme updates the button's icon and label.
func TestThemeButtonFollowsToggle(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Dark mode"); err != nil {
		t.Fatalf("click dark mode: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Light mode"); !ok {
		t.Fatal("after toggle, Light mode button missing")
	}
}

func TestAboutCheckForUpdates(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	var gotCurrent string
	a.SetUpdateChecker(func(ctx context.Context, current string) (updatecheck.Result, error) {
		gotCurrent = current
		return updatecheck.Result{
			Current:   current,
			Latest:    "9.9.9",
			Available: true,
			URL:       "https://github.com/Tamolab/Godis/releases/tag/v9.9.9",
			Notes:     "Release notes",
		}, nil
	}, "")
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	pump(t, tt, "update dialog", func() bool { return a.updateOpen.Peek() })
	if gotCurrent == "" {
		t.Fatal("update checker did not receive the running version")
	}
	if _, ok := tt.Find("Update available"); !ok {
		t.Fatal("Update available dialog missing")
	}
	if _, ok := tt.Find("Release notes"); !ok {
		t.Fatal("release notes missing from update dialog")
	}
	if a.aboutOpen.Peek() {
		t.Fatal("About should close when the update dialog opens")
	}
	if err := tt.Click("Open release page"); err != nil {
		t.Fatalf("click Open release page: %v", err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://github.com/Tamolab/Godis/releases/tag/v9.9.9" {
		t.Fatalf("opened URLs = %v", got)
	}
	if a.updateOpen.Peek() {
		t.Fatal("update dialog should close after opening the release page")
	}
}

func TestUpdateCheckUpToDate(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.SetUpdateChecker(func(ctx context.Context, current string) (updatecheck.Result, error) {
		return updatecheck.Result{Current: current, Latest: current}, nil
	}, "")
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	pump(t, tt, "up to date toast", func() bool {
		_, ok := tt.Find("You're up to date")
		return ok
	})
	if a.updateOpen.Peek() {
		t.Fatal("update dialog should not open when already up to date")
	}
}

func TestUpdateCheckFailure(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.SetUpdateChecker(func(ctx context.Context, current string) (updatecheck.Result, error) {
		return updatecheck.Result{}, errors.New("network unreachable")
	}, "")
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	pump(t, tt, "failure toast", func() bool {
		_, ok := tt.Find("Update check failed")
		return ok
	})
	if !a.aboutOpen.Peek() {
		t.Fatal("About should stay open when the check fails")
	}
}

func TestClipNotes(t *testing.T) {
	if got := clipNotes("  hello  ", 20); got != "hello" {
		t.Fatalf("clipNotes short = %q", got)
	}
	long := strings.Repeat("a", 20) + "中文"
	got := clipNotes(long, 21)
	if !strings.HasSuffix(got, "…") || len(got) > 21+len("…") {
		t.Fatalf("clipNotes long = %q (len %d)", got, len(got))
	}
	if strings.Contains(got, "\ufffd") {
		t.Fatalf("clipNotes cut a UTF-8 rune: %q", got)
	}
}

func TestDonateDialog(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Support Godis"); err != nil {
		t.Fatalf("click Support Godis: %v", err)
	}
	pump(t, tt, "donate dialog", func() bool { return a.donateOpen.Peek() })
	for _, txt := range []string{"Support Godis", "WeChat Pay", "PayPal"} {
		if _, ok := tt.Find(txt); !ok {
			t.Errorf("%q missing from donate dialog", txt)
		}
	}
	if wechatQRBitmap == nil {
		t.Error("WeChat donation QR code did not decode")
	}
	if err := tt.Click("Open PayPal"); err != nil {
		t.Fatalf("click Open PayPal: %v", err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != paypalURL {
		t.Fatalf("opened URLs = %v, want [%s]", got, paypalURL)
	}
	if a.donateOpen.Peek() {
		t.Fatal("donate dialog should close after opening PayPal")
	}
}

func TestAboutRepoLink(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if _, ok := tt.Find(aboutRepoURL); !ok {
		t.Fatalf("About should show %q", aboutRepoURL)
	}
	// The update button shows "Check for updates…" once; "Check for
	// updates" may also appear once as the button's accessible label.
	texts := tt.Texts()
	updates, labels := 0, 0
	for _, txt := range texts {
		switch txt {
		case "Check for updates…":
			updates++
		case "Check for updates":
			labels++
		}
	}
	if updates != 1 || labels > 1 {
		t.Fatalf("update button texts: visible=%d label=%d, want 1 and ≤1 (%v)", updates, labels, texts)
	}
	if err := tt.Click("Open GitHub repository"); err != nil {
		t.Fatalf("click GitHub link: %v", err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != aboutRepoURL {
		t.Fatalf("opened URLs = %v, want [%s]", got, aboutRepoURL)
	}
}

func TestAboutShowsHomebrewNote(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	const note = "Homebrew install — run: brew upgrade --cask godis"
	a.SetUpdateChecker(nil, note)
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if _, ok := tt.Find(note); !ok {
		t.Fatal("Homebrew update note missing from About")
	}
	if _, ok := tt.Find("Check for updates"); ok {
		t.Fatal("Check for updates button should be hidden for Homebrew installs")
	}
}
