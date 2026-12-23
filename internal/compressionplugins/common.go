package compressionplugins

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dbusvn/router/internal/config"
)

const pluginMaxDownloadBytes = 200 << 20

func pluginDir(name string) string {
	return filepath.Join(config.ResolveDataDir(), "plugins", name)
}

func ensurePluginDir(name string) (string, error) {
	dir := pluginDir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func newPluginHTTPClient() *http.Client {
	return &http.Client{Timeout: 120 * time.Second}
}

func downloadPluginFile(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "DbusvnRouter-PluginInstaller")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s: exceeds %d bytes", url, limit)
	}
	return data, nil
}

func extractTarGzBinary(data []byte, binaryName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg || filepath.Base(hdr.Name) != binaryName {
			continue
		}
		out, err := io.ReadAll(io.LimitReader(tr, pluginMaxDownloadBytes+1))
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || int64(len(out)) > pluginMaxDownloadBytes {
			return nil, fmt.Errorf("archive member %s has invalid size", hdr.Name)
		}
		return out, nil
	}
	return nil, fmt.Errorf("archive does not contain %s", binaryName)
}

func extractZipFile(data []byte, match func(string) bool) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !match(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, readErr := io.ReadAll(io.LimitReader(rc, pluginMaxDownloadBytes+1))
		rc.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(out) == 0 || int64(len(out)) > pluginMaxDownloadBytes {
			return nil, fmt.Errorf("archive member %s has invalid size", f.Name)
		}
		return out, nil
	}
	return nil, fmt.Errorf("archive member not found")
}

// extractZipSubdir extracts the single directory named packageName found
// anywhere in a GitHub source archive into dest (which becomes the package
// root, e.g. dest/tooltrim/core.py).
func extractZipSubdir(data []byte, packageName, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	needle := "/" + packageName + "/"
	prefix := ""
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if idx := strings.Index(name, needle); idx >= 0 {
			prefix = name[:idx+len(needle)]
			break
		}
	}
	if prefix == "" {
		return fmt.Errorf("archive does not contain %s/", packageName)
	}
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(name, prefix)
		if rel == "" {
			continue
		}
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("unsafe archive path %q", f.Name)
		}
		target := filepath.Join(dest, clean)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 8<<20))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func installArchiveDir(name string, build func(tmp string) error) error {
	final, err := ensurePluginDir(name)
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", final, time.Now().UnixNano())
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := build(tmp); err != nil {
		return err
	}
	if err := os.RemoveAll(final); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}
