package compressionplugins

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	tokenLeanRepoURL = "https://github.com/cbeyondcloud/TokenLean.git"
	// TokenLeanDefaultURL is the local URL the one-click setup starts.
	TokenLeanDefaultURL  = "http://localhost:4000"
	tokenLeanProxyPort   = "4000"
	tokenLeanSetupLimit  = 20 * time.Minute
	tokenLeanLogMaxBytes = 64 << 10
)

var tokenLeanSetup = struct {
	mu      sync.Mutex
	running bool
	lastErr string
}{}

// TokenLeanSetupState is the local installer/process state shown next to the
// external TokenLean health probe.
type TokenLeanSetupState struct {
	Installed       bool   `json:"installed"`
	Installing      bool   `json:"installing"`
	SetupError      string `json:"setupError,omitempty"`
	APIKey          string `json:"apiKey,omitempty"`
	DockerAvailable bool   `json:"dockerAvailable"`
	Log             string `json:"log,omitempty"`
}

func tokenLeanRepoDir() string {
	return pluginDir("tokenlean")
}

func tokenLeanLiteDir() string {
	return filepath.Join(tokenLeanRepoDir(), "deploy", "lite", "local")
}

func tokenLeanEnvPath() string {
	return filepath.Join(tokenLeanLiteDir(), ".env.lite")
}

func tokenLeanSetupLogPath() string {
	return filepath.Join(filepath.Dir(tokenLeanRepoDir()), "tokenlean-setup.log")
}

func tokenLeanBinDir() string {
	return filepath.Join(filepath.Dir(tokenLeanRepoDir()), "tokenlean-bin")
}

// StartTokenLeanSetup installs Docker when missing, clones TokenLean and runs
// the LITE stack in the background. It is idempotent while a setup is active.
func StartTokenLeanSetup() error {
	s := &tokenLeanSetup
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	s.lastErr = ""
	s.mu.Unlock()

	go func() {
		err := runTokenLeanSetup()
		s.mu.Lock()
		s.lastErr = ""
		if err != nil {
			s.lastErr = err.Error()
		}
		s.running = false
		s.mu.Unlock()
	}()
	return nil
}

// StopTokenLean stops the local TokenLean LITE compose stack. Data volumes stay.
func StopTokenLean(ctx context.Context) error {
	s := &tokenLeanSetup
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("TokenLean is currently being set up")
	}
	s.mu.Unlock()
	if _, err := os.Stat(tokenLeanEnvPath()); err != nil {
		return nil
	}
	logFile, err := os.OpenFile(tokenLeanSetupLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("tokenlean stop: open log: %w", err)
	}
	defer logFile.Close()
	dockerBin, wrapperDir, err := ensureDockerEngine(ctx, logFile)
	if err != nil {
		return err
	}
	return runTokenLeanScript(ctx, "down.sh", wrapperDir, dockerBin, logFile)
}

// GetTokenLeanSetupState reports the installer status, log tail and API key.
func GetTokenLeanSetupState() TokenLeanSetupState {
	s := &tokenLeanSetup
	s.mu.Lock()
	running := s.running
	lastErr := s.lastErr
	s.mu.Unlock()

	_, envErr := os.Stat(tokenLeanEnvPath())
	_, dockerErr := findDockerBinary()
	state := TokenLeanSetupState{
		Installed:       envErr == nil,
		Installing:      running,
		SetupError:      lastErr,
		DockerAvailable: dockerErr == nil,
	}
	if state.Installed {
		state.APIKey = readTokenLeanEnvValue("TOKENLEAN_API_KEY")
	}
	state.Log = tailTextFile(tokenLeanSetupLogPath(), tokenLeanLogMaxBytes, 60)
	return state
}

func runTokenLeanSetup() error {
	if err := os.MkdirAll(tokenLeanRepoDir(), 0o755); err != nil {
		return fmt.Errorf("tokenlean setup: create dir: %w", err)
	}
	logFile, err := os.OpenFile(tokenLeanSetupLogPath(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("tokenlean setup: open log: %w", err)
	}
	defer logFile.Close()
	fmt.Fprintf(logFile, "[%s] starting TokenLean LITE setup\n", time.Now().Format(time.RFC3339))

	ctx, cancel := context.WithTimeout(context.Background(), tokenLeanSetupLimit)
	defer cancel()

	if err := ensureTokenLeanRepo(ctx, logFile); err != nil {
		fmt.Fprintf(logFile, "ERROR: %v\n", err)
		return err
	}
	dockerBin, wrapperDir, err := ensureDockerEngine(ctx, logFile)
	if err != nil {
		fmt.Fprintf(logFile, "ERROR: %v\n", err)
		return err
	}
	if err := ensureTokenLeanEnvPort(); err != nil {
		fmt.Fprintf(logFile, "ERROR: %v\n", err)
		return err
	}
	if err := runTokenLeanScript(ctx, "up.sh", wrapperDir, dockerBin, logFile); err != nil {
		fmt.Fprintf(logFile, "ERROR: %v\n", err)
		return err
	}
	fmt.Fprintf(logFile, "[%s] TokenLean LITE setup finished\n", time.Now().Format(time.RFC3339))
	return nil
}

func ensureTokenLeanRepo(ctx context.Context, log io.Writer) error {
	repoDir := tokenLeanRepoDir()
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err == nil {
		fmt.Fprintln(log, "== TokenLean checkout already present")
		return nil
	}
	if entries, err := os.ReadDir(repoDir); err == nil && len(entries) > 0 {
		return fmt.Errorf("tokenlean: %s exists but is not a TokenLean checkout", repoDir)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("tokenlean: git is required to install TokenLean")
	}
	fmt.Fprintln(log, "== cloning TokenLean")
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", tokenLeanRepoURL, repoDir)
	cmd.Env = minimalToolEnv("")
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(repoDir)
		return fmt.Errorf("tokenlean: git clone failed: %w", err)
	}
	return nil
}

func findDockerBinary() (string, error) {
	if p, err := exec.LookPath("docker"); err == nil {
		return p, nil
	}
	for _, candidate := range []string{"/usr/bin/docker", "/usr/local/bin/docker", "/usr/sbin/docker"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", exec.ErrNotFound
}

// ensureTokenLeanEnvPort creates .env.lite from the template when missing and
// pins the listener to 127.0.0.1:4000. Compose reads this file inside the
// privileged docker wrapper, so shell env overrides do not survive sudo.
func ensureTokenLeanEnvPort() error {
	liteDir := tokenLeanLiteDir()
	envPath := tokenLeanEnvPath()
	if _, err := os.Stat(envPath); os.IsNotExist(err) {
		raw, readErr := os.ReadFile(filepath.Join(liteDir, ".env.lite.template"))
		if readErr != nil {
			return fmt.Errorf("tokenlean: read LITE env template: %w", readErr)
		}
		if writeErr := os.WriteFile(envPath, raw, 0o600); writeErr != nil {
			return fmt.Errorf("tokenlean: write LITE env: %w", writeErr)
		}
	}
	raw, err := os.ReadFile(envPath)
	if err != nil {
		return fmt.Errorf("tokenlean: read LITE env: %w", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	seenPort, seenBind := false, false
	for i, line := range lines {
		if strings.HasPrefix(line, "LITE_PROXY_PORT=") {
			lines[i] = "LITE_PROXY_PORT=" + tokenLeanProxyPort
			seenPort = true
		} else if strings.HasPrefix(line, "LITE_BIND=") {
			lines[i] = "LITE_BIND=127.0.0.1"
			seenBind = true
		}
	}
	if !seenPort {
		lines = append(lines, "LITE_PROXY_PORT="+tokenLeanProxyPort)
	}
	if !seenBind {
		lines = append(lines, "LITE_BIND=127.0.0.1")
	}
	if err := os.WriteFile(envPath, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return fmt.Errorf("tokenlean: update LITE env: %w", err)
	}
	return nil
}

func ensureDockerEngine(ctx context.Context, log io.Writer) (string, string, error) {
	dockerBin, err := findDockerBinary()
	if err != nil {
		if err := installDocker(ctx, log); err != nil {
			return "", "", err
		}
		dockerBin, err = findDockerBinary()
		if err != nil {
			return "", "", fmt.Errorf("docker: installed but binary not found in PATH")
		}
	}
	if err := startDockerDaemon(ctx, dockerBin, log); err != nil {
		return "", "", err
	}
	if dockerWorks(ctx, dockerBin, false) {
		return dockerBin, "", nil
	}
	if dockerWorks(ctx, dockerBin, true) {
		wrapperDir := tokenLeanBinDir()
		if err := os.MkdirAll(wrapperDir, 0o755); err != nil {
			return "", "", fmt.Errorf("docker: create wrapper dir: %w", err)
		}
		script := "#!/bin/sh\nexec sudo -n " + shellQuote(dockerBin) + ` "$@"` + "\n"
		wrapper := filepath.Join(wrapperDir, "docker")
		if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
			return "", "", fmt.Errorf("docker: write wrapper: %w", err)
		}
		return dockerBin, wrapperDir, nil
	}
	return "", "", fmt.Errorf("docker: daemon is not accessible (install Docker or grant the gateway user docker access)")
}

func installDocker(ctx context.Context, log io.Writer) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("docker: not installed; install Docker Engine/Desktop manually")
	}
	if _, err := exec.LookPath("apt-get"); err != nil {
		return fmt.Errorf("docker: not installed and apt-get is unavailable; install Docker Compose v2 first")
	}
	fmt.Fprintln(log, "== installing Docker (apt-get)")
	if err := configureDockerDataRoot(ctx, log); err != nil {
		fmt.Fprintf(log, "warning: docker data-root setup: %v\n", err)
	}
	if err := runPrivileged(ctx, log, "apt-get", "update"); err != nil {
		return fmt.Errorf("docker: apt-get update failed: %w", err)
	}
	if err := runPrivileged(ctx, log, "apt-get", "install", "-y", "docker.io", "docker-compose"); err != nil {
		return fmt.Errorf("docker: apt-get install failed: %w", err)
	}
	// Debian 13 splits the CLI into docker-cli; Ubuntu ships it inside docker.io.
	if _, err := findDockerBinary(); err != nil {
		_ = runPrivileged(ctx, log, "apt-get", "install", "-y", "docker-cli")
	}
	return nil
}

// configureDockerDataRoot keeps the Docker images on /data when the root disk
// is the small partition, so a TokenLean image build does not fill /.
func configureDockerDataRoot(ctx context.Context, log io.Writer) error {
	if _, err := os.Stat("/data"); err != nil {
		return nil
	}
	if _, err := os.Stat("/etc/docker/daemon.json"); err == nil {
		return nil
	}
	fmt.Fprintln(log, "== configuring Docker data-root /data/docker")
	return runPrivileged(ctx, log, "sh", "-c",
		`mkdir -p /etc/docker /data/docker && printf '{"data-root":"/data/docker"}\n' > /etc/docker/daemon.json`)
}

func startDockerDaemon(ctx context.Context, dockerBin string, log io.Writer) error {
	if dockerWorks(ctx, dockerBin, false) || dockerWorks(ctx, dockerBin, true) {
		return nil
	}
	unit := "docker"
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("systemctl"); err == nil {
			fmt.Fprintln(log, "== starting Docker service (systemctl)")
			if err := runPrivileged(ctx, log, "systemctl", "enable", "--now", unit); err != nil {
				fmt.Fprintf(log, "warning: systemctl enable --now docker: %v\n", err)
			}
		} else if _, err := exec.LookPath("service"); err == nil {
			fmt.Fprintln(log, "== starting Docker service (service)")
			if err := runPrivileged(ctx, log, "service", unit, "start"); err != nil {
				fmt.Fprintf(log, "warning: service docker start: %v\n", err)
			}
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if dockerWorks(ctx, dockerBin, false) || dockerWorks(ctx, dockerBin, true) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("docker: wait for daemon: %w", ctx.Err())
		case <-time.After(time.Second):
		}
	}
	return fmt.Errorf("docker: daemon did not become ready")
}

func dockerWorks(ctx context.Context, dockerBin string, useSudo bool) bool {
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if useSudo {
		if _, err := exec.LookPath("sudo"); err != nil {
			return false
		}
		cmd = exec.CommandContext(runCtx, "sudo", "-n", dockerBin, "info")
	} else {
		cmd = exec.CommandContext(runCtx, dockerBin, "info")
	}
	cmd.Env = minimalToolEnv("")
	return cmd.Run() == nil
}

func runPrivileged(ctx context.Context, log io.Writer, name string, args ...string) error {
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.CommandContext(ctx, name, args...)
	} else {
		sudoArgs := append([]string{"-n", name}, args...)
		cmd = exec.CommandContext(ctx, "sudo", sudoArgs...)
	}
	cmd.Env = minimalToolEnv("")
	cmd.Stdout = log
	cmd.Stderr = log
	return cmd.Run()
}

func runTokenLeanScript(ctx context.Context, script, wrapperDir, dockerBin string, log io.Writer) error {
	if _, err := os.Stat(filepath.Join(tokenLeanLiteDir(), script)); err != nil {
		return fmt.Errorf("tokenlean: %s not found: %w", script, err)
	}
	fmt.Fprintf(log, "== running deploy/lite/local/%s\n", script)
	cmd := exec.CommandContext(ctx, "bash", "./"+script)
	cmd.Dir = tokenLeanLiteDir()
	pathDir := wrapperDir
	if pathDir == "" {
		pathDir = filepath.Dir(dockerBin)
	}
	env := minimalToolEnv(pathDir)
	env = append(env,
		"CONTAINER_ENGINE=docker",
		"LITE_BIND=127.0.0.1",
		"LITE_PROXY_PORT="+tokenLeanProxyPort,
		"LITE_TENANT_ID=LITE-LOC-01",
	)
	cmd.Env = env
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tokenlean: %s failed: %w", script, err)
	}
	return nil
}

func minimalToolEnv(extraPath string) []string {
	pathParts := []string{}
	if extraPath != "" {
		pathParts = append(pathParts, extraPath)
	}
	pathParts = append(pathParts, "/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin")
	home, _ := os.UserHomeDir()
	return []string{
		"PATH=" + strings.Join(pathParts, string(os.PathListSeparator)),
		"HOME=" + home,
		"LANG=C.UTF-8",
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func readTokenLeanEnvValue(key string) string {
	raw, err := os.ReadFile(tokenLeanEnvPath())
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func tailTextFile(path string, maxBytes int64, maxLines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > maxBytes {
		_, _ = f.Seek(-maxBytes, io.SeekEnd)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(data), "\x00", ""), "\n"), "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}
