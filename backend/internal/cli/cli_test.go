package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tsdlamongan/whcms/backend/internal/platform/config"
)

// realRunCmd and realCommandExists are the production implementations, for the
// one test that covers them with a harmless command.
var (
	realRunCmd        = runCmd
	realCommandExists = commandExists
)

// TestMain cuts the package off from the host: no test can run a command,
// reach GitHub, or touch a real installation, even when it forgets to call
// newHost.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "whcms-cli-test-*")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", dir)
	os.Setenv("WHCMS_HOME", filepath.Join(dir, "whcms"))
	os.Unsetenv("WHCMS_ADMIN_PASSWORD")
	systemdUnitDir = filepath.Join(dir, "units")
	cliLink = filepath.Join(dir, "whcms-link")
	githubAPI = "http://127.0.0.1:1"
	commandExists = func(string) bool { return false }
	runCmd = func(_ io.Reader, _ io.Writer, name string, args ...string) error {
		return fmt.Errorf("test ran an unstubbed command: %s %v", name, args)
	}
	readyPoll = time.Millisecond

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func set[T any](t *testing.T, target *T, value T) {
	t.Helper()
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}

// host is a fake server: it records commands and answers them from rules.
type host struct {
	t       *testing.T
	dir     string            // WHCMS_HOME
	ran     []string          // every command line, in order
	fail    map[string]error  // substring of a command line -> error
	out     map[string]string // substring of a command line -> stdout
	stdin   map[string]string // command line -> what it read
	files   map[string]string // stored files, "key" -> "content-type|content"
	api     *httptest.Server
	ready   bool
	admin   int // HTTP status of POST /install/admin
	adminIn string
}

func newHost(t *testing.T) *host {
	h := &host{
		t: t, dir: filepath.Join(t.TempDir(), "whcms"), ready: true, admin: http.StatusCreated,
		fail: map[string]error{}, out: map[string]string{}, stdin: map[string]string{}, files: map[string]string{},
	}
	t.Setenv("WHCMS_HOME", h.dir)
	root := t.TempDir()
	set(t, &systemdUnitDir, root)
	set(t, &cliLink, filepath.Join(root, "whcms"))
	set(t, &isRoot, func() bool { return true })
	set(t, &commandExists, func(string) bool { return true })
	set(t, &runCmd, h.runCmd)
	set(t, &openStore, func(context.Context, map[string]string) (fileStore, error) { return h, nil })

	h.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/readyz" && h.ready:
		case r.URL.Path == "/api/v1/install/admin":
			body, _ := io.ReadAll(r.Body)
			h.adminIn = r.Header.Get("X-Install-Code") + " " + string(body)
			w.WriteHeader(h.admin)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(h.api.Close)
	return h
}

func (h *host) runCmd(stdin io.Reader, stdout io.Writer, name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	h.ran = append(h.ran, line)
	if stdin != nil {
		b, err := io.ReadAll(stdin)
		require.NoError(h.t, err)
		h.stdin[line] = string(b)
	}
	for part, err := range h.fail {
		if strings.Contains(line, part) {
			return err
		}
	}
	for part, out := range h.out {
		if strings.Contains(line, part) {
			_, _ = io.WriteString(stdout, out)
		}
	}
	return nil
}

func (h *host) Walk(_ context.Context, fn func(key, contentType string, size int64, r io.Reader) error) error {
	for key, value := range h.files {
		contentType, content, _ := strings.Cut(value, "|")
		if err := fn(key, contentType, int64(len(content)), strings.NewReader(content)); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) Put(_ context.Context, key string, r io.Reader, size int64, contentType string) error {
	b, err := io.ReadAll(r)
	if err == nil && int64(len(b)) != size {
		err = errors.New("wrong size")
	}
	h.files[key] = contentType + "|" + string(b)
	return err
}

func (h *host) port() string { return h.api.URL[strings.LastIndex(h.api.URL, ":")+1:] }

// installed puts a finished installation on the host.
func (h *host) installed() {
	h.t.Helper()
	require.NoError(h.t, config.WriteEnvFile(envPath(h.dir), map[string]string{
		"APP_PORT": h.port(), "APP_ENCRYPTION_KEY": "current-key", "INSTALL_CODE": "code",
		"DATABASE_URL": "postgres://current", "REDIS_PASSWORD": "current-redis", "ADMIN_ALERT_EMAIL": "ops@example.com",
	}))
	h.writeBinaries(filepath.Join(h.dir, "bin"), "old")
}

func (h *host) writeBinaries(dir, content string) {
	h.t.Helper()
	require.NoError(h.t, os.MkdirAll(dir, 0o755))
	for _, name := range binaries {
		require.NoError(h.t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755))
	}
}

func (h *host) binary(name string) string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.dir, "bin", name))
	require.NoError(h.t, err)
	return string(b)
}

func (h *host) env() map[string]string {
	h.t.Helper()
	env, err := config.ReadEnvFile(envPath(h.dir))
	require.NoError(h.t, err)
	return env
}

// index returns the position of the first command containing part, or -1.
func (h *host) index(part string) int {
	for i, line := range h.ran {
		if strings.Contains(line, part) {
			return i
		}
	}
	return -1
}

func withStdin(t *testing.T, input string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	require.NoError(t, os.WriteFile(path, []byte(input), 0o600))
	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	set(t, &os.Stdin, f)
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	require.NoError(t, err)
	defer f.Close()
	old := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = old }()
	fn()
	b, err := os.ReadFile(f.Name())
	require.NoError(t, err)
	return string(b)
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}))
		_, err := io.WriteString(tw, content)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
	return buf.Bytes()
}

func releaseFiles(content string) map[string]string {
	return map[string]string{"whcms": content, "whcms-api": content, "whcms-worker": content}
}

// serveRelease publishes v9.9.9 on a fake GitHub. sum overrides the checksum.
func serveRelease(t *testing.T, archive []byte, sum string) {
	t.Helper()
	asset := fmt.Sprintf("whcms-linux-%s.tar.gz", runtime.GOARCH)
	if sum == "" {
		digest := sha256.Sum256(archive)
		sum = hex.EncodeToString(digest[:])
	}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	release := func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{TagName: "v9.9.9", Assets: []releaseAsset{
			{Name: asset, BrowserDownloadURL: server.URL + "/asset"},
			{Name: "checksums.txt", BrowserDownloadURL: server.URL + "/sums"},
		}})
	}
	mux.HandleFunc("/latest", release)
	mux.HandleFunc("/tags/v9.9.9", release)
	mux.HandleFunc("/asset", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, "%s  %s\n", sum, asset) })
	set(t, &githubAPI, server.URL)
}

// --- cli.go ------------------------------------------------------------------

func TestRunWithoutHost(t *testing.T) {
	for _, args := range [][]string{
		{"whcms"}, {"whcms", "help"}, {"whcms", "--help"}, {"whcms", "version"}, {"whcms", "-v"},
		{"whcms", "uninstall", "--help"},
	} {
		assert.NoError(t, Run(args), "%v", args)
	}
	assert.ErrorContains(t, Run([]string{"whcms", "nope"}), "unknown command")
	for _, cmd := range []string{"install", "update", "status", "logs", "backup", "restore", "reset-admin", "uninstall"} {
		assert.Error(t, Run([]string{"whcms", cmd, "--no-such-flag"}), "%s must reject unknown flags", cmd)
	}
}

func TestCommandsNeedRootAndAnInstallation(t *testing.T) {
	h := newHost(t)
	commands := [][]string{{"status"}, {"backup"}, {"restore", "--input", "x"}, {"reset-admin"}, {"uninstall", "--force"}}
	for _, args := range commands {
		assert.ErrorContains(t, dispatch(append([]string{"whcms"}, args...)), "no WHCMS installation", "%v", args)
	}
	set(t, &isRoot, func() bool { return false })
	for _, args := range commands {
		assert.ErrorContains(t, dispatch(append([]string{"whcms"}, args...)), "root", "%v", args)
	}
	assert.Empty(t, h.ran)
}

func TestGetInstallDir(t *testing.T) {
	t.Setenv("WHCMS_HOME", "")
	assert.True(t, strings.HasSuffix(getInstallDir(), ".whcms"))
	t.Setenv("HOME", "")
	assert.Equal(t, "/root/.whcms", getInstallDir())
	t.Setenv("WHCMS_HOME", "/opt/whcms")
	assert.Equal(t, "/opt/whcms", getInstallDir())
}

func TestRealCommandRunner(t *testing.T) {
	var out bytes.Buffer
	require.True(t, realCommandExists("go"))
	require.False(t, realCommandExists("no-such-command-xyz"))
	require.NoError(t, realRunCmd(nil, &out, "go", "env", "GOOS"))
	assert.Equal(t, runtime.GOOS, strings.TrimSpace(out.String()))
	assert.ErrorContains(t, realRunCmd(nil, io.Discard, "no-such-command-xyz", "arg"), "no-such-command-xyz arg")
}

// --- install.go --------------------------------------------------------------

func linuxOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the installer only supports Linux")
	}
}

// unpacked fakes an unpacked release and "runs" the whcms binary in it.
func (h *host) unpacked() {
	h.t.Helper()
	dir := h.t.TempDir()
	h.writeBinaries(dir, "release")
	set(h.t, &executable, func() (string, error) { return filepath.Join(dir, "whcms"), nil })
}

func TestInstallFresh(t *testing.T) {
	linuxOnly(t)
	h := newHost(t)
	h.unpacked()
	withStdin(t, "billing.example.com\nops@example.com\nlong enough\n\n")
	require.NoError(t, cmdInstall([]string{"--port", h.port()}))

	env := h.env()
	key, err := base64.StdEncoding.DecodeString(env["APP_ENCRYPTION_KEY"])
	require.NoError(t, err)
	assert.Len(t, key, 32)
	assert.Contains(t, env["DATABASE_URL"], ":"+env["POSTGRES_PASSWORD"]+"@")
	_, err = config.LoadFrom(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	require.NoError(t, err, "the API must accept the generated configuration")

	info, err := os.Stat(envPath(h.dir))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	compose, err := os.ReadFile(filepath.Join(h.dir, "config", "docker-compose.yml"))
	require.NoError(t, err)
	for _, name := range []string{"POSTGRES_PASSWORD", "REDIS_PASSWORD", "RUSTFS_SECRET_KEY"} {
		assert.NotContains(t, string(compose), env[name])
		assert.Contains(t, string(compose), "${"+name+":?}")
	}

	unit, err := os.ReadFile(filepath.Join(systemdUnitDir, "whcms-worker.service"))
	require.NoError(t, err)
	assert.Contains(t, string(unit), "ExecStart="+filepath.Join(h.dir, "bin", "whcms-worker"))
	assert.Contains(t, string(unit), "docker.service whcms-api.service")
	target, err := os.Readlink(cliLink)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(h.dir, "bin", "whcms"), target)
	assert.Equal(t, "release", h.binary("whcms-api"))

	assert.Equal(t, env["INSTALL_CODE"]+` {"email":"ops@example.com","password":"long enough"}`, h.adminIn)
	assert.Less(t, h.index("up -d --wait"), h.index("restart whcms-api"))
	assert.Less(t, h.index("restart whcms-api"), h.index("restart whcms-worker"))
	assert.Equal(t, -1, h.index("get.docker.com"))
}

func TestInstallAgainKeepsSecrets(t *testing.T) {
	linuxOnly(t)
	h := newHost(t)
	h.installed()
	h.unpacked()
	h.admin = http.StatusConflict
	before, err := os.ReadFile(envPath(h.dir))
	require.NoError(t, err)

	t.Setenv("WHCMS_ADMIN_PASSWORD", "long enough")
	require.NoError(t, cmdInstall([]string{"--non-interactive", "--domain", "other.example.com", "--port", "1234"}))
	after, err := os.ReadFile(envPath(h.dir))
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
	assert.Equal(t, "release", h.binary("whcms-api"))
	assert.Contains(t, h.adminIn, "ops@example.com")
}

func TestInstallRefusesNewSecretsForAnOldDatabase(t *testing.T) {
	h := newHost(t)
	h.out["volume ls"] = "whcms-infra_pgdata\n"
	require.ErrorContains(t, writeConfig(installConfig{InstallDir: h.dir, Port: 8080}), "whcms-infra_pgdata")
	assert.NoFileExists(t, envPath(h.dir))

	h.fail["volume ls"] = errors.New("docker is down")
	assert.ErrorContains(t, writeConfig(installConfig{InstallDir: h.dir}), "docker is down")
}

func TestInstallStopsEarly(t *testing.T) {
	linuxOnly(t)
	h := newHost(t)
	h.unpacked()

	withStdin(t, "d.example\nops@example.com\nlong enough\nn\n")
	require.NoError(t, cmdInstall(nil), "answering no is not an error")
	assert.NoDirExists(t, h.dir)
	withStdin(t, "d.example\nops@example.com\nshort\n")
	assert.ErrorContains(t, cmdInstall(nil), "8 to 72")
	assert.ErrorContains(t, cmdInstall([]string{"--non-interactive"}), "--domain")
	assert.Empty(t, h.ran)

	h.fail["compose version"] = errors.New("unknown command")
	args := []string{"--non-interactive", "--domain", "d.example", "--email", "ops@example.com"}
	assert.ErrorContains(t, cmdInstall(args), "docker-compose-plugin")

	set(t, &commandExists, func(name string) bool { return name != "systemctl" })
	assert.ErrorContains(t, cmdInstall(args), "systemd")
	set(t, &isRoot, func() bool { return false })
	assert.ErrorContains(t, cmdInstall(args), "root")
}

func TestValidateInstallConfig(t *testing.T) {
	valid := installConfig{Domain: "billing.example.com", Email: "a@b.com", Port: 8080}
	require.NoError(t, validateInstallConfig(valid))
	for want, change := range map[string]func(*installConfig){
		"--domain": func(c *installConfig) { c.Domain = "x\nAPP_ENV=development" },
		"--email":  func(c *installConfig) { c.Email = "Ops <a@b.com>" },
		"--port":   func(c *installConfig) { c.Port = 70000 },
		"password": func(c *installConfig) { c.Password = "short" },
	} {
		cfg := valid
		change(&cfg)
		assert.ErrorContains(t, validateInstallConfig(cfg), want)
	}
}

func TestInstallDocker(t *testing.T) {
	h := newHost(t)
	set(t, &commandExists, func(string) bool { return false })
	assert.ErrorContains(t, installDocker(installConfig{SkipDeps: true}), "not installed")
	assert.Empty(t, h.ran)

	require.NoError(t, installDocker(installConfig{}))
	assert.NotEqual(t, -1, h.index("get.docker.com"))
	assert.NotEqual(t, -1, h.index("enable --now docker"))

	h.fail["enable --now docker"] = errors.New("no unit")
	assert.ErrorContains(t, installDocker(installConfig{}), "no unit")
	h.fail["get.docker.com"] = errors.New("unsupported distribution")
	assert.ErrorContains(t, installDocker(installConfig{}), "unsupported distribution")
}

func TestInstallBinariesDownloadsWhenNotUnpacked(t *testing.T) {
	h := newHost(t)
	exe := filepath.Join(t.TempDir(), "whcms")
	require.NoError(t, os.WriteFile(exe, nil, 0o755))
	set(t, &executable, func() (string, error) { return exe, nil })
	assert.ErrorContains(t, installBinaries(installConfig{InstallDir: h.dir}), "look up release")

	serveRelease(t, tarGz(t, releaseFiles("downloaded")), "")
	require.NoError(t, installBinaries(installConfig{InstallDir: h.dir}))
	assert.Equal(t, "downloaded", h.binary("whcms-worker"))

	// Started from the install directory itself: nothing to copy.
	set(t, &executable, func() (string, error) { return cliLink, nil })
	require.NoError(t, installBinaries(installConfig{InstallDir: h.dir}))
	assert.Equal(t, "downloaded", h.binary("whcms-worker"))

	set(t, &executable, func() (string, error) { return "", errors.New("no path") })
	assert.ErrorContains(t, installBinaries(installConfig{InstallDir: h.dir}), "no path")
}

func TestInstallSystemdServicesErrors(t *testing.T) {
	h := newHost(t)
	h.fail["daemon-reload"] = errors.New("no bus")
	assert.ErrorContains(t, installSystemdServices(installConfig{InstallDir: h.dir}), "no bus")
	set(t, &systemdUnitDir, filepath.Join(h.dir, "missing"))
	assert.Error(t, installSystemdServices(installConfig{InstallDir: h.dir}))
}

func TestStartServices(t *testing.T) {
	h := newHost(t)
	assert.Error(t, startServices(h.dir), "no configuration")
	h.installed()
	require.NoError(t, startServices(h.dir))

	h.ran, h.ready = nil, false
	h.out["NRestarts"] = "3"
	assert.ErrorContains(t, startServices(h.dir), "keeps crashing")
	assert.Equal(t, -1, h.index("restart whcms-worker"))

	h.out["NRestarts"] = "0"
	set(t, &readyTimeout, 20*time.Millisecond)
	assert.ErrorContains(t, startServices(h.dir), "not ready after")

	h.fail["restart whcms-api"] = errors.New("unit missing")
	assert.ErrorContains(t, startServices(h.dir), "unit missing")
	h.fail["reset-failed whcms-api"] = errors.New("no bus")
	assert.ErrorContains(t, startServices(h.dir), "no bus")
}

func TestCreateAdmin(t *testing.T) {
	h := newHost(t)
	cfg := installConfig{InstallDir: h.dir, Password: "long enough"}
	assert.Error(t, createAdmin(cfg), "no configuration")
	h.installed()

	require.NoError(t, createAdmin(installConfig{InstallDir: h.dir}))
	assert.Empty(t, h.adminIn, "without a password nothing is sent")
	h.admin = http.StatusForbidden
	assert.ErrorContains(t, createAdmin(cfg), "HTTP 403")
	h.api.Close()
	assert.Error(t, createAdmin(cfg))
}

// --- update.go ---------------------------------------------------------------

func TestUpdate(t *testing.T) {
	h := newHost(t)
	h.installed()
	h.out["pg_dump"] = "-- dump"
	files := releaseFiles("new")
	files["../evil"], files["README"] = "x", "x"
	serveRelease(t, tarGz(t, files), "")

	require.NoError(t, cmdUpdate([]string{"--check"}))
	assert.Empty(t, h.ran)
	require.NoError(t, cmdUpdate(nil))

	for _, name := range binaries {
		assert.Equal(t, "new", h.binary(name))
	}
	entries, err := os.ReadDir(filepath.Join(h.dir, "bin"))
	require.NoError(t, err)
	assert.Len(t, entries, 2*len(binaries), "only the known binaries and their .prev copies")
	assert.NoFileExists(t, filepath.Join(h.dir, "evil"))
	backups, err := filepath.Glob(filepath.Join(h.dir, "backups", "*.tar.gz"))
	require.NoError(t, err)
	assert.Len(t, backups, 1)
	assert.Equal(t, -1, h.index("migrate"), "the API migrates on start")
	assert.Less(t, h.index("systemctl stop"), h.index("pg_dump"))
	assert.Less(t, h.index("pg_dump"), h.index("restart whcms-api"))

	set(t, &Version, "9.9.9")
	h.ran = nil
	require.NoError(t, cmdUpdate([]string{"--version", "9.9.9"}))
	assert.Empty(t, h.ran, "already on this version")
}

func TestUpdateRejectsBadReleases(t *testing.T) {
	h := newHost(t)
	h.installed()
	assert.ErrorContains(t, cmdUpdate(nil), "look up release")

	serveRelease(t, tarGz(t, releaseFiles("evil")), strings.Repeat("0", 64))
	assert.ErrorContains(t, cmdUpdate(nil), "checksum mismatch")
	serveRelease(t, []byte("not gzip"), "")
	assert.Error(t, cmdUpdate(nil))
	serveRelease(t, tarGz(t, map[string]string{"whcms-api": "new"}), "")
	assert.ErrorContains(t, cmdUpdate(nil), "incomplete release")
	assert.ErrorContains(t, cmdUpdate([]string{"--version", "1.2.3"}), "HTTP 404")

	assert.Empty(t, h.ran, "nothing is stopped for a bad release")
	assert.Equal(t, "old", h.binary("whcms-api"))

	assert.ErrorContains(t, downloadRelease(&githubRelease{TagName: "v1"}, h.dir), "has no whcms-linux")
}

func TestUpdateRollsBack(t *testing.T) {
	h := newHost(t)
	h.installed()
	serveRelease(t, tarGz(t, releaseFiles("new")), "")

	h.fail["pg_dump"] = errors.New("disk full")
	assert.ErrorContains(t, cmdUpdate(nil), "nothing was updated")
	assert.Equal(t, "old", h.binary("whcms-api"))
	assert.NotEqual(t, -1, h.index("restart whcms-worker"), "the old version is started again")
	delete(h.fail, "pg_dump")

	h.fail["systemctl stop"] = errors.New("timeout")
	assert.ErrorContains(t, cmdUpdate(nil), "timeout")
	delete(h.fail, "systemctl stop")

	// The new API never becomes ready, the old one does.
	h.ready = false
	h.out["NRestarts"] = "3"
	polls := 0
	set(t, &runCmd, func(in io.Reader, out io.Writer, name string, args ...string) error {
		line := strings.Join(args, " ")
		if line == "reset-failed whcms-api" {
			h.out["NRestarts"] = "0"
		}
		err := h.runCmd(in, out, name, args...)
		if strings.Contains(line, "NRestarts") {
			// Like systemd: the count grows, and only reset-failed clears it.
			// The old version needs a few polls to come up.
			if polls++; h.binary("whcms-api") == "old" {
				h.ready = polls > 3
			} else {
				h.out["NRestarts"], polls = "3", 0
			}
		}
		return err
	})
	assert.ErrorContains(t, cmdUpdate(nil), "previous version is running again")
	assert.Equal(t, "old", h.binary("whcms-api"))

	// Neither version starts: point at the backup.
	set(t, &runCmd, h.runCmd)
	h.ready = false
	h.out["NRestarts"] = "3"
	err := cmdUpdate(nil)
	assert.ErrorContains(t, err, "whcms restore --input "+h.dir)
	assert.Equal(t, "old", h.binary("whcms-api"))
}

func TestSwapBinariesUndoesAPartialSwap(t *testing.T) {
	h := newHost(t)
	h.installed()
	binDir := filepath.Join(h.dir, "bin")
	for _, name := range binaries { // left behind by an earlier update
		require.NoError(t, os.WriteFile(filepath.Join(binDir, name+".prev"), []byte("older"), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "whcms.new"), []byte("new"), 0o755))
	require.Error(t, swapBinaries(binDir), "whcms-api was not staged")
	for _, name := range binaries {
		assert.Equal(t, "old", h.binary(name))
	}
}

func TestVerifyHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a")
	require.NoError(t, os.WriteFile(path, []byte("data"), 0o600))
	digest := sha256.Sum256([]byte("data"))
	sum := hex.EncodeToString(digest[:])
	assert.NoError(t, verifyHash(sum+" *a.tar.gz\n", "a.tar.gz", path))
	assert.ErrorContains(t, verifyHash(sum+"  xa.tar.gz\n", "a.tar.gz", path), "not found")
	assert.Error(t, verifyHash(sum+"  a.tar.gz\n", "a.tar.gz", path+"-missing"))
}

func TestStageDirNeedsEveryBinary(t *testing.T) {
	assert.Error(t, stageDir(t.TempDir(), t.TempDir()))
}

// --- backup.go ---------------------------------------------------------------

func TestBackupAndRestore(t *testing.T) {
	h := newHost(t)
	h.installed()
	h.out["pg_dump"] = "-- dump"
	h.files["tickets/1/a b.pdf"] = "application/pdf|pdf content"
	h.files["plain"] = "|x"
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	require.NoError(t, cmdBackup([]string{"--output", path}))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	leftovers, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, leftovers, 1)

	// Restore on a "new server": other secrets, no files.
	require.NoError(t, config.WriteEnvFile(envPath(h.dir), map[string]string{
		"APP_ENCRYPTION_KEY": "new-key", "DATABASE_URL": "postgres://new", "REDIS_PASSWORD": "new-redis",
	}))
	h.files, h.ran = map[string]string{}, nil

	withStdin(t, "n\n")
	require.NoError(t, cmdRestore([]string{"--input", path}))
	assert.Empty(t, h.ran)

	withStdin(t, "y\n")
	require.NoError(t, cmdRestore([]string{"--input", path}))
	env := h.env()
	assert.Equal(t, "current-key", env["APP_ENCRYPTION_KEY"], "the key that belongs to the restored data")
	assert.Equal(t, "postgres://new", env["DATABASE_URL"], "the credentials of this host's containers")
	assert.Equal(t, "new-redis", env["REDIS_PASSWORD"])
	assert.Equal(t, map[string]string{"tickets/1/a b.pdf": "application/pdf|pdf content", "plain": "|x"}, h.files)
	psql := h.ran[h.index("psql")]
	assert.Contains(t, psql, "--single-transaction")
	assert.Equal(t, "SET client_min_messages = warning;\nDROP SCHEMA public CASCADE;\nCREATE SCHEMA public;\n-- dump", h.stdin[psql])
	assert.Less(t, h.index("systemctl stop"), h.index("psql"))
	assert.Less(t, h.index("FLUSHALL"), h.index("restart whcms-api"))
}

func TestBackupFailureLeavesNoFile(t *testing.T) {
	h := newHost(t)
	h.installed()
	dir := t.TempDir()
	args := []string{"--output", filepath.Join(dir, "b.tar.gz")}

	h.fail["pg_dump"] = errors.New("no database")
	assert.ErrorContains(t, cmdBackup(args), "no database")
	delete(h.fail, "pg_dump")
	set(t, &openStore, func(context.Context, map[string]string) (fileStore, error) { return nil, errors.New("no s3") })
	assert.ErrorContains(t, cmdBackup(args), "no s3")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)

	require.NoError(t, cmdBackup([]string{"--no-storage"}))
	backups, err := filepath.Glob(filepath.Join(h.dir, "backups", "*.tar.gz"))
	require.NoError(t, err)
	assert.Len(t, backups, 1)
	assert.Error(t, cmdBackup([]string{"--output", filepath.Join(dir, "missing", "b.tar.gz")}))
}

func TestRestoreRejectsDamagedBackups(t *testing.T) {
	h := newHost(t)
	h.installed()
	good := tarGz(t, map[string]string{dumpEntry: strings.Repeat("-- dump\n", 1000), envEntry: "A=b\n"})
	path := filepath.Join(t.TempDir(), "b.tar.gz")
	assert.ErrorContains(t, cmdRestore(nil), "--input")
	assert.Error(t, cmdRestore([]string{"--input", path}))
	for name, content := range map[string][]byte{
		"not gzip":    []byte("x"),
		"truncated":   good[:len(good)-10],
		"no database": tarGz(t, map[string]string{envEntry: "A=b\n"}),
		"no config":   tarGz(t, map[string]string{dumpEntry: "--"}),
	} {
		require.NoError(t, os.WriteFile(path, content, 0o600))
		withStdin(t, "y\n")
		assert.Error(t, cmdRestore([]string{"--input", path}), name)
	}
	assert.Empty(t, h.ran)
}

func TestRestoreFailures(t *testing.T) {
	h := newHost(t)
	h.installed()
	path := filepath.Join(t.TempDir(), "b.tar.gz")
	require.NoError(t, os.WriteFile(path, tarGz(t, map[string]string{
		dumpEntry: "--", envEntry: "APP_ENCRYPTION_KEY=backup-key\n", storagePrefix + "k": "v",
	}), 0o600))
	restore := func() error {
		withStdin(t, "yes\n")
		return cmdRestore([]string{"--input", path})
	}

	h.fail["systemctl stop"] = errors.New("timeout")
	assert.ErrorContains(t, restore(), "timeout")
	delete(h.fail, "systemctl stop")

	h.fail["psql"] = errors.New("syntax error")
	assert.ErrorContains(t, restore(), "the database was not changed")
	assert.Equal(t, "current-key", h.env()["APP_ENCRYPTION_KEY"])
	assert.NotEqual(t, -1, h.index("restart whcms-api"), "WHCMS runs again on the old data")
	delete(h.fail, "psql")

	h.fail["FLUSHALL"] = errors.New("redis down")
	assert.ErrorContains(t, restore(), "redis down")
	delete(h.fail, "FLUSHALL")
	set(t, &openStore, func(context.Context, map[string]string) (fileStore, error) { return nil, errors.New("no s3") })
	assert.ErrorContains(t, restore(), "no s3")
}

// --- status.go ---------------------------------------------------------------

func TestStatus(t *testing.T) {
	h := newHost(t)
	h.installed()
	h.out["is-active whcms-api"] = "active\n"
	h.out["ActiveEnterTimestamp --value whcms-api"] = "Sat 2026-12-26 10:00:00 UTC\n"
	h.out["is-active whcms-worker"] = "failed\n"
	h.out[" ps -a"] = "postgres\trunning\tUp 2 hours (healthy)\nredis\texited\tExited (1)\n"

	out := captureStdout(t, func() { require.NoError(t, cmdStatus([]string{"--json"})) })
	var got []serviceStatus
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, []serviceStatus{
		{"whcms-api", "active", "since Sat 2026-12-26 10:00:00 UTC"},
		{"whcms-worker", "failed", ""},
		{"postgres", "running", "Up 2 hours (healthy)"},
		{"redis", "exited", "Exited (1)"},
		{"rustfs", "missing", ""},
	}, got)
	assert.Contains(t, captureStdout(t, func() { require.NoError(t, cmdStatus(nil)) }), "whcms-worker   failed")

	h.fail[" ps -a"] = errors.New("docker is down")
	assert.ErrorContains(t, cmdStatus(nil), "docker is down")
}

func TestLogs(t *testing.T) {
	h := newHost(t)
	for _, args := range [][]string{nil, {"--api"}, {"--worker", "-f"}} {
		require.NoError(t, cmdLogs(args))
	}
	assert.Equal(t, []string{
		"journalctl --no-pager -n 100 -u whcms-api -u whcms-worker",
		"journalctl --no-pager -n 100 -u whcms-api",
		"journalctl --no-pager -n 100 -u whcms-worker -f",
	}, h.ran)
}

// --- uninstall.go ------------------------------------------------------------

func TestUninstallKeepsData(t *testing.T) {
	h := newHost(t)
	h.installed()
	require.NoError(t, os.Mkdir(filepath.Join(h.dir, "backups"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(systemdUnitDir, "whcms-api.service"), nil, 0o600))

	withStdin(t, "n\n")
	require.NoError(t, cmdUninstall(nil))
	assert.Empty(t, h.ran)

	withStdin(t, "y\n")
	require.NoError(t, cmdUninstall(nil))
	assert.NoDirExists(t, filepath.Join(h.dir, "bin"))
	assert.NoFileExists(t, filepath.Join(systemdUnitDir, "whcms-api.service"))
	assert.FileExists(t, envPath(h.dir), "without its key the database is unreadable")
	assert.DirExists(t, filepath.Join(h.dir, "backups"))
	assert.NotEqual(t, -1, h.index("down"))
	assert.Equal(t, -1, h.index("--volumes"))
}

func TestUninstallPurge(t *testing.T) {
	h := newHost(t)
	h.installed()
	mine := filepath.Join(h.dir, "not-ours")
	require.NoError(t, os.WriteFile(mine, nil, 0o600))

	withStdin(t, "y\n")
	require.NoError(t, cmdUninstall([]string{"--force", "--purge-data"}))
	assert.Empty(t, h.ran, "--force does not confirm a purge")

	h.fail["down --volumes"] = errors.New("docker is down")
	withStdin(t, "delete all data\n")
	assert.ErrorContains(t, cmdUninstall([]string{"--force", "--purge-data"}), "docker is down")
	assert.FileExists(t, envPath(h.dir), "can be run again")
	delete(h.fail, "down --volumes")

	h.fail["disable"] = errors.New("unit missing")
	withStdin(t, "delete all data\n")
	require.NoError(t, cmdUninstall([]string{"--force", "--purge-data"}))
	assert.NoDirExists(t, filepath.Join(h.dir, "config"))
	assert.FileExists(t, mine)

	h.fail["daemon-reload"] = errors.New("no bus")
	h.installed()
	assert.ErrorContains(t, cmdUninstall([]string{"--force"}), "no bus")
}

// --- reset_admin.go ----------------------------------------------------------

func TestResetAdminInput(t *testing.T) {
	h := newHost(t)
	h.installed()
	withStdin(t, "ops@example.com\nshort\n")
	assert.ErrorContains(t, cmdResetAdmin(nil), "8 to 72")
	t.Setenv("WHCMS_ADMIN_PASSWORD", "long enough")
	assert.ErrorContains(t, cmdResetAdmin([]string{"--email", "ops@example.com"}), "db:", "current is not a database")
}
