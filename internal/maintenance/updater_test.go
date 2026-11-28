package maintenance

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type recordingCommands struct {
	mu             sync.Mutex
	calls          []string
	run            func(string, []string) error
	respectContext bool
}

func (r *recordingCommands) Run(ctx context.Context, name string, args ...string) error {
	if r.respectContext && ctx.Err() != nil {
		return ctx.Err()
	}
	r.mu.Lock()
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	r.mu.Unlock()
	if r.run != nil {
		return r.run(name, args)
	}
	return nil
}

func (r *recordingCommands) wasCalled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls) != 0
}

func TestUpdaterRejectsBadChecksumBeforeServiceStop(t *testing.T) {
	archive := bundleFixture(t, "v1.2.3", "normal")
	updater, candidate, runner, closeServer := updaterFixture(t, archive, "00"+strings.Repeat("0", 62))
	defer closeServer()
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("Install error = %v", err)
	}
	if runner.wasCalled() {
		t.Fatalf("service commands ran for a bad checksum: %v", runner.calls)
	}
	if got := updater.Status().Phase; got != "failed" {
		t.Fatalf("status phase = %q", got)
	}
}

func TestUpdaterRejectsUnsafeArchiveBeforeServiceStop(t *testing.T) {
	for _, kind := range []string{"traversal", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			archive := bundleFixture(t, "v1.2.3", kind)
			digest := sha256.Sum256(archive)
			updater, candidate, runner, closeServer := updaterFixture(t, archive, hex.EncodeToString(digest[:]))
			defer closeServer()
			if err := updater.Install(context.Background(), candidate); err == nil {
				t.Fatal("unsafe archive was accepted")
			}
			if runner.wasCalled() {
				t.Fatalf("service commands ran for unsafe archive: %v", runner.calls)
			}
		})
	}
}

func TestUpdaterRejectsOversizedArchiveBeforeServiceStop(t *testing.T) {
	archive := bundleFixture(t, "v1.2.3", "normal")
	digest := sha256.Sum256(archive)
	updater, candidate, runner, closeServer := updaterFixture(t, archive, hex.EncodeToString(digest[:]))
	defer closeServer()
	updater.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/archive") {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody, ContentLength: 101 << 20, Request: req}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "large") {
		t.Fatalf("Install error = %v", err)
	}
	if runner.wasCalled() {
		t.Fatal("service commands ran for oversized archive")
	}
}

func TestUpdaterRejectsRedirectOutsideReleaseHost(t *testing.T) {
	archive := bundleFixture(t, "v1.2.3", "normal")
	digest := sha256.Sum256(archive)
	updater, candidate, runner, closeServer := updaterFixture(t, archive, hex.EncodeToString(digest[:]))
	defer closeServer()
	updater.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/archive") {
			header := make(http.Header)
			header.Set("Location", "http://unapproved.invalid/payload")
			return &http.Response{StatusCode: http.StatusFound, Header: header, Body: http.NoBody, Request: req}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "unapproved") {
		t.Fatalf("Install error = %v", err)
	}
	if runner.wasCalled() {
		t.Fatal("service commands ran after an unapproved redirect")
	}
}

func TestUpdaterRejectsMovedRelease(t *testing.T) {
	archive := bundleFixture(t, "v1.2.3", "normal")
	digest := sha256.Sum256(archive)
	updater, candidate, runner, closeServer := updaterFixture(t, archive, hex.EncodeToString(digest[:]))
	defer closeServer()
	candidate.Commit = "feedface1234"
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("Install error = %v", err)
	}
	if runner.wasCalled() {
		t.Fatal("service commands ran for a stale release")
	}
}

func TestUpdaterRejectsConcurrentInstall(t *testing.T) {
	updater, candidate, runner, _, _, _, cleanup := transactionFixture(t, false)
	defer cleanup()
	entered := make(chan struct{})
	release := make(chan struct{})
	originalRun := runner.run
	runner.run = func(name string, args []string) error {
		if name == "sqlite3" {
			close(entered)
			<-release
		}
		return originalRun(name, args)
	}
	finished := make(chan error, 1)
	go func() { finished <- updater.Install(context.Background(), candidate) }()
	<-entered
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("concurrent Install error = %v", err)
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestUpdaterStartInstallReturnsBeforeRestartAndRejectsDuplicate(t *testing.T) {
	updater, candidate, runner, _, _, _, cleanup := transactionFixture(t, false)
	defer cleanup()
	if err := updater.saveStatus(UpdateStatus{Phase: "complete", ToVersion: "v1.2.2"}); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	originalRun := runner.run
	runner.run = func(name string, args []string) error {
		if name == "sqlite3" {
			close(entered)
			<-release
		}
		return originalRun(name, args)
	}
	if err := updater.StartInstall(context.Background(), candidate); err != nil {
		t.Fatal(err)
	}
	if status := updater.Status(); status.Phase == "complete" || status.Phase == "idle" {
		t.Fatalf("stale status returned after starting upgrade: %#v", status)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("install did not start in background")
	}
	if err := updater.StartInstall(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("duplicate install error = %v", err)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if updater.Status().Phase == "complete" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("background install did not complete: %#v", updater.Status())
}

func TestUpdaterUsesConfiguredListenPortForHealthCheck(t *testing.T) {
	defaults := filepath.Join(t.TempDir(), "defaults")
	if err := os.WriteFile(defaults, []byte("RASPI_MEDIA_PLAYER_ADDR=0.0.0.0:9090\n"), 0600); err != nil {
		t.Fatal(err)
	}
	updater := &Updater{Paths: Paths{DefaultsPath: defaults}}
	if got := updater.healthURL(); got != "http://127.0.0.1:9090/api/v1/version" {
		t.Fatalf("health URL = %q", got)
	}
}

func TestUpdaterAtomicHelperReplacement(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "new")
	target := filepath.Join(directory, "active")
	if err := os.WriteFile(source, []byte("new helper"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old helper"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := copyFileAtomic(source, target, 0755); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(target)
	if err != nil || string(contents) != "new helper" {
		t.Fatalf("helper=%q err=%v", contents, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("mode=%v", info.Mode())
	}
}

func TestUpdaterInstallsVerifiedBundleAndRecordsVersion(t *testing.T) {
	updater, candidate, runner, version, binary, database, cleanup := transactionFixture(t, false)
	defer cleanup()
	if err := updater.Install(context.Background(), candidate); err != nil {
		t.Fatal(err)
	}
	if got := updater.Status(); got.Phase != "complete" || got.FromVersion != "v1.2.2" || got.ToVersion != "v1.2.3" {
		t.Fatalf("status = %#v", got)
	}
	if got, _ := os.ReadFile(binary); string(got) != "new binary" {
		t.Fatalf("installed binary = %q", got)
	}
	if got, _ := os.ReadFile(database); string(got) != "migrated database" {
		t.Fatalf("database = %q", got)
	}
	if version.Load() != "v1.2.3" || !runner.wasCalled() {
		t.Fatal("upgrade was not applied")
	}
}

func TestUpdaterRestoresDatabaseAndAssetsWhenNewServiceFails(t *testing.T) {
	updater, candidate, _, version, binary, database, cleanup := transactionFixture(t, true)
	defer cleanup()
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("Install error = %v", err)
	}
	if got := updater.Status(); got.Phase != "rolled_back" || got.Error == "" {
		t.Fatalf("status = %#v", got)
	}
	if got, _ := os.ReadFile(binary); string(got) != "old binary" {
		t.Fatalf("rollback binary = %q", got)
	}
	if got, _ := os.ReadFile(database); string(got) != "old database" {
		t.Fatalf("rollback database = %q", got)
	}
	if version.Load() != "v1.2.2" {
		t.Fatalf("running version after rollback = %v", version.Load())
	}
}

func TestUpdaterRollbackUsesFreshContextAfterInstallCancellation(t *testing.T) {
	updater, candidate, runner, version, binary, database, cleanup := transactionFixture(t, false)
	defer cleanup()
	ctx, cancel := context.WithCancel(context.Background())
	runner.respectContext = true
	original := runner.run
	runner.run = func(name string, args []string) error {
		if err := original(name, args); err != nil {
			return err
		}
		if name == "sh" {
			cancel()
			return ctx.Err()
		}
		return nil
	}
	if err := updater.Install(ctx, candidate); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("install=%v", err)
	}
	if got, _ := os.ReadFile(binary); string(got) != "old binary" {
		t.Fatalf("binary=%q", got)
	}
	if got, _ := os.ReadFile(database); string(got) != "old database" {
		t.Fatalf("database=%q", got)
	}
	if version.Load() != "v1.2.2" {
		t.Fatalf("version=%v", version.Load())
	}
}

func TestUpdaterLeavesLiveDatabaseWhenNewServiceCannotStop(t *testing.T) {
	updater, candidate, runner, _, _, database, cleanup := transactionFixture(t, true)
	defer cleanup()
	original := runner.run
	runner.run = func(name string, args []string) error {
		if name == "service" && len(args) == 2 && args[1] == "stop" {
			return errors.New("still running")
		}
		return original(name, args)
	}
	if err := updater.Install(context.Background(), candidate); err == nil || !strings.Contains(err.Error(), "stop new player") {
		t.Fatalf("install=%v", err)
	}
	if got, _ := os.ReadFile(database); string(got) != "migrated database" {
		t.Fatalf("live database was overwritten: %q", got)
	}
	stages, err := filepath.Glob(filepath.Join(updater.Paths.StateDir, "update-*"))
	if err != nil || len(stages) == 0 {
		t.Fatalf("backup stage missing: %v %v", stages, err)
	}
}

func transactionFixture(t *testing.T, failUpgrade bool) (*Updater, Candidate, *recordingCommands, *atomic.Value, string, string, func()) {
	t.Helper()
	archive := bundleFixture(t, "v1.2.3", "normal")
	digest := sha256.Sum256(archive)
	updater, candidate, runner, closeRelease := updaterFixture(t, archive, hex.EncodeToString(digest[:]))
	binary := filepath.Join(updater.Paths.StateDir, "installed-binary")
	if err := os.WriteFile(binary, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	updater.Paths.InstalledAssets = map[string]string{"raspi-media-player-linux-arm64": binary}
	version := new(atomic.Value)
	version.Store("v1.2.2")
	versionServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"version":%q,"commit":"deadbeefcafe"}`, version.Load())
	}))
	updater.Paths.HealthURL = versionServer.URL
	runner.run = func(name string, args []string) error {
		if name == "sqlite3" {
			data, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			return os.WriteFile(strings.TrimPrefix(args[1], ".backup "), data, 0600)
		}
		if name == "sh" {
			if err := os.WriteFile(binary, []byte("new binary"), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(updater.Paths.DatabasePath, []byte("migrated database"), 0600); err != nil {
				return err
			}
			version.Store("v1.2.3")
			if failUpgrade {
				return fmt.Errorf("new service failed")
			}
		}
		if name == "service" && len(args) == 2 && args[1] == "start" {
			version.Store("v1.2.2")
		}
		return nil
	}
	return updater, candidate, runner, version, binary, updater.Paths.DatabasePath, func() { versionServer.Close(); closeRelease() }
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func updaterFixture(t *testing.T, archive []byte, checksum string) (*Updater, Candidate, *recordingCommands, func()) {
	t.Helper()
	const version = "v1.2.3"
	const commit = "abc123def456"
	archiveName := "raspi-media-player_" + version + "_linux_arm64.tar.gz"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_, _ = fmt.Fprintf(w, `{"tag_name":"v1.2.3","html_url":"https://github.com/gravestench/raspi-media-player/releases/tag/v1.2.3","published_at":"2026-11-27T10:00:00Z","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`, archiveName, server.URL+"/download/archive", server.URL+"/download/checksums")
		case "/commits/v1.2.3":
			_, _ = fmt.Fprint(w, `{"sha":"abc123def456"}`)
		case "/version":
			_, _ = fmt.Fprint(w, `{"version":"v1.2.2","commit":"deadbeefcafe"}`)
		case "/download/archive":
			_, _ = w.Write(archive)
		case "/download/checksums":
			_, _ = fmt.Fprintf(w, "%s  %s\n", checksum, archiveName)
		default:
			http.NotFound(w, r)
		}
	}))
	stateDir := t.TempDir()
	dbPath := filepath.Join(stateDir, "player.sqlite")
	if err := os.WriteFile(dbPath, []byte("old database"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &recordingCommands{}
	updater := &Updater{Source: &ReleaseSource{Client: server.Client(), APIBase: server.URL}, Runner: runner, Paths: Paths{StateDir: stateDir, HealthURL: server.URL + "/version", DatabasePath: dbPath}, HTTP: server.Client()}
	candidate := Candidate{Channel: "stable", Version: version, Commit: commit}
	return updater, candidate, runner, server.Close
}

func bundleFixture(t *testing.T, version, kind string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	bundle := "raspi-media-player_" + version + "_linux_arm64/"
	for _, name := range []string{"raspi-media-player-linux-arm64", "raspi-media-player-networkd-linux-arm64", "raspi-media-player-maintd-linux-arm64", "raspi-media-player.init", "raspi-media-player.default", "raspi-media-player-networkd.service", "raspi-media-player-maintd.service", "network-preflight.sh", "network-identity.sh", "service-manager.sh", "diagnose.sh", "soak.sh"} {
		data := []byte(name)
		if err := tarWriter.WriteHeader(&tar.Header{Name: bundle + name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if kind != "normal" {
		name := bundle + "../outside"
		typeflag := byte(tar.TypeReg)
		if kind == "symlink" {
			name = bundle + "link"
			typeflag = tar.TypeSymlink
		}
		if err := tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0755, Typeflag: typeflag, Linkname: "../outside"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
