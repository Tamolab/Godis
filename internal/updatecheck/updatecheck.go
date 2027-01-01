// Package updatecheck asks GitHub for the latest release of the app and
// tells whether it is newer than the version running. It only checks:
// downloading and installing an update is left to the release page.
package updatecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultAPIBase is where GitHub's REST API lives.
const DefaultAPIBase = "https://api.github.com"

// maxBody caps how much of a release response is read; release notes are
// the only large field and 1 MB is far more than they need.
const maxBody = 1 << 20

// Result is the outcome of a check.
type Result struct {
	Current   string // the version checked against, e.g. "0.1.0"
	Latest    string // the latest release without its leading v
	Tag       string // the release tag as published
	Available bool   // Latest is newer than Current
	URL       string // the release page
	Notes     string // the release body, if any
}

// Client checks the releases of one repository.
type Client struct {
	Repo    string // owner/name on GitHub
	HTTP    *http.Client
	BaseURL string // defaults to DefaultAPIBase
}

// Check reads the latest published release and compares it with current.
func (c Client) Check(ctx context.Context, current string) (Result, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultAPIBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+c.Repo+"/releases/latest", nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	ua := "Godis"
	if current != "" {
		ua += "/" + current
	}
	req.Header.Set("User-Agent", ua)

	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Result{}, errors.New("no published release was found on GitHub")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return Result{}, errors.New("the GitHub API rate limit was reached; try again later")
	default:
		return Result{}, fmt.Errorf("GitHub returned %s", resp.Status)
	}

	var payload struct {
		TagName    string `json:"tag_name"`
		HTMLURL    string `json:"html_url"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&payload); err != nil {
		return Result{}, fmt.Errorf("invalid response from GitHub: %w", err)
	}
	tag := strings.TrimSpace(payload.TagName)
	if tag == "" || payload.Draft || payload.Prerelease {
		return Result{}, errors.New("no published release was found on GitHub")
	}
	latest := strings.TrimPrefix(strings.TrimPrefix(tag, "v"), "V")
	page := payload.HTMLURL
	if page == "" && c.Repo != "" {
		page = "https://github.com/" + c.Repo + "/releases/latest"
	}
	res := Result{
		Current: current,
		Latest:  latest,
		Tag:     tag,
		URL:     page,
		Notes:   strings.TrimSpace(payload.Body),
	}
	res.Available = IsNewer(current, latest)
	return res, nil
}

// IsNewer reports whether latest is a newer semantic version than current.
// A leading v is accepted on either; tags that are not versions compare as
// not newer.
func IsNewer(current, latest string) bool {
	cur, curPre, ok := parseVersion(current)
	if !ok {
		return false
	}
	lat, latPre, ok := parseVersion(latest)
	if !ok {
		return false
	}
	for i := range cur {
		if lat[i] != cur[i] {
			return lat[i] > cur[i]
		}
	}
	switch {
	case latPre == curPre:
		return false
	case latPre == "":
		return true // a release is newer than its prerelease
	case curPre == "":
		return false // a prerelease is not newer than a release
	default:
		return comparePrerelease(latPre, curPre) > 0
	}
}

// parseVersion splits v into its numeric core and prerelease part.
func parseVersion(v string) (nums [3]int, pre string, ok bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	if v == "" {
		return nums, pre, false
	}
	parts := strings.Split(v, ".")
	if len(parts) > 3 {
		return nums, pre, false
	}
	for i, p := range parts {
		if p == "" {
			return nums, pre, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nums, pre, false
		}
		nums[i] = n
	}
	return nums, pre, true
}

// comparePrerelease compares dot-separated prerelease identifiers as
// semantic versioning orders them: numeric identifiers compare as numbers
// and rank below alphanumeric ones, and a shorter prefix ranks lower.
func comparePrerelease(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}
