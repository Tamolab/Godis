package glob

import "testing"

func TestEscape(t *testing.T) {
	cases := map[string]string{
		"plain:":            "plain:",
		"user:*":            `user:\*`,
		`a*b?c[d]e\f`:       `a\*b\?c\[d\]e\\f`,
		"user:1001:profile": "user:1001:profile",
		"中文:键":              "中文:键",
		"[]":                `\[\]`,
	}
	for in, want := range cases {
		if got := Escape(in); got != want {
			t.Errorf("Escape(%q) = %q, want %q", in, got, want)
		}
	}
}
