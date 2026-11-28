package maintenance

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxArchiveBytes = 100 << 20
const maxExtractedBytes = 256 << 20

var requiredBundleAssets = []string{
	"raspi-media-player-linux-arm64",
	"raspi-media-player-networkd-linux-arm64",
	"raspi-media-player-maintd-linux-arm64",
	"raspi-media-player.init",
	"raspi-media-player.default",
	"raspi-media-player-networkd.service",
	"raspi-media-player-maintd.service",
	"network-preflight.sh",
	"network-identity.sh",
	"service-manager.sh",
	"diagnose.sh",
	"soak.sh",
}

type UpdateStatus struct {
	Phase       string    `json:"phase"`
	Channel     string    `json:"channel,omitempty"`
	FromVersion string    `json:"from_version,omitempty"`
	ToVersion   string    `json:"to_version,omitempty"`
	Error       string    `json:"error,omitempty"`
	StartedAt   time.Time `json:"started_at,omitempty"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
}

type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) error
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return nil
}

type Paths struct {
	StateDir        string
	DefaultsPath    string
	DatabasePath    string
	HealthURL       string
	InstalledAssets map[string]string
}

type Updater struct {
	Source *ReleaseSource
	Runner CommandRunner
	Paths  Paths
	HTTP   *http.Client

	mu      sync.Mutex
	running bool
}

var ErrUpgradeConflict = errors.New("an upgrade is already running")
var ErrStaleRelease = errors.New("release changed or is not newer; check again")

func (u *Updater) Check(ctx context.Context, channel string) (Candidate, error) {
	installed, err := u.installed(ctx)
	if err != nil {
		return Candidate{}, err
	}
	return u.releaseSource().Check(ctx, channel, installed)
}

func (u *Updater) Status() UpdateStatus {
	data, err := os.ReadFile(filepath.Join(u.stateDir(), "status.json"))
	if err != nil {
		return UpdateStatus{Phase: "idle"}
	}
	var status UpdateStatus
	if json.Unmarshal(data, &status) != nil || status.Phase == "" {
		return UpdateStatus{Phase: "idle"}
	}
	return status
}

func (u *Updater) Install(ctx context.Context, requested Candidate) error {
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return ErrUpgradeConflict
	}
	u.running = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.running = false
		u.mu.Unlock()
	}()
	return u.install(ctx, requested)
}

func (u *Updater) StartInstall(ctx context.Context, requested Candidate) error {
	u.mu.Lock()
	running := u.running
	u.mu.Unlock()
	if running {
		return ErrUpgradeConflict
	}
	selected, err := u.Check(ctx, requested.Channel)
	if err != nil {
		return err
	}
	if !selected.Newer || selected.Version != requested.Version || !strings.EqualFold(selected.Commit, requested.Commit) {
		return ErrStaleRelease
	}
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return ErrUpgradeConflict
	}
	u.running = true
	u.mu.Unlock()
	if err := u.saveStatus(UpdateStatus{Phase: "checking", Channel: requested.Channel, ToVersion: requested.Version, StartedAt: time.Now().UTC()}); err != nil {
		u.mu.Lock()
		u.running = false
		u.mu.Unlock()
		return err
	}
	go func() {
		defer func() {
			u.mu.Lock()
			u.running = false
			u.mu.Unlock()
		}()
		background, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = u.install(background, requested)
	}()
	return nil
}

func (u *Updater) install(ctx context.Context, requested Candidate) (err error) {
	status := UpdateStatus{Phase: "checking", Channel: requested.Channel, ToVersion: requested.Version, StartedAt: time.Now().UTC()}
	defer func() {
		if err != nil && status.Phase != "rolled_back" {
			status.Phase = "failed"
			status.Error = err.Error()
			status.FinishedAt = time.Now().UTC()
			_ = u.saveStatus(status)
		}
	}()
	if err = u.saveStatus(status); err != nil {
		return err
	}
	installed, err := u.installed(ctx)
	if err != nil {
		return err
	}
	status.FromVersion = installed.Version
	selected, err := u.releaseSource().Check(ctx, requested.Channel, installed)
	if err != nil {
		return err
	}
	if !selected.Newer || selected.Version != requested.Version || !strings.EqualFold(selected.Commit, requested.Commit) {
		return ErrStaleRelease
	}
	status.Phase = "downloading"
	if err = u.saveStatus(status); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(u.stateDir(), "update-")
	if err != nil {
		return err
	}
	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(stage)
		}
	}()
	checksumData, err := u.download(ctx, selected.ChecksumURL, 64<<10, filepath.Join(stage, "checksums.txt"))
	if err != nil {
		return fmt.Errorf("download checksums: %w", err)
	}
	archivePath := filepath.Join(stage, selected.ArchiveName)
	archiveData, err := u.download(ctx, selected.URL, maxArchiveBytes, archivePath)
	if err != nil {
		return fmt.Errorf("download archive: %w", err)
	}
	if err = verifyChecksum(checksumData, archiveData, selected.ArchiveName); err != nil {
		return err
	}
	bundle, err := extractBundle(archivePath, stage, selected.Version)
	if err != nil {
		return err
	}
	dbPath, err := u.databasePath()
	if err != nil {
		return err
	}
	assetBackup, err := u.backupAssets(stage)
	if err != nil {
		return err
	}
	dbBackup := filepath.Join(stage, "player-before.sqlite")
	if err = u.runner().Run(ctx, "sqlite3", dbPath, ".backup "+dbBackup); err != nil {
		return fmt.Errorf("back up database: %w", err)
	}
	status.Phase = "installing"
	if err = u.saveStatus(status); err != nil {
		return err
	}
	upgradeErr := u.runner().Run(ctx, "sh", filepath.Join(bundle, "service-manager.sh"), "upgrade", bundle)
	if upgradeErr == nil {
		upgradeErr = u.waitForVersion(ctx, selected.Version)
	}
	if upgradeErr == nil {
		status.Phase = "complete"
		status.FinishedAt = time.Now().UTC()
		if err := u.saveStatus(status); err != nil {
			return err
		}
		// Restart this helper after the transaction and response have completed.
		// systemd-run owns the delay, so replacing this daemon does not interrupt it.
		_ = u.runner().Run(ctx, "systemd-run", "--quiet", "--on-active=10s", "/bin/systemctl", "restart", "raspi-media-player-maintd.service")
		return nil
	}
	status.Phase = "rolling_back"
	status.Error = upgradeErr.Error()
	_ = u.saveStatus(status)
	keepStage = true
	rollbackCtx, stopRollback := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stopRollback()
	if rollbackErr := u.rollback(rollbackCtx, dbPath, dbBackup, assetBackup, installed.Version); rollbackErr != nil {
		return fmt.Errorf("upgrade failed: %v; rollback failed: %w", upgradeErr, rollbackErr)
	}
	status.Phase = "rolled_back"
	status.FinishedAt = time.Now().UTC()
	_ = u.saveStatus(status)
	return fmt.Errorf("upgrade failed and was rolled back: %w", upgradeErr)
}

func (u *Updater) releaseSource() *ReleaseSource {
	if u.Source != nil {
		return u.Source
	}
	return &ReleaseSource{}
}

func (u *Updater) runner() CommandRunner {
	if u.Runner != nil {
		return u.Runner
	}
	return ExecRunner{}
}

func (u *Updater) stateDir() string {
	if u.Paths.StateDir != "" {
		return u.Paths.StateDir
	}
	return "/var/lib/raspi-media-player-maintd"
}

func (u *Updater) healthURL() string {
	if u.Paths.HealthURL != "" {
		return u.Paths.HealthURL
	}
	address, err := u.configuredValue("RASPI_MEDIA_PLAYER_ADDR")
	if err == nil && address != "" {
		host, port, splitErr := net.SplitHostPort(address)
		if splitErr == nil && port != "" {
			switch host {
			case "", "0.0.0.0":
				host = "127.0.0.1"
			case "::":
				host = "::1"
			}
			return "http://" + net.JoinHostPort(host, port) + "/api/v1/version"
		}
	}
	return "http://127.0.0.1:8080/api/v1/version"
}

func (u *Updater) installed(ctx context.Context) (InstalledBuild, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.healthURL(), nil)
	if err != nil {
		return InstalledBuild{}, err
	}
	client := u.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return InstalledBuild{}, fmt.Errorf("read installed version: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return InstalledBuild{}, fmt.Errorf("installed version returned HTTP %d", response.StatusCode)
	}
	var result InstalledBuild
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result); err != nil {
		return InstalledBuild{}, err
	}
	if result.Version == "" {
		return InstalledBuild{}, errors.New("installed version is empty")
	}
	return result, nil
}

func (u *Updater) saveStatus(status UpdateStatus) error {
	if err := os.MkdirAll(u.stateDir(), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(u.stateDir(), ".status-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), filepath.Join(u.stateDir(), "status.json"))
}

func (u *Updater) download(ctx context.Context, rawURL string, limit int64, destination string) ([]byte, error) {
	if !u.allowedAssetURL(rawURL, false) {
		return nil, errors.New("release asset URL is not allowed")
	}
	base := u.HTTP
	if base == nil {
		base = &http.Client{Timeout: 2 * time.Minute}
	}
	client := *base
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !u.allowedAssetURL(request.URL.String(), true) {
			return errors.New("release asset redirected to an unapproved location")
		}
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("asset returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return nil, errors.New("release asset is too large")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("release asset is too large")
	}
	if err := os.WriteFile(destination, data, 0600); err != nil {
		return nil, err
	}
	return data, nil
}

func (u *Updater) allowedAssetURL(rawURL string, redirect bool) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	api, _ := url.Parse(u.releaseSource().APIBase)
	if api != nil && api.Host != "" && api.Host != "api.github.com" {
		return parsed.Scheme == api.Scheme && parsed.Host == api.Host
	}
	if parsed.Scheme != "https" {
		return false
	}
	if redirect {
		return parsed.Hostname() == "github.com" || parsed.Hostname() == "release-assets.githubusercontent.com" || parsed.Hostname() == "objects.githubusercontent.com"
	}
	return parsed.Hostname() == "github.com" && strings.HasPrefix(parsed.Path, "/gravestench/raspi-media-player/releases/download/")
}

func verifyChecksum(checksumData, archive []byte, archiveName string) error {
	var expected string
	for _, line := range strings.Split(string(checksumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == archiveName {
			expected = strings.ToLower(fields[0])
		}
	}
	if len(expected) != 64 {
		return errors.New("checksum for release archive is missing")
	}
	actual := sha256.Sum256(archive)
	if hex.EncodeToString(actual[:]) != expected {
		return errors.New("release archive checksum does not match")
	}
	return nil
}

func extractBundle(archivePath, stage, version string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	zipReader, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer zipReader.Close()
	bundleName := "raspi-media-player_" + version + "_linux_arm64"
	bundle := filepath.Join(stage, bundleName)
	if err := os.Mkdir(bundle, 0700); err != nil {
		return "", err
	}
	seen := make(map[string]bool)
	var total int64
	reader := tar.NewReader(zipReader)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		clean := path.Clean(header.Name)
		if clean == bundleName && header.Typeflag == tar.TypeDir {
			continue
		}
		if !strings.HasPrefix(clean, bundleName+"/") || clean != strings.TrimSuffix(header.Name, "/") {
			return "", errors.New("release archive contains an unsafe path")
		}
		name := strings.TrimPrefix(clean, bundleName+"/")
		if name == "" || strings.Contains(name, "/") || header.Typeflag != tar.TypeReg || seen[name] {
			return "", errors.New("release archive contains an unsafe or duplicate entry")
		}
		seen[name] = true
		total += header.Size
		if header.Size < 0 || total > maxExtractedBytes {
			return "", errors.New("release archive expands too large")
		}
		output, err := os.OpenFile(filepath.Join(bundle, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(header.Mode)&0755)
		if err != nil {
			return "", err
		}
		_, copyErr := io.CopyN(output, reader, header.Size)
		closeErr := output.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	for _, name := range requiredBundleAssets {
		if !seen[name] {
			return "", fmt.Errorf("release archive is missing %s", name)
		}
	}
	return bundle, nil
}

func (u *Updater) databasePath() (string, error) {
	if u.Paths.DatabasePath != "" {
		return u.Paths.DatabasePath, nil
	}
	value, err := u.configuredValue("RASPI_MEDIA_PLAYER_DB")
	if err != nil {
		return "", err
	}
	if value == "" {
		return "/var/lib/raspi-media-player/player.sqlite", nil
	}
	if !filepath.IsAbs(value) || strings.ContainsAny(value, "\x00\n\r") {
		return "", errors.New("configured database path is invalid")
	}
	return value, nil
}

func (u *Updater) configuredValue(key string) (string, error) {
	path := u.Paths.DefaultsPath
	if path == "" {
		path = "/etc/default/raspi-media-player"
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(contents), "\n") {
		if strings.HasPrefix(line, key+"=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, key+"="))
			value = strings.Trim(value, "\"'")
			return value, nil
		}
	}
	return "", nil
}

func (u *Updater) installedAssets() map[string]string {
	if u.Paths.InstalledAssets != nil {
		return u.Paths.InstalledAssets
	}
	return map[string]string{
		"raspi-media-player-linux-arm64":          "/usr/local/bin/raspi-media-player",
		"raspi-media-player-networkd-linux-arm64": "/usr/local/bin/raspi-media-player-networkd",
		"raspi-media-player-maintd-linux-arm64":   "/usr/local/bin/raspi-media-player-maintd",
		"raspi-media-player.init":                 "/etc/init.d/raspi-media-player",
		"raspi-media-player-networkd.service":     "/etc/systemd/system/raspi-media-player-networkd.service",
		"raspi-media-player-maintd.service":       "/etc/systemd/system/raspi-media-player-maintd.service",
		"service-manager.sh":                      "/usr/local/sbin/raspi-media-player-service",
		"network-preflight.sh":                    "/usr/local/sbin/raspi-media-player-network-preflight",
		"network-identity.sh":                     "/usr/local/sbin/raspi-media-player-network-identity",
		"diagnose.sh":                             "/usr/local/sbin/raspi-media-player-diagnose",
		"soak.sh":                                 "/usr/local/sbin/raspi-media-player-soak",
	}
}

func (u *Updater) backupAssets(stage string) (string, error) {
	directory := filepath.Join(stage, "installed-before")
	if err := os.Mkdir(directory, 0700); err != nil {
		return "", err
	}
	for asset, destination := range u.installedAssets() {
		info, err := os.Stat(destination)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("installed asset %s is not a regular file", destination)
		}
		if err := copyFile(destination, filepath.Join(directory, asset), info.Mode().Perm()); err != nil {
			return "", err
		}
	}
	return directory, nil
}

func (u *Updater) rollback(ctx context.Context, dbPath, dbBackup, assetBackup, oldVersion string) error {
	if err := u.runner().Run(ctx, "service", "raspi-media-player", "stop"); err != nil {
		return fmt.Errorf("stop new player before database restore: %w", err)
	}
	if err := u.runner().Run(ctx, "systemctl", "stop", "raspi-media-player-networkd.service"); err != nil {
		return fmt.Errorf("stop new network service before restore: %w", err)
	}
	for asset, destination := range u.installedAssets() {
		backup := filepath.Join(assetBackup, asset)
		if info, err := os.Stat(backup); err == nil {
			copyAsset := copyFile
			if asset == "raspi-media-player-maintd-linux-arm64" {
				copyAsset = copyFileAtomic
			}
			if err := copyAsset(backup, destination, info.Mode().Perm()); err != nil {
				return err
			}
		} else if errors.Is(err, os.ErrNotExist) {
			if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			return err
		}
	}
	info, err := os.Stat(dbPath)
	if err != nil {
		return err
	}
	if err := copyFile(dbBackup, dbPath, info.Mode().Perm()); err != nil {
		return err
	}
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := u.runner().Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := u.runner().Run(ctx, "systemctl", "start", "raspi-media-player-networkd.service"); err != nil {
		return err
	}
	if err := u.runner().Run(ctx, "service", "raspi-media-player", "start"); err != nil {
		return err
	}
	return u.waitForVersion(ctx, oldVersion)
}

func (u *Updater) waitForVersion(ctx context.Context, version string) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		build, err := u.installed(ctx)
		if err == nil && build.Version == version {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("service did not start version %s", version)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func copyFile(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	if closeErr := output.Close(); err == nil {
		err = closeErr
	}
	return err
}

func copyFileAtomic(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temp, err := os.CreateTemp(filepath.Dir(destination), ".raspi-restore-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := io.Copy(temp, input); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), destination)
}
