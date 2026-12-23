package compressionplugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	stdjson "encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	llmtrimReleaseURL = "https://api.github.com/repos/fkiene/llmtrim/releases/latest"
)

// LLMTrimStatus reports the locally installed llmtrim CLI.
type LLMTrimStatus struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Version   string `json:"version,omitempty"`
}

func llmtrimBinaryName() string {
	if runtime.GOOS == "windows" {
		return "llmtrim.exe"
	}
	return "llmtrim"
}

func llmtrimBinaryPath() string {
	return filepath.Join(pluginDir("llmtrim"), llmtrimBinaryName())
}

func llmtrimVersionPath() string {
	return filepath.Join(pluginDir("llmtrim"), "VERSION")
}

// GetLLMTrimStatus reports whether the llmtrim CLI is present in the plugin dir.
func GetLLMTrimStatus() LLMTrimStatus {
	path := llmtrimBinaryPath()
	info, err := os.Stat(path)
	installed := err == nil && !info.IsDir() && info.Size() > 0
	version := ""
	if raw, readErr := os.ReadFile(llmtrimVersionPath()); readErr == nil {
		version = strings.TrimSpace(string(raw))
	}
	return LLMTrimStatus{Installed: installed, Path: path, Version: version}
}

func llmtrimAssetName(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "llmtrim-x86_64-unknown-linux-musl.tar.gz", nil
	case "linux/arm64":
		return "llmtrim-aarch64-unknown-linux-gnu.tar.gz", nil
	case "darwin/amd64":
		return "llmtrim-x86_64-apple-darwin.tar.gz", nil
	case "darwin/arm64":
		return "llmtrim-aarch64-apple-darwin.tar.gz", nil
	case "windows/amd64":
		return "llmtrim-x86_64-pc-windows-msvc.zip", nil
	case "windows/arm64":
		return "llmtrim-aarch64-pc-windows-msvc.zip", nil
	default:
		return "", fmt.Errorf("llmtrim: unsupported platform %s/%s", goos, goarch)
	}
}

var sha256Hex = regexp.MustCompile(`^[a-f0-9]{64}$`)

func verifySHA256(data []byte, expected string) error {
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != strings.ToLower(strings.TrimSpace(expected)) {
		return fmt.Errorf("checksum mismatch: got %s, want %s", got, expected)
	}
	return nil
}

// InstallLLMTrim downloads the latest llmtrim release binary for this platform
// into DATA_DIR/plugins/llmtrim and verifies its published SHA256 when present.
func InstallLLMTrim(ctx context.Context) error {
	client := newPluginHTTPClient()
	relData, err := downloadPluginFile(ctx, client, llmtrimReleaseURL, 4<<20)
	if err != nil {
		return fmt.Errorf("llmtrim: fetch release: %w", err)
	}
	var release struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := stdjson.Unmarshal(relData, &release); err != nil {
		return fmt.Errorf("llmtrim: decode release: %w", err)
	}
	want, err := llmtrimAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	assetURL := ""
	shaURL := ""
	for _, asset := range release.Assets {
		if asset.Name == want {
			assetURL = asset.BrowserDownloadURL
		}
		if asset.Name == want+".sha256" {
			shaURL = asset.BrowserDownloadURL
		}
	}
	if assetURL == "" {
		return fmt.Errorf("llmtrim: release %s has no asset %s", release.TagName, want)
	}

	expected := ""
	if shaURL != "" {
		shaData, shaErr := downloadPluginFile(ctx, client, shaURL, 1024)
		if shaErr != nil {
			return fmt.Errorf("llmtrim: fetch checksum: %w", shaErr)
		}
		fields := strings.Fields(strings.ToLower(string(shaData)))
		if len(fields) == 0 || !sha256Hex.MatchString(fields[0]) {
			return fmt.Errorf("llmtrim: invalid published checksum")
		}
		expected = fields[0]
	}
	archive, err := downloadPluginFile(ctx, client, assetURL, pluginMaxDownloadBytes)
	if err != nil {
		return fmt.Errorf("llmtrim: download: %w", err)
	}
	if expected != "" {
		if err := verifySHA256(archive, expected); err != nil {
			return fmt.Errorf("llmtrim: %w", err)
		}
	}
	bin, err := extractLLMTrimArchive(archive, want)
	if err != nil {
		return err
	}
	return writeInstalledLLMTrim(bin, release.TagName)
}

func extractLLMTrimArchive(archive []byte, assetName string) ([]byte, error) {
	if strings.HasSuffix(assetName, ".zip") {
		bin, err := extractZipFile(archive, func(name string) bool {
			return filepath.Base(name) == "llmtrim.exe" || filepath.Base(name) == "llmtrim"
		})
		if err != nil {
			return nil, fmt.Errorf("llmtrim: extract zip: %w", err)
		}
		return bin, nil
	}
	bin, err := extractTarGzBinary(archive, "llmtrim")
	if err != nil {
		return nil, fmt.Errorf("llmtrim: extract archive: %w", err)
	}
	return bin, nil
}

func writeInstalledLLMTrim(bin []byte, version string) error {
	dir, err := ensurePluginDir("llmtrim")
	if err != nil {
		return fmt.Errorf("llmtrim: create plugin dir: %w", err)
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.tmp-%d", llmtrimBinaryName(), time.Now().UnixNano()))
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return fmt.Errorf("llmtrim: write binary: %w", err)
	}
	if err := os.Rename(tmp, llmtrimBinaryPath()); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("llmtrim: install binary: %w", err)
	}
	if version != "" {
		_ = os.WriteFile(llmtrimVersionPath(), []byte(strings.TrimSpace(version)+"\n"), 0o644)
	}
	return nil
}

// ApplyLLMTrim runs the installed llmtrim CLI over one request body. It fails
// open: missing binary, timeout, malformed output or a larger output all return
// the original body unchanged. Provider shape is auto-detected by the CLI.
func ApplyLLMTrim(ctx context.Context, body []byte, provider string) ([]byte, bool, error) {
	if len(body) == 0 {
		return body, false, nil
	}
	path := llmtrimBinaryPath()
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return body, false, fmt.Errorf("llmtrim is not installed")
	}
	kind := strings.ToLower(strings.TrimSpace(provider))
	switch kind {
	case "anthropic", "claude":
		kind = "anthropic"
	case "google", "gemini":
		kind = "google"
	default:
		kind = "openai"
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, path, "compress", "--provider", kind)
	cmd.Env = append(os.Environ(),
		"LLMTRIM_NO_UPDATE_CHECK=1",
		"LLMTRIM_DB_PATH="+filepath.Join(pluginDir("llmtrim"), "ledger.sqlite"),
	)
	cmd.Stdin = bytes.NewReader(body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return body, false, fmt.Errorf("llmtrim compress: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	out := bytes.TrimSpace(stdout.Bytes())
	if len(out) == 0 || !stdjson.Valid(out) || len(out) >= len(body) {
		return body, false, nil
	}
	return append([]byte(nil), out...), true, nil
}
