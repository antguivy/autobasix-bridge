package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/printer"
	"github.com/autobasix/autobasix-bridge/internal/version"
)

func TestCompareSemver(t *testing.T) {
	if CompareSemver("2.0.0", "2.1.0") >= 0 {
		t.Fatal("expected 2.0.0 < 2.1.0")
	}
	if CompareSemver("v2.1.0", "2.1.0") != 0 {
		t.Fatal("expected v2.1.0 == 2.1.0")
	}
	if CompareSemver("2.0.0-rc1", "2.0.0") >= 0 {
		t.Fatal("expected 2.0.0-rc1 < 2.0.0")
	}
	if CompareSemver("2.1.0", "2.0.9") <= 0 {
		t.Fatal("expected 2.1.0 > 2.0.9")
	}
}

func TestUpdaterCheckAndApplyWithEd25519AndRollback(t *testing.T) {
	origVersion := version.Version
	version.Version = "2.0.0"
	defer func() { version.Version = origVersion }()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}

	newBinaryBytes := []byte("new-autobasix-print-binary-v2.1.0")
	sum := sha256.Sum256(newBinaryBytes)
	assetName := ExpectedAssetName(runtime.GOOS, runtime.GOARCH)
	checksumsText := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)
	sig := ed25519.Sign(priv, []byte(checksumsText))
	sigHex := hex.EncodeToString(sig)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_ = json.NewEncoder(w).Encode(GitHubRelease{
				TagName: "v2.1.0",
				HTMLURL: "https://github.com/antguivy/autobasix-bridge/releases/tag/v2.1.0",
				Assets: []GitHubAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/bin"},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/checksums"},
					{Name: "checksums.txt.sig", BrowserDownloadURL: srv.URL + "/sig"},
				},
			})
		case "/bin":
			_, _ = w.Write(newBinaryBytes)
		case "/checksums":
			_, _ = w.Write([]byte(checksumsText))
		case "/sig":
			_, _ = w.Write([]byte(sigHex))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	fakeExe := filepath.Join(tmpDir, "autobasix-print")
	if err := os.WriteFile(fakeExe, []byte("old-binary-v2.0.0"), 0755); err != nil {
		t.Fatalf("failed to write fake exe: %v", err)
	}

	jobStore := jobs.NewStore("")
	spawned := false
	restarted := make(chan struct{}, 1)

	up := New(
		jobStore,
		WithFeedURL(srv.URL+"/feed"),
		WithEd25519PublicKeyHex(hex.EncodeToString(pub)),
		WithExecutablePath(func() (string, error) { return fakeExe, nil }),
		WithRestartHooks(
			func(exePath string, _ []string) error {
				spawned = true
				return nil
			},
			func() {
				restarted <- struct{}{}
			},
		),
	)

	// 1. Refuse update when a print job is in flight
	rec, _, _ := jobStore.Begin(printer.PrintRequest{Type: "network", Target: "127.0.0.1:9100", Data: "QQ=="})
	if _, err := up.Apply(context.Background()); !errors.Is(err, ErrQueueBusy) {
		t.Fatalf("expected ErrQueueBusy while job in flight, got %v", err)
	}
	jobStore.Complete(rec.ID, nil, printer.PrintRequest{})

	// 2. Apply update cleanly
	res, err := up.Apply(context.Background())
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if res.UpdatedVersion != "2.1.0" || !spawned || !res.Restarting {
		t.Fatalf("unexpected apply result: %+v spawned=%v", res, spawned)
	}
	<-restarted

	installedBytes, err := os.ReadFile(fakeExe)
	if err != nil || string(installedBytes) != string(newBinaryBytes) {
		t.Fatalf("expected fakeExe to be replaced with new binary, got %q (%v)", string(installedBytes), err)
	}
	backupBytes, err := os.ReadFile(fakeExe + ".bak")
	if err != nil || string(backupBytes) != "old-binary-v2.0.0" {
		t.Fatalf("expected backup file to hold old binary")
	}
}

func TestUpdaterRejectsBadChecksum(t *testing.T) {
	origVersion := version.Version
	version.Version = "2.0.0"
	defer func() { version.Version = origVersion }()

	assetName := ExpectedAssetName(runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_ = json.NewEncoder(w).Encode(GitHubRelease{
				TagName: "v2.1.0",
				Assets: []GitHubAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/bin"},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/checksums"},
				},
			})
		case "/bin":
			_, _ = w.Write([]byte("tampered-binary"))
		case "/checksums":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  " + assetName + "\n"))
		}
	}))
	defer srv.Close()

	fakeExe := filepath.Join(t.TempDir(), "autobasix-print")
	_ = os.WriteFile(fakeExe, []byte("original"), 0755)

	up := New(
		jobs.NewStore(""),
		WithFeedURL(srv.URL+"/feed"),
		WithExecutablePath(func() (string, error) { return fakeExe, nil }),
	)

	_, err := up.Apply(context.Background())
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}

	// Verify original binary untouched
	got, _ := os.ReadFile(fakeExe)
	if string(got) != "original" {
		t.Fatalf("original binary was modified on checksum failure")
	}
}

func TestWithRestartHooksPreservesDefaultSpawnWhenNil(t *testing.T) {
	up := New(jobs.NewStore(""), WithRestartHooks(nil, func() {}))
	if up.spawnReplacement == nil {
		t.Fatal("WithRestartHooks(nil, onRestart) cleared default spawnReplacement")
	}
	if up.onRestart == nil {
		t.Fatal("expected onRestart to be set")
	}
}
