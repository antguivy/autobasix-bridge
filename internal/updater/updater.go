package updater

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/version"
)

const (
	DefaultRepoSlug       = "antguivy/autobasix-bridge"
	maxDownloadedBinBytes = 100 << 20 // 100 MiB safety cap
)

var (
	ErrQueueBusy         = errors.New("cannot apply update while print jobs are in flight")
	ErrManagedByPackage  = errors.New("system package (/usr/bin) must be updated via .deb / apt")
	ErrNoUpdateAvailable = errors.New("already running the latest version")
	ErrAssetNotFound     = errors.New("release does not contain binary for this OS/arch")
	ErrChecksumMismatch  = errors.New("downloaded binary SHA256 verification failed")
	ErrSignatureInvalid  = errors.New("release manifest Ed25519 signature verification failed")
)

type GitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type GitHubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Prerelease  bool          `json:"prerelease"`
	Draft       bool          `json:"draft"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Assets      []GitHubAsset `json:"assets"`
}

type CheckResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	Channel         string `json:"channel"`
	UpdateAvailable bool   `json:"update_available"`
	AssetName       string `json:"asset_name,omitempty"`
	DownloadURL     string `json:"download_url,omitempty"`
	ChecksumsURL    string `json:"checksums_url,omitempty"`
	SignatureURL    string `json:"signature_url,omitempty"`
	ReleaseURL      string `json:"release_url,omitempty"`
	PublishedAt     string `json:"published_at,omitempty"`
	CheckedAt       string `json:"checked_at"`
}

type ApplyResult struct {
	Status          string `json:"status"`
	PreviousVersion string `json:"previous_version"`
	UpdatedVersion  string `json:"updated_version"`
	ExecutablePath  string `json:"executable_path"`
	BackupPath      string `json:"backup_path"`
	SHA256          string `json:"sha256"`
	Restarting      bool   `json:"restarting"`
}

type Updater struct {
	mu                  sync.Mutex
	repoSlug            string
	channel             string
	customFeedURL       string
	ed25519PubKeyHex    string
	httpClient          *http.Client
	jobStore            *jobs.Store
	resolveExecutable   func() (string, error)
	spawnReplacement    func(exePath string, args []string) error
	onRestart           func()
	lastCheck           *CheckResult
}

type Option func(*Updater)

func WithFeedURL(u string) Option {
	return func(up *Updater) { up.customFeedURL = strings.TrimSpace(u) }
}

func WithChannel(ch string) Option {
	return func(up *Updater) { up.channel = normalizeChannel(ch) }
}

func WithEd25519PublicKeyHex(hexKey string) Option {
	return func(up *Updater) { up.ed25519PubKeyHex = strings.TrimSpace(hexKey) }
}

func WithExecutablePath(fn func() (string, error)) Option {
	return func(up *Updater) { up.resolveExecutable = fn }
}

func WithRestartHooks(spawn func(string, []string) error, onRestart func()) Option {
	return func(up *Updater) {
		if spawn != nil {
			up.spawnReplacement = spawn
		}
		if onRestart != nil {
			up.onRestart = onRestart
		}
	}
}

func New(jobStore *jobs.Store, opts ...Option) *Updater {
	up := &Updater{
		repoSlug:          DefaultRepoSlug,
		channel:           "stable",
		httpClient:        &http.Client{Timeout: 30 * time.Second},
		jobStore:          jobStore,
		resolveExecutable: os.Executable,
		spawnReplacement:  defaultSpawnReplacement,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(up)
		}
	}
	return up
}

func defaultSpawnReplacement(exePath string, args []string) error {
	cmd := exec.Command(exePath, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Start()
}

func normalizeChannel(ch string) string {
	if strings.EqualFold(strings.TrimSpace(ch), "canary") {
		return "canary"
	}
	return "stable"
}

// ExpectedAssetName returns the GitHub Release filename for the given OS/arch.
func ExpectedAssetName(goos, goarch string) string {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	return fmt.Sprintf("autobasix-bridge-%s-%s%s", goos, goarch, ext)
}

// CompareSemver compares two semver strings (with optional leading "v").
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
func CompareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	// Stable release (empty pre) is greater than pre-release (e.g. 2.0.0 > 2.0.0-rc1)
	if pa.pre == "" && pb.pre != "" {
		return 1
	}
	if pa.pre != "" && pb.pre == "" {
		return -1
	}
	if pa.pre < pb.pre {
		return -1
	}
	if pa.pre > pb.pre {
		return 1
	}
	return 0
}

type semverParts struct {
	nums [3]int
	pre  string
}

func parseSemverParts(raw string) semverParts {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "v"))
	if idx := strings.IndexByte(s, '+'); idx != -1 {
		s = s[:idx]
	}
	var out semverParts
	if idx := strings.IndexByte(s, '-'); idx != -1 {
		out.pre = s[idx+1:]
		s = s[:idx]
	}
	segs := strings.Split(s, ".")
	for i := 0; i < len(segs) && i < 3; i++ {
		n, _ := strconv.Atoi(segs[i])
		out.nums[i] = n
	}
	return out
}

func (u *Updater) feedEndpoint() string {
	if u.customFeedURL != "" {
		return u.customFeedURL
	}
	if u.channel == "canary" {
		return fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=10", u.repoSlug)
	}
	return fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", u.repoSlug)
}

// Check queries the configured release feed and reports whether a newer version exists.
func (u *Updater) Check(ctx context.Context) (CheckResult, error) {
	rel, err := u.fetchTargetRelease(ctx)
	if err != nil {
		return CheckResult{}, err
	}

	assetName := ExpectedAssetName(runtime.GOOS, runtime.GOARCH)
	latest := strings.TrimPrefix(rel.TagName, "v")
	current := strings.TrimPrefix(version.Version, "v")

	res := CheckResult{
		CurrentVersion:  current,
		LatestVersion:   latest,
		Channel:         u.channel,
		UpdateAvailable: CompareSemver(current, latest) < 0,
		AssetName:       assetName,
		ReleaseURL:      rel.HTMLURL,
		PublishedAt:     rel.PublishedAt,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}

	for _, asset := range rel.Assets {
		switch asset.Name {
		case assetName:
			res.DownloadURL = asset.BrowserDownloadURL
		case "checksums.txt":
			res.ChecksumsURL = asset.BrowserDownloadURL
		case "checksums.txt.sig":
			res.SignatureURL = asset.BrowserDownloadURL
		}
	}

	u.mu.Lock()
	u.lastCheck = &res
	u.mu.Unlock()

	return res, nil
}

// LastCheck returns the most recent update check result if available.
func (u *Updater) LastCheck() *CheckResult {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.lastCheck == nil {
		return nil
	}
	copyVal := *u.lastCheck
	return &copyVal
}

func (u *Updater) fetchTargetRelease(ctx context.Context) (GitHubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.feedEndpoint(), nil)
	if err != nil {
		return GitHubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Autobasix-Print/"+version.Version)

	resp, err := u.httpClient.Do(req)
	if err != nil {
		return GitHubRelease{}, fmt.Errorf("failed to fetch release feed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GitHubRelease{}, fmt.Errorf("release feed HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if u.channel == "canary" && u.customFeedURL == "" {
		var list []GitHubRelease
		if err := json.Unmarshal(body, &list); err != nil {
			return GitHubRelease{}, err
		}
		for _, r := range list {
			if !r.Draft {
				return r, nil
			}
		}
		return GitHubRelease{}, errors.New("no releases found in canary channel")
	}

	var rel GitHubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return GitHubRelease{}, err
	}
	return rel, nil
}

// Apply downloads, verifies SHA256 (+ Ed25519 if configured), checks that no print
// jobs are in flight, atomically replaces the binary with rollback protection, and
// triggers a restart of the new binary.
func (u *Updater) Apply(ctx context.Context) (ApplyResult, error) {
	if u.jobStore != nil && u.jobStore.Summary().InFlight > 0 {
		return ApplyResult{}, ErrQueueBusy
	}

	exePath, err := u.resolveExecutable()
	if err != nil {
		return ApplyResult{}, fmt.Errorf("could not resolve executable path: %w", err)
	}
	if strings.HasPrefix(exePath, "/usr/bin/") || strings.HasPrefix(exePath, "/opt/") {
		return ApplyResult{}, ErrManagedByPackage
	}

	check, err := u.Check(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	if !check.UpdateAvailable {
		return ApplyResult{}, ErrNoUpdateAvailable
	}
	if check.DownloadURL == "" {
		return ApplyResult{}, ErrAssetNotFound
	}
	if check.ChecksumsURL == "" {
		return ApplyResult{}, errors.New("release is missing checksums.txt for SHA256 verification")
	}

	checksumsBytes, err := u.downloadBytes(ctx, check.ChecksumsURL, 1<<20)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("failed to download checksums.txt: %w", err)
	}

	if u.ed25519PubKeyHex != "" {
		if check.SignatureURL == "" {
			return ApplyResult{}, fmt.Errorf("%w: missing checksums.txt.sig", ErrSignatureInvalid)
		}
		sigBytes, err := u.downloadBytes(ctx, check.SignatureURL, 4096)
		if err != nil {
			return ApplyResult{}, fmt.Errorf("%w: %v", ErrSignatureInvalid, err)
		}
		if err := verifyEd25519(u.ed25519PubKeyHex, checksumsBytes, sigBytes); err != nil {
			return ApplyResult{}, err
		}
	}

	expectedSHA, ok := parseChecksumForAsset(string(checksumsBytes), check.AssetName)
	if !ok {
		return ApplyResult{}, fmt.Errorf("checksums.txt does not list %s", check.AssetName)
	}

	dir := filepath.Dir(exePath)
	tmpFile, err := os.CreateTemp(dir, ".autobasix-update-*")
	if err != nil {
		return ApplyResult{}, fmt.Errorf("could not create staging file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	actualSHA, err := u.downloadToFileAndHash(ctx, check.DownloadURL, tmpFile)
	_ = tmpFile.Close()
	if err != nil {
		return ApplyResult{}, err
	}
	if !strings.EqualFold(actualSHA, expectedSHA) {
		return ApplyResult{}, fmt.Errorf("%w: expected %s, got %s", ErrChecksumMismatch, expectedSHA, actualSHA)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0755)
	}

	// Double-check queue drain right before swap
	if u.jobStore != nil && u.jobStore.Summary().InFlight > 0 {
		return ApplyResult{}, ErrQueueBusy
	}

	backupPath := exePath + ".bak"
	_ = os.Remove(backupPath)

	if err := os.Rename(exePath, backupPath); err != nil {
		return ApplyResult{}, fmt.Errorf("failed to stage backup of current binary: %w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		// Rollback immediately
		_ = os.Rename(backupPath, exePath)
		return ApplyResult{}, fmt.Errorf("failed to swap updated binary (rolled back): %w", err)
	}
	cleanupTmp = false

	restarted := false
	if u.spawnReplacement != nil {
		if err := u.spawnReplacement(exePath, os.Args[1:]); err != nil {
			// Rollback if replacement binary fails to launch
			_ = os.Remove(exePath)
			_ = os.Rename(backupPath, exePath)
			return ApplyResult{}, fmt.Errorf("new binary failed to launch (rolled back): %w", err)
		}
		restarted = true
		if u.onRestart != nil {
			go u.onRestart()
		}
	}

	log.Printf("Auto-updater applied v%s (sha256=%s)", check.LatestVersion, actualSHA)
	return ApplyResult{
		Status:          "updated",
		PreviousVersion: check.CurrentVersion,
		UpdatedVersion:  check.LatestVersion,
		ExecutablePath:  exePath,
		BackupPath:      backupPath,
		SHA256:          actualSHA,
		Restarting:      restarted,
	}, nil
}

// CleanupOldArtifacts removes leftover .bak files created during a prior self-update.
func CleanupOldArtifacts() {
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	_ = os.Remove(exePath + ".bak")
}

func (u *Updater) downloadBytes(ctx context.Context, targetURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (u *Updater) downloadToFileAndHash(ctx context.Context, targetURL string, dst *os.File) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to download update binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download binary HTTP %d", resp.StatusCode)
	}

	h := sha256.New()
	mw := io.MultiWriter(dst, h)
	if _, err := io.Copy(mw, io.LimitReader(resp.Body, maxDownloadedBinBytes)); err != nil {
		return "", fmt.Errorf("failed writing update binary: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func parseChecksumForAsset(content, assetName string) (string, bool) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 {
			name := strings.TrimPrefix(fields[1], "*")
			if name == assetName {
				return strings.ToLower(fields[0]), true
			}
		}
	}
	return "", false
}

func verifyEd25519(pubHex string, msg, rawSig []byte) error {
	pubBytes, err := hex.DecodeString(strings.TrimSpace(pubHex))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: invalid public key", ErrSignatureInvalid)
	}

	sigText := strings.TrimSpace(string(rawSig))
	var sig []byte
	if len(rawSig) == ed25519.SignatureSize {
		sig = rawSig
	} else if dec, err := hex.DecodeString(sigText); err == nil && len(dec) == ed25519.SignatureSize {
		sig = dec
	} else if dec, err := base64.StdEncoding.DecodeString(sigText); err == nil && len(dec) == ed25519.SignatureSize {
		sig = dec
	} else {
		return fmt.Errorf("%w: invalid signature format", ErrSignatureInvalid)
	}

	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sig) {
		return ErrSignatureInvalid
	}
	return nil
}
