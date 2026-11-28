package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const GitHubAPIBase = "https://api.github.com/repos/gravestench/raspi-media-player"

var stableVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var edgeVersion = regexp.MustCompile(`^edge-[0-9]{8}-[0-9a-f]{12}$`)

type InstalledBuild struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

type Candidate struct {
	Channel     string    `json:"channel"`
	Version     string    `json:"version"`
	Commit      string    `json:"commit"`
	Tag         string    `json:"tag"`
	URL         string    `json:"-"`
	ArchiveName string    `json:"-"`
	ChecksumURL string    `json:"-"`
	ReleaseURL  string    `json:"release_url"`
	PublishedAt time.Time `json:"published_at"`
	Newer       bool      `json:"newer"`
	Reason      string    `json:"reason,omitempty"`
}

type ReleaseSource struct {
	Client  *http.Client
	APIBase string
}

type releaseResponse struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (s *ReleaseSource) Check(ctx context.Context, channel string, installed InstalledBuild) (Candidate, error) {
	var candidate Candidate
	if channel != "stable" && channel != "edge" {
		return candidate, errors.New("choose stable or edge")
	}
	path := "/releases/latest"
	if channel == "edge" {
		path = "/releases/tags/edge"
	}
	var release releaseResponse
	if err := s.getJSON(ctx, path, &release); err != nil {
		return Candidate{}, fmt.Errorf("check GitHub release: %w", err)
	}
	if channel == "stable" && !stableVersion.MatchString(release.TagName) {
		return Candidate{}, errors.New("stable release has an invalid tag")
	}
	if channel == "edge" && release.TagName != "edge" {
		return Candidate{}, errors.New("edge release has an invalid tag")
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := s.getJSON(ctx, "/commits/"+url.PathEscape(release.TagName), &commit); err != nil {
		return Candidate{}, fmt.Errorf("resolve release commit: %w", err)
	}
	if !validCommit(commit.SHA) {
		return Candidate{}, errors.New("release commit is invalid")
	}
	if channel == "edge" && len(commit.SHA) < 12 {
		return Candidate{}, errors.New("edge release commit is too short")
	}
	version := release.TagName
	archiveName := ""
	if channel == "edge" {
		for _, asset := range release.Assets {
			const prefix = "raspi-media-player_"
			const suffix = "_linux_arm64.tar.gz"
			if strings.HasPrefix(asset.Name, prefix) && strings.HasSuffix(asset.Name, suffix) {
				found := strings.TrimSuffix(strings.TrimPrefix(asset.Name, prefix), suffix)
				if edgeVersion.MatchString(found) && strings.HasSuffix(found, strings.ToLower(commit.SHA[:12])) {
					version = found
					archiveName = asset.Name
					break
				}
			}
		}
	} else {
		archiveName = "raspi-media-player_" + version + "_linux_arm64.tar.gz"
	}
	if archiveName == "" {
		return Candidate{}, errors.New("release has no matching ARM64 archive")
	}
	var archiveURL, checksumURL string
	for _, asset := range release.Assets {
		switch asset.Name {
		case archiveName:
			archiveURL = asset.URL
		case "checksums.txt":
			checksumURL = asset.URL
		}
	}
	if archiveURL == "" || checksumURL == "" {
		return Candidate{}, errors.New("release is missing archive or checksums")
	}
	published, err := time.Parse(time.RFC3339, release.PublishedAt)
	if err != nil {
		return Candidate{}, errors.New("release has an invalid publication time")
	}
	candidate = Candidate{Channel: channel, Version: version, Commit: commit.SHA, Tag: release.TagName, URL: archiveURL, ArchiveName: archiveName, ChecksumURL: checksumURL, ReleaseURL: release.HTMLURL, PublishedAt: published}
	switch {
	case channel == "stable" && stableVersion.MatchString(installed.Version):
		candidate.Newer = compareStable(version, installed.Version) > 0
	case validCommit(installed.Commit):
		var comparison struct {
			Status string `json:"status"`
		}
		if err := s.getJSON(ctx, "/compare/"+url.PathEscape(installed.Commit)+"..."+url.PathEscape(commit.SHA), &comparison); err != nil {
			return Candidate{}, fmt.Errorf("compare release commits: %w", err)
		}
		candidate.Newer = comparison.Status == "ahead"
		if !candidate.Newer {
			candidate.Reason = "release is not ahead of the installed commit"
		}
	default:
		candidate.Reason = "installed commit is unknown"
	}
	if !candidate.Newer && candidate.Reason == "" {
		candidate.Reason = "release is not newer than the installed version"
	}
	return candidate, nil
}

func (s *ReleaseSource) getJSON(ctx context.Context, path string, target any) error {
	base := s.APIBase
	if base == "" {
		base = GitHubAPIBase
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "raspi-media-player-maintd")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned HTTP %d", response.StatusCode)
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit {
		return errors.New("GitHub response is too large")
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("invalid GitHub response: %w", err)
	}
	return nil
}

func validCommit(value string) bool {
	if len(value) < 7 || len(value) > 40 {
		return false
	}
	for _, char := range value {
		if !strings.ContainsRune("0123456789abcdefABCDEF", char) {
			return false
		}
	}
	return true
}

func compareStable(a, b string) int {
	left := stableVersion.FindStringSubmatch(a)
	right := stableVersion.FindStringSubmatch(b)
	for index := 1; index <= 3; index++ {
		l, lErr := strconv.ParseUint(left[index], 10, 64)
		r, rErr := strconv.ParseUint(right[index], 10, 64)
		if lErr != nil || rErr != nil {
			return 0
		}
		if l > r {
			return 1
		}
		if l < r {
			return -1
		}
	}
	return 0
}
