package dashboard

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dbusvn/router/internal/config"
	"dbusvn/router/internal/handlerutil"
)

const memoryPluginRepo = "https://github.com/quangapit/dbusvn-memory"

// Package-level seams keep the handler tests offline.
var (
	memoryPluginZipURL = memoryPluginRepo + "/archive/refs/heads/main.zip"
	memoryPluginClient = &http.Client{Timeout: 90 * time.Second}
)

type memoryPluginInfo struct {
	Installed       bool   `json:"installed"`
	Path            string `json:"path"`
	Version         string `json:"version,omitempty"`
	Repo            string `json:"repo"`
	OpenCodeCommand string `json:"opencodeCommand"`
	DataOnlyCommand string `json:"dataOnlyCommand"`
}

func memoryPluginDir() string {
	return filepath.Join(config.ResolveDataDir(), "dbusvn-memory")
}

func memoryPluginStatus() memoryPluginInfo {
	dir := memoryPluginDir()
	info := memoryPluginInfo{
		Path:            dir,
		Repo:            memoryPluginRepo,
		OpenCodeCommand: `opencode plugin "dbusvn@git+https://github.com/quangapit/dbusvn-memory.git#main" -g`,
		DataOnlyCommand: "npx -y github:quangapit/dbusvn-memory#main <host-id> --data-only",
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &pkg) == nil {
			info.Version = pkg.Version
		}
	}
	if st, err := os.Stat(filepath.Join(dir, "plugin.js")); err == nil && !st.IsDir() {
		info.Installed = true
	}
	return info
}

// HandleMemoryPluginStatus handles GET /api/tokensaver/memory/status.
func (h *DashboardHandler) HandleMemoryPluginStatus(w http.ResponseWriter, r *http.Request) {
	handlerutil.WriteJSON(w, http.StatusOK, memoryPluginStatus())
}

// HandleMemoryPluginInstall handles POST /api/tokensaver/memory/install.
// It downloads the public dbusvn-memory archive into DATA_DIR/dbusvn-memory.
func (h *DashboardHandler) HandleMemoryPluginInstall(w http.ResponseWriter, r *http.Request) {
	info := memoryPluginStatus()
	if info.Installed {
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"alreadyInstalled": true,
			"plugin":           info,
		})
		return
	}
	if err := installMemoryPlugin(r.Context()); err != nil {
		writePlainError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"plugin":  memoryPluginStatus(),
	})
}

func installMemoryPlugin(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, memoryPluginZipURL, nil)
	if err != nil {
		return fmt.Errorf("memory plugin: build request: %w", err)
	}
	resp, err := memoryPluginClient.Do(req)
	if err != nil {
		return fmt.Errorf("memory plugin: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("memory plugin: download returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("memory plugin: read archive: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return fmt.Errorf("memory plugin: open archive: %w", err)
	}

	final := memoryPluginDir()
	tmp := fmt.Sprintf("%s.tmp-%d", final, time.Now().UnixNano())
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return fmt.Errorf("memory plugin: create temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		slash := strings.IndexByte(name, '/')
		if slash < 0 {
			continue
		}
		rel := name[slash+1:]
		if rel == "" {
			continue
		}
		if strings.HasPrefix(rel, "/") || strings.Contains(rel, "../") || rel == ".." {
			return fmt.Errorf("memory plugin: unsafe archive path %q", f.Name)
		}
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("memory plugin: unsafe archive path %q", f.Name)
		}
		dest := filepath.Join(tmp, clean)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return fmt.Errorf("memory plugin: create dir: %w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return fmt.Errorf("memory plugin: create parent dir: %w", err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("memory plugin: open archive member: %w", err)
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return fmt.Errorf("memory plugin: write file: %w", err)
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 4<<20))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return fmt.Errorf("memory plugin: copy file: %w", copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("memory plugin: close file: %w", closeErr)
		}
	}

	if _, err := os.Stat(filepath.Join(tmp, "plugin.js")); err != nil {
		return fmt.Errorf("memory plugin: archive did not contain plugin.js")
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return fmt.Errorf("memory plugin: create data dir: %w", err)
	}
	_ = os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("memory plugin: move into place: %w", err)
	}
	return nil
}
