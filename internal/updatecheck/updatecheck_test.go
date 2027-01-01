package updatecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.1.0", "v0.1.1", true},
		{"0.1.0", "v1.0.0", true},
		{"1.9.9", "v1.10.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.2.0", "0.1.9", false},
		{"0.2.0", "v0.2.0-beta.1", false},
		{"0.2.0-beta.1", "v0.2.0", true},
		{"0.2.0-beta.1", "v0.2.0-beta.2", true},
		{"0.2.0-beta.2", "v0.2.0-beta.1", false},
		{"0.2.0-beta.2", "v0.2.0-beta.10", true},
		{"0.2.0-beta", "v0.2.0-beta.1", true},
		{"0.1.0", "not-a-version", false},
		{"", "0.1.0", false},
		{"0.1.0", "", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.current, tc.latest); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestCheck(t *testing.T) {
	var gotPath, gotAccept, gotAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAccept = r.Header.Get("Accept")
		gotAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v0.2.0",
			"html_url": "https://github.com/Tamolab/Godis/releases/tag/v0.2.0",
			"body": "  What's new  ",
			"draft": false,
			"prerelease": false
		}`))
	}))
	defer srv.Close()

	c := Client{Repo: "Tamolab/Godis", BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := c.Check(context.Background(), "0.1.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if gotPath != "/repos/Tamolab/Godis/releases/latest" {
		t.Fatalf("request path = %q", gotPath)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Fatalf("Accept = %q", gotAccept)
	}
	if gotAgent != "Godis/0.1.0" {
		t.Fatalf("User-Agent = %q", gotAgent)
	}
	if !res.Available || res.Latest != "0.2.0" || res.Tag != "v0.2.0" || res.Current != "0.1.0" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.URL != "https://github.com/Tamolab/Godis/releases/tag/v0.2.0" {
		t.Fatalf("URL = %q", res.URL)
	}
	if res.Notes != "What's new" {
		t.Fatalf("Notes = %q", res.Notes)
	}
}

func TestCheckUpToDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.1.0","html_url":"https://example.test/release"}`))
	}))
	defer srv.Close()
	c := Client{Repo: "Tamolab/Godis", BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := c.Check(context.Background(), "0.1.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Available {
		t.Fatalf("same version reported as available: %+v", res)
	}
}

func TestCheckErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"not found", http.StatusNotFound, `{"message":"Not Found"}`},
		{"rate limit", http.StatusForbidden, `{"message":"rate limit"}`},
		{"server error", http.StatusInternalServerError, `boom`},
		{"invalid json", http.StatusOK, `{`},
		{"no tag", http.StatusOK, `{"tag_name":""}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := Client{Repo: "Tamolab/Godis", BaseURL: srv.URL, HTTP: srv.Client()}
			if _, err := c.Check(context.Background(), "0.1.0"); err == nil {
				t.Fatal("Check returned no error")
			}
		})
	}
}
