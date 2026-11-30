package commands

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLatestReleaseFollowsRedirectLocationWithoutFetchingTagPage(t *testing.T) {
	tagPageRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Header().Set("Location", "https://github.com/yun-lun-li/devcontainer-helper/releases/tag/v0.5.3")
			w.WriteHeader(http.StatusFound)
		default:
			tagPageRequested = true
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	originalURL := latestReleaseURL
	latestReleaseURL = server.URL + "/releases/latest"
	defer func() { latestReleaseURL = originalURL }()

	release, err := latestRelease(5 * time.Second)
	if err != nil {
		t.Fatalf("latestRelease() error = %v", err)
	}
	if release.TagName != "v0.5.3" {
		t.Fatalf("latestRelease().TagName = %q, want %q", release.TagName, "v0.5.3")
	}
	if tagPageRequested {
		t.Fatal("latestRelease() followed redirect instead of reading Location header")
	}
}

func TestLatestReleaseRejectsNonRedirectAndInvalidLocation(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		location string
		wantErr  string
	}{
		{
			name:    "non-redirect status",
			status:  http.StatusOK,
			wantErr: "GitHub returned 200 OK",
		},
		{
			name:    "missing location",
			status:  http.StatusFound,
			wantErr: "did not include a location",
		},
		{
			name:     "location without tag",
			status:   http.StatusFound,
			location: "https://github.com/yun-lun-li/devcontainer-helper/releases",
			wantErr:  "did not include a version tag",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			originalURL := latestReleaseURL
			latestReleaseURL = server.URL
			defer func() { latestReleaseURL = originalURL }()

			_, err := latestRelease(5 * time.Second)
			if err == nil {
				t.Fatalf("latestRelease() succeeded, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("latestRelease() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestReleaseTagFromLocation(t *testing.T) {
	valid := map[string]string{
		"https://github.com/yun-lun-li/devcontainer-helper/releases/tag/v1.2.3":  "v1.2.3",
		"https://github.com/yun-lun-li/devcontainer-helper/releases/tag/v1.2.3/": "v1.2.3",
		"/yun-lun-li/devcontainer-helper/releases/tag/v0.6.0?foo=bar":            "v0.6.0",
	}
	for location, want := range valid {
		got, err := releaseTagFromLocation(location)
		if err != nil {
			t.Errorf("releaseTagFromLocation(%q) error = %v", location, err)
			continue
		}
		if got != want {
			t.Errorf("releaseTagFromLocation(%q) = %q, want %q", location, got, want)
		}
	}

	invalid := []string{
		"",
		"https://github.com/yun-lun-li/devcontainer-helper/releases",
		"https://github.com/yun-lun-li/devcontainer-helper/releases/tag/",
		"https://github.com/yun-lun-li/devcontainer-helper/releases/tag/v1.2.3/extra",
	}
	for _, location := range invalid {
		if got, err := releaseTagFromLocation(location); err == nil {
			t.Errorf("releaseTagFromLocation(%q) = %q, want error", location, got)
		}
	}
}
