package compressionplugins

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const tooltrimArchiveURL = "https://github.com/nac7/tooltrim/archive/refs/heads/main.zip"

// ToolTrimStatus reports whether the pure-Python tooltrim package is installed.
type ToolTrimStatus struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Python    string `json:"python,omitempty"`
	Version   string `json:"version,omitempty"`
}

func tooltrimDir() string {
	return pluginDir("tooltrim")
}

func tooltrimPackagePath() string {
	return filepath.Join(tooltrimDir(), "tooltrim")
}

func tooltrimVersionPath() string {
	return filepath.Join(tooltrimDir(), "VERSION")
}

func findPluginPython() string {
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// GetToolTrimStatus reports whether the tooltrim package and a Python runtime
// are available in the plugin directory.
func GetToolTrimStatus() ToolTrimStatus {
	path := tooltrimPackagePath()
	installed := false
	if info, err := os.Stat(filepath.Join(path, "core.py")); err == nil && !info.IsDir() {
		installed = true
	}
	version := ""
	if raw, err := os.ReadFile(tooltrimVersionPath()); err == nil {
		version = strings.TrimSpace(string(raw))
	}
	return ToolTrimStatus{
		Installed: installed,
		Path:      path,
		Python:    findPluginPython(),
		Version:   version,
	}
}

var tooltrimVersionRE = regexp.MustCompile(`__version__\s*=\s*["']([^"']+)["']`)

// InstallToolTrim downloads the zero-dependency tooltrim package from the
// repository archive into DATA_DIR/plugins/tooltrim (no pip required).
func InstallToolTrim(ctx context.Context) error {
	client := newPluginHTTPClient()
	archive, err := downloadPluginFile(ctx, client, tooltrimArchiveURL, 32<<20)
	if err != nil {
		return fmt.Errorf("tooltrim: download archive: %w", err)
	}
	return installArchiveDir("tooltrim", func(tmp string) error {
		pkgDir := filepath.Join(tmp, "tooltrim")
		if extractErr := extractZipSubdir(archive, "tooltrim", pkgDir); extractErr != nil {
			return fmt.Errorf("tooltrim: extract package: %w", extractErr)
		}
		if _, statErr := os.Stat(filepath.Join(pkgDir, "core.py")); statErr != nil {
			return fmt.Errorf("tooltrim: archive did not contain the tooltrim package")
		}
		if raw, readErr := os.ReadFile(filepath.Join(pkgDir, "__init__.py")); readErr == nil {
			if m := tooltrimVersionRE.FindSubmatch(raw); len(m) == 2 {
				_ = os.WriteFile(filepath.Join(tmp, "VERSION"), []byte(string(m[1])+"\n"), 0o644)
			}
		}
		return nil
	})
}

// tooltrimBridgeScript is the small Python bridge that loads the installed
// zero-dependency package, compresses tool-result strings in one request using
// the latest user message as the relevance query, and writes the modified
// request JSON. Exit 3 means "nothing changed" so the caller keeps the body.
const tooltrimBridgeScript = `
import json, os, sys
try:
    from tooltrim import ToolCompressor
except Exception as exc:
    print("tooltrim import failed: %s" % exc, file=sys.stderr)
    sys.exit(2)
try:
    data = json.load(sys.stdin)
except Exception as exc:
    print("tooltrim input failed: %s" % exc, file=sys.stderr)
    sys.exit(2)
if not isinstance(data, dict) or not isinstance(data.get("messages"), list):
    sys.exit(3)
try:
    budget = int(os.environ.get("TOOLTRIM_MAX_TOKENS", "512") or "512")
except Exception:
    budget = 512
budget = max(64, min(4096, budget))
tc = ToolCompressor(max_tokens=budget, add_footer=False)

def text_of(content):
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts = []
        for b in content:
            if isinstance(b, str):
                parts.append(b)
            elif isinstance(b, dict) and isinstance(b.get("text"), str):
                parts.append(b["text"])
        return "\n".join(parts)
    return ""

msgs = data["messages"]
query = ""
for m in msgs:
    if isinstance(m, dict) and m.get("role") == "user":
        t = text_of(m.get("content")).strip()
        if t:
            query = t[:2000]

changed = False

def squeeze(text):
    global changed
    if not isinstance(text, str) or len(text) <= 600:
        return text
    try:
        res = tc.compress(text, query=query or None)
        if isinstance(res.text, str) and res.text and len(res.text) < len(text):
            changed = True
            return res.text
    except Exception:
        pass
    return text

for m in msgs:
    if not isinstance(m, dict):
        continue
    if m.get("role") == "tool":
        c = m.get("content")
        if isinstance(c, str):
            m["content"] = squeeze(c)
        elif isinstance(c, list):
            for b in c:
                if isinstance(b, dict) and isinstance(b.get("text"), str):
                    b["text"] = squeeze(b["text"])
    c = m.get("content")
    if isinstance(c, list):
        for b in c:
            if not isinstance(b, dict):
                continue
            if b.get("type") == "tool_result":
                rc = b.get("content")
                if isinstance(rc, str):
                    b["content"] = squeeze(rc)
                elif isinstance(rc, list):
                    for tb in rc:
                        if isinstance(tb, dict) and isinstance(tb.get("text"), str):
                            tb["text"] = squeeze(tb["text"])

if not changed:
    sys.exit(3)
json.dump(data, sys.stdout, ensure_ascii=False, separators=(",", ":"))
`

// ApplyToolTrim compresses tool-result strings in an OpenAI or Anthropic request
// with the installed tooltrim package. Any error leaves the request untouched.
func ApplyToolTrim(ctx context.Context, body []byte, maxTokens int) ([]byte, bool, error) {
	if len(body) == 0 || !containsToolOutput(body) {
		return body, false, nil
	}
	if maxTokens <= 0 {
		maxTokens = 512
	}
	packagePath := tooltrimPackagePath()
	if info, err := os.Stat(filepath.Join(packagePath, "core.py")); err != nil || info.IsDir() {
		return body, false, fmt.Errorf("tooltrim is not installed")
	}
	python := findPluginPython()
	if python == "" {
		return body, false, fmt.Errorf("python runtime not found")
	}
	runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, python, "-c", tooltrimBridgeScript)
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+tooltrimDir(),
		fmt.Sprintf("TOOLTRIM_MAX_TOKENS=%d", maxTokens),
	)
	cmd.Stdin = bytes.NewReader(body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 3 {
			return body, false, nil
		}
		return body, false, fmt.Errorf("tooltrim compress: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	out := bytes.TrimSpace(stdout.Bytes())
	if len(out) == 0 || !stdjson.Valid(out) || len(out) >= len(body) {
		return body, false, nil
	}
	return append([]byte(nil), out...), true, nil
}

func containsToolOutput(body []byte) bool {
	return bytes.Contains(body, []byte(`"tool_result"`)) ||
		bytes.Contains(body, []byte(`"role":"tool"`)) ||
		bytes.Contains(body, []byte(`"role": "tool"`))
}
