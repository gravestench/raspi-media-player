package maintenance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReleaseStableVersionOrdering(t *testing.T) {
	for _, test := range []struct {
		installed string
		newer     bool
	}{
		{"v1.2.2", true},
		{"v1.2.3", false},
		{"v1.3.0", false},
	} {
		t.Run(test.installed, func(t *testing.T) {
			server := releaseFixture(t, "v1.2.3", "abc123def456", "ahead", http.StatusOK)
			defer server.Close()
			candidate, err := (&ReleaseSource{Client: server.Client(), APIBase: server.URL}).Check(context.Background(), "stable", InstalledBuild{Version: test.installed, Commit: "deadbeefcafe"})
			if err != nil {
				t.Fatal(err)
			}
			if candidate.Newer != test.newer || candidate.Version != "v1.2.3" || candidate.Commit != "abc123def456" {
				t.Fatalf("candidate = %#v", candidate)
			}
		})
	}
}

func TestReleaseEdgeRequiresCommitAncestry(t *testing.T) {
	for _, status := range []string{"ahead", "identical", "behind", "diverged"} {
		t.Run(status, func(t *testing.T) {
			server := releaseFixture(t, "edge", "abc123def456", status, http.StatusOK)
			defer server.Close()
			candidate, err := (&ReleaseSource{Client: server.Client(), APIBase: server.URL}).Check(context.Background(), "edge", InstalledBuild{Version: "edge-20261126-deadbeefcafe", Commit: "deadbeefcafe"})
			if err != nil {
				t.Fatal(err)
			}
			if candidate.Newer != (status == "ahead") {
				t.Fatalf("status %s gave newer=%v", status, candidate.Newer)
			}
			if candidate.Version != "edge-20261127-abc123def456" {
				t.Fatalf("wrong edge artifact version: %q", candidate.Version)
			}
		})
	}
}

func TestReleaseCrossChannelRequiresAncestry(t *testing.T) {
	server := releaseFixture(t, "v1.2.3", "abc123def456", "behind", http.StatusOK)
	defer server.Close()
	candidate, err := (&ReleaseSource{Client: server.Client(), APIBase: server.URL}).Check(context.Background(), "stable", InstalledBuild{Version: "edge-20261127-deadbeefcafe", Commit: "deadbeefcafe"})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Newer {
		t.Fatal("older stable release must not be installable from edge")
	}
}

func TestReleaseRejectsMissingAssetAndGitHubFailure(t *testing.T) {
	for _, test := range []struct {
		name          string
		compareStatus string
		status        int
	}{
		{"missing asset", "missing-asset", http.StatusOK},
		{"rate limited", "ahead", http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := releaseFixture(t, "v1.2.3", "abc123def456", test.compareStatus, test.status)
			defer server.Close()
			candidate, err := (&ReleaseSource{Client: server.Client(), APIBase: server.URL}).Check(context.Background(), "stable", InstalledBuild{Version: "v1.2.2", Commit: "deadbeefcafe"})
			if err == nil || candidate.Newer {
				t.Fatalf("got candidate %#v, error %v", candidate, err)
			}
		})
	}
}

func TestReleaseRejectsShortEdgeCommit(t *testing.T) {
	server := releaseFixture(t, "edge", "abcdef0", "ahead", http.StatusOK)
	defer server.Close()
	_, err := (&ReleaseSource{Client: server.Client(), APIBase: server.URL}).Check(context.Background(), "edge", InstalledBuild{Version: "edge-20261126-deadbeefcafe", Commit: "deadbeefcafe"})
	if err == nil {
		t.Fatal("short release commit should be rejected")
	}
}

func releaseFixture(t *testing.T, tag, commit, compareStatus string, releaseStatus int) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/releases/"):
			w.WriteHeader(releaseStatus)
			if releaseStatus != http.StatusOK {
				return
			}
			version := tag
			if tag == "edge" {
				version = "edge-20261127-abc123def456"
			}
			archive := "raspi-media-player_" + version + "_linux_arm64.tar.gz"
			if compareStatus == "missing-asset" {
				archive = "unrelated.zip"
			}
			_, _ = fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/gravestench/raspi-media-player/releases/tag/%s","published_at":"2026-11-27T10:00:00Z","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`, tag, tag, archive, server.URL+"/download/archive", server.URL+"/download/checksums")
		case strings.HasPrefix(r.URL.Path, "/commits/"):
			_, _ = fmt.Fprintf(w, `{"sha":%q}`, commit)
		case strings.HasPrefix(r.URL.Path, "/compare/"):
			_, _ = fmt.Fprintf(w, `{"status":%q}`, compareStatus)
		default:
			http.NotFound(w, r)
		}
	}))
	return server
}
