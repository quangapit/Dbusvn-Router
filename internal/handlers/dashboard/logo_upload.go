package dashboard

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dbusvn/router/internal/config"
	"dbusvn/router/internal/handlerutil"
)

// The white-label assets are the dashboard files an operator supplies as a
// file rather than as a URL. They land under DATA_DIR/uploads and are served
// back from /uploads, so a gateway with no public host still gets a branded
// sidebar and login screen: the <img> points at the gateway itself.
const (
	// logoUploadField is the multipart field name the dashboard posts.
	logoUploadField = "file"
	// logoMaxBytes caps the stored asset. A logo is a small image; anything
	// near this size is not a logo, and an unbounded write into the operator's
	// data dir is what the cap exists to prevent.
	logoMaxBytes = 2 << 20
	// logoMaxRequestBytes bounds the total multipart request body so an
	// oversized upload fails before spilling tens of megabytes to temp files.
	logoMaxRequestBytes = logoMaxBytes + (256 << 10)
	// logoUploadMemory is the in-memory portion ParseMultipartForm buffers
	// before spilling to disk. The logo itself is far smaller; this only
	// bounds the form scaffolding.
	logoUploadMemory = 1 << 20
	// uploadsDirName is the subdirectory of DATA_DIR holding operator-supplied
	// dashboard assets.
	uploadsDirName = "uploads"
)

// logoExtensions maps the accepted file extensions to the media type served
// for them. The set is deliberately small: these are the image formats a
// browser renders in an <img>, and an SVG is included because it is the format
// a logo is usually authored in.
var logoExtensions = map[string]string{
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".webp": "image/webp",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
}

// trayIconExtensions lists the formats the Windows tray companion can convert
// to ICO. SVG/WebP are intentionally absent: the tray's standard-library
// decoder cannot read them and would silently fall back to the embedded icon.
var trayIconExtensions = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".ico":  "image/x-icon",
}

type brandingAssetSpec struct {
	base         string
	settingKey   string
	responseKey  string
	label        string
	extensions   map[string]string
	allowedTypes string
}

// brandingAssets lists the fixed slots an operator may upload. The slot names
// are fixed rather than derived from the client filename so an upload can never
// address a file outside DATA_DIR/uploads.
var brandingAssets = map[string]brandingAssetSpec{
	"logo": {
		base:         "logo",
		settingKey:   appLogoUrlSettingKey,
		responseKey:  "appLogoUrl",
		label:        "logo",
		extensions:   logoExtensions,
		allowedTypes: "PNG, SVG, WebP or JPEG",
	},
	"loginLogo": {
		base:         "login-logo",
		settingKey:   loginLogoSettingKey,
		responseKey:  "loginLogo",
		label:        "login logo",
		extensions:   logoExtensions,
		allowedTypes: "PNG, SVG, WebP or JPEG",
	},
	"trayIcon": {
		base:         "tray-icon",
		settingKey:   trayIconSettingKey,
		responseKey:  "trayIcon",
		label:        "tray icon",
		extensions:   trayIconExtensions,
		allowedTypes: "PNG, JPEG or ICO",
	},
}

func brandingAssetForTarget(target string) (brandingAssetSpec, bool) {
	switch strings.TrimSpace(target) {
	case "", "logo", "appLogoUrl":
		return brandingAssets["logo"], true
	case "loginLogo", "login-logo", "login_logo":
		return brandingAssets["loginLogo"], true
	case "trayIcon", "tray-icon", "tray_icon":
		return brandingAssets["trayIcon"], true
	default:
		return brandingAssetSpec{}, false
	}
}

// brandingAssetForPath validates a stored/public URL path and returns the
// matching slot and fixed filename. A path containing another slash after
// /uploads/ is rejected so a hand-edited setting cannot escape the directory.
func brandingAssetForPath(path string) (brandingAssetSpec, string, bool) {
	if cut := strings.IndexAny(path, "?#"); cut >= 0 {
		path = path[:cut]
	}
	prefix := "/" + uploadsDirName + "/"
	if !strings.HasPrefix(path, prefix) {
		return brandingAssetSpec{}, "", false
	}
	name := strings.TrimPrefix(path, prefix)
	if name == "" || strings.ContainsAny(name, "/\\") {
		return brandingAssetSpec{}, "", false
	}
	ext := strings.ToLower(filepath.Ext(name))
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	for _, spec := range brandingAssets {
		if spec.base != stem {
			continue
		}
		if _, ok := spec.extensions[ext]; ok {
			return spec, spec.base + ext, true
		}
	}
	return brandingAssetSpec{}, "", false
}

// logoDir returns the directory holding uploaded branding assets, creating it
// on first use. It lives beside db/ and run/ under the same resolved data dir,
// so a deployment that moves DATA_DIR moves its assets with it.
func logoDir() (string, error) {
	dir := filepath.Join(config.ResolveDataDir(), uploadsDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// logoFileName is the single stored name for the default logo, derived from
// the extension the upload actually carries. A fixed name means replacing the
// logo overwrites the previous asset instead of leaving a stale file behind.
func logoFileName(ext string) string {
	return "logo" + ext
}

// HandleUploadLogo handles POST /api/settings/logo.
//
// The body is multipart/form-data with a "file" field and an optional "target"
// field: empty/"logo" updates appLogoUrl, "loginLogo" updates loginLogo and
// "trayIcon" updates trayIcon. On success the stored setting is rewritten to
// the path this gateway serves the file from (/uploads/<slot>.<ext>).
//
// The extension is taken from the uploaded filename, but the stored name is
// not: the client's filename is never used as a path component, so a filename
// carrying "../" cannot escape the uploads directory.
func (h *DashboardHandler) HandleUploadLogo(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.Repo == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "settings repository unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxRequestBytes)
	if err := r.ParseMultipartForm(logoUploadMemory); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to parse multipart form: "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	target := strings.TrimSpace(r.FormValue("target"))
	if target == "" {
		target = strings.TrimSpace(r.URL.Query().Get("target"))
	}
	spec, ok := brandingAssetForTarget(target)
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "unknown upload target")
		return
	}

	file, header, err := r.FormFile(logoUploadField)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "missing '"+logoUploadField+"' field in multipart form")
		return
	}
	defer func() { _ = file.Close() }()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	mediaType, ok := spec.extensions[ext]
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, spec.label+" must be a "+spec.allowedTypes+" image")
		return
	}
	if header.Size > logoMaxBytes {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, spec.label+" must be 2 MB or smaller")
		return
	}

	dir, err := logoDir()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to prepare the upload directory: "+err.Error())
		return
	}

	// Stage in a temporary file and persist the settings update before replacing
	// the live asset so a failed write or DB error leaves the existing asset intact.
	limited := io.LimitReader(file, logoMaxBytes+1)
	tmp, err := os.CreateTemp(dir, "."+spec.base+"-upload-*")
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to create the image file: "+err.Error())
		return
	}
	tmpName := tmp.Name()
	written, copyErr := func() (int64, error) {
		defer func() { _ = tmp.Close() }()
		return io.Copy(tmp, limited)
	}()
	if copyErr != nil {
		_ = os.Remove(tmpName)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to write the image file: "+copyErr.Error())
		return
	}
	if written > logoMaxBytes {
		_ = os.Remove(tmpName)
		handlerutil.WriteJSONError(w, http.StatusBadRequest, spec.label+" must be 2 MB or smaller")
		return
	}

	fileName := spec.base + ext
	// The stored filename is fixed per slot, so a cache-busting version query
	// makes every upload a distinct browser/edge URL. Without it a re-upload
	// kept the same URL and a cached copy (Cloudflare Browser Cache TTL, or the
	// browser's own cache) could keep showing the old image/broken file.
	assetURL := "/" + uploadsDirName + "/" + fileName + "?v=" + strconv.FormatInt(time.Now().UnixNano(), 36)
	updates := map[string]any{spec.settingKey: assetURL}
	if err := h.Repo.UpdateSettingsRaw(updates); err != nil {
		_ = os.Remove(tmpName)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to save the branding setting: "+err.Error())
		return
	}
	if err := os.Rename(tmpName, filepath.Join(dir, fileName)); err != nil {
		_ = os.Remove(tmpName)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to finalize the image file: "+err.Error())
		return
	}
	for staleExt := range spec.extensions {
		if staleExt == ext {
			continue
		}
		_ = os.Remove(filepath.Join(dir, spec.base+staleExt))
	}

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		spec.responseKey: assetURL,
		"url":            assetURL,
		"mediaType":      mediaType,
		"bytes":          written,
	})
}

// logoClearedByUpdate reports whether this settings write clears appLogoUrl,
// and if so which stored path is being replaced.
func logoClearedByUpdate(h *DashboardHandler, updates map[string]any) (string, bool) {
	value, ok := updates[appLogoUrlSettingKey]
	if !ok {
		return "", false
	}
	logo, _ := value.(string)
	if strings.TrimSpace(logo) != "" {
		return "", false
	}
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		return "", false
	}
	previous, _ := raw[appLogoUrlSettingKey].(string)
	if !isUploadedLogoPath(previous) {
		return "", false
	}
	return previous, true
}

// isUploadedLogoPath reports whether a stored branding value names an asset
// this gateway uploaded, as opposed to a remote URL or a path the operator
// serves themselves.
func isUploadedLogoPath(value string) bool {
	return strings.HasPrefix(value, "/"+uploadsDirName+"/")
}

// removeUploadedLogo deletes the stored logo file for an uploaded path.
func removeUploadedLogo(logoURL string) {
	if !isUploadedLogoPath(logoURL) {
		return
	}
	if cut := strings.IndexAny(logoURL, "?#"); cut >= 0 {
		logoURL = logoURL[:cut]
	}
	ext := strings.ToLower(filepath.Ext(logoURL))
	if _, ok := logoExtensions[ext]; !ok {
		return
	}
	dir, err := logoDir()
	if err != nil {
		return
	}
	_ = os.Remove(filepath.Join(dir, logoFileName(ext)))
}

// clearedBrandingAssetsByUpdate returns uploaded asset paths whose settings
// are being cleared by this update. Only files this gateway uploaded are
// removed; a remote URL or operator-owned local path is left untouched.
func clearedBrandingAssetsByUpdate(h *DashboardHandler, updates map[string]any) []string {
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		return nil
	}
	var paths []string
	for _, spec := range brandingAssets {
		value, ok := updates[spec.settingKey]
		if !ok {
			continue
		}
		next, _ := value.(string)
		if strings.TrimSpace(next) != "" {
			continue
		}
		previous, _ := raw[spec.settingKey].(string)
		if _, _, valid := brandingAssetForPath(previous); valid {
			paths = append(paths, previous)
		}
	}
	return paths
}

// removeUploadedBrandingAsset deletes a stored uploaded asset. The filename is
// rebuilt from the validated slot and extension rather than taken raw from the
// stored value.
func removeUploadedBrandingAsset(assetPath string) {
	_, fileName, ok := brandingAssetForPath(assetPath)
	if !ok {
		return
	}
	dir, err := logoDir()
	if err != nil {
		return
	}
	_ = os.Remove(filepath.Join(dir, fileName))
}

// HandleServeUploads handles GET /uploads/*.
//
// It serves operator-supplied dashboard assets from DATA_DIR/uploads. The
// default logo and tray icon are mounted behind the dashboard page gate; the
// login logo has a public route because it must display before authentication.
//
// Only the fixed branding slot filenames are served. A request for any other
// path is answered 404 rather than being resolved against the directory.
func (h *DashboardHandler) HandleServeUploads(w http.ResponseWriter, r *http.Request) {
	spec, name, ok := brandingAssetForPath(r.URL.Path)
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "not found")
		return
	}
	ext := strings.ToLower(filepath.Ext(name))
	mediaType := spec.extensions[ext]

	dir, err := logoDir()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			handlerutil.WriteJSONError(w, http.StatusNotFound, "not found")
			return
		}
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = f.Close() }()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "not found")
		return
	}

	w.Header().Set("Content-Type", mediaType)
	// Uploaded assets are replaced in place under a fixed name. Never cache
	// them: the version query on new uploads busts old URLs, and this keeps
	// the URL itself from going stale when an operator reuses it.
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("CDN-Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if mediaType == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	http.ServeContent(w, r, name, stat.ModTime(), f)
}
