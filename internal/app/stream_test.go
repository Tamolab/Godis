package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseStreamFields(t *testing.T) {
	ok := []struct {
		in   string
		want []string
	}{
		{"type=login", []string{"type", "login"}},
		{"type=login\nuser=alice", []string{"type", "login", "user", "alice"}},
		{"  a = 1  \n\n b = x=y ", []string{"a", "1", "b", "x=y"}},
	}
	for _, c := range ok {
		got, err := parseStreamFields(c.in)
		if err != nil || strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("parseStreamFields(%q) = %v %v, want %v", c.in, got, err, c.want)
		}
	}
	if _, err := parseStreamFields("  "); err == nil {
		t.Errorf("empty input should be refused")
	}
	if _, err := parseStreamFields("type=login\nnope"); err == nil || !strings.Contains(err.Error(), "Line 2") {
		t.Errorf("line without '=' should name the line: %v", err)
	}
	if _, err := parseStreamFields("=v"); err == nil {
		t.Errorf("empty field name should be refused")
	}
}

func TestStreamAddAndDeleteEntries(t *testing.T) {
	a, tt, addr := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	enableWritable(t, tt, a)
	rc := newClient(t, addr, 0)

	// Open the stream key.
	clickKey(t, tt, a, "events")
	pump(t, tt, "stream loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "events" && v.Type == "stream" && len(v.Pairs) == 2
	})
	tt.Frame()
	if !tt.HasText("Add entry") {
		t.Fatalf("stream toolbar missing: %q", tt.Texts())
	}

	// Add an entry through the dialog.
	if err := tt.Click("Add Stream Entry"); err != nil {
		t.Fatalf("open stream dialog: %v", err)
	}
	tt.Frame()
	if !a.streamAddOpen.Peek() || !tt.HasText("Add Stream Entry") {
		t.Fatalf("stream dialog not open")
	}
	if got := a.streamID.Peek(); got != "*" {
		t.Errorf("id default = %q, want *", got)
	}
	// A malformed line stays in the dialog with a message.
	if err := tt.Focus("Fields and values"); err != nil {
		t.Fatal(err)
	}
	tt.Type("just-a-field-without-value")
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.streamAddOpen.Peek() {
		t.Fatalf("dialog should stay open on a parse error")
	}
	tt.Frame()
	if !tt.HasText("Line 1 should be field=value") {
		t.Errorf("parse error not shown: %q", tt.Texts())
	}
	if err := tt.Focus("Fields and values"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("type=coupon\namount=30")
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "stream entry added", func() bool {
		v := a.val.Peek()
		return !a.streamAddOpen.Peek() && v != nil && v.Type == "stream" && len(v.Pairs) == 3 && v.Size == 3
	})
	msgs, err := rc.XRange(context.Background(), "events", "-", "+").Result()
	if err != nil || len(msgs) != 3 {
		t.Fatalf("stream in redis = %d entries, %v", len(msgs), err)
	}
	if msgs[2].Values["type"] != "coupon" || msgs[2].Values["amount"] != "30" {
		t.Errorf("new entry = %+v", msgs[2])
	}
	tt.Frame()
	if !tt.HasText("type=coupon") && !tt.HasText("amount=30") {
		// the row shows "amount=30\ntype=coupon" (fields sorted) as one text
		ok := false
		for _, tx := range tt.Texts() {
			if strings.Contains(tx, "amount=30") && strings.Contains(tx, "type=coupon") {
				ok = true
			}
		}
		if !ok {
			t.Errorf("new entry not shown: %q", tt.Texts())
		}
	}

	// Delete the first (newest) entry with its row button.
	newest := a.val.Peek().Pairs[0].Field
	if err := tt.Click("Delete entry " + newest); err != nil {
		t.Fatalf("click delete entry: %v", err)
	}
	pump(t, tt, "entry deleted", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "stream" && len(v.Pairs) == 2 && v.Size == 2
	})
	if length := rc.XLen(context.Background(), "events").Val(); length != 2 {
		t.Errorf("stream length after XDEL = %d, want 2", length)
	}
	ids, _ := rc.XRange(context.Background(), "events", "-", "+").Result()
	for _, m := range ids {
		if m.ID == newest {
			t.Errorf("deleted entry %s still in redis", newest)
		}
	}

	// Switching back to read-only hides the stream editor again.
	if err := tt.Click("Writable"); err != nil {
		t.Fatalf("click writable pill: %v", err)
	}
	tt.Frame()
	if a.writable.Peek() {
		t.Fatalf("should be read-only now")
	}
	tt.Frame()
	if tt.HasText("Add Stream Entry") {
		t.Errorf("stream editor should hide in read-only: %q", tt.Texts())
	}
}
