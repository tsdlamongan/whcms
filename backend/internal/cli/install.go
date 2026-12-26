package cli

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/tsdlamongan/whcms/backend/internal/platform/config"
)

type installConfig struct {
	Domain         string
	Email          string
	Password       string
	NonInteractive bool
	SkipDeps       bool
	Port           int
	InstallDir     string
}

func cmdInstall(args []string) error {
	cfg, err := parseInstallFlags(args)
	if err != nil {
		return err
	}
	if err := checkHost(); err != nil {
		return err
	}

	stdin := bufio.NewReader(os.Stdin)
	_, err = os.Stat(envPath(cfg.InstallDir))
	switch {
	case err == nil:
		fmt.Printf("Found an installation in %s: keeping its configuration and secrets, --domain and --port are ignored.\n", cfg.InstallDir)
	case !os.IsNotExist(err):
		return err
	default:
		if !cfg.NonInteractive {
			if err := promptInstallConfig(stdin, &cfg); err != nil {
				return err
			}
		}
		if err := validateInstallConfig(cfg); err != nil {
			return err
		}
	}

	if !cfg.NonInteractive {
		fmt.Printf("Install WHCMS in %s? [Y/n] ", cfg.InstallDir)
		if answer := strings.ToLower(readLine(stdin)); answer != "" && answer != "y" && answer != "yes" {
			fmt.Println("Installation cancelled.")
			return nil
		}
	}

	steps := []struct {
		name string
		fn   func(installConfig) error
	}{
		{"Install Docker", installDocker},
		{"Install binaries", installBinaries},
		{"Write configuration", writeConfig},
		{"Start Postgres, Redis and RustFS", startInfrastructure},
		{"Install systemd services", installSystemdServices},
		{"Start WHCMS", func(cfg installConfig) error { return startServices(cfg.InstallDir) }},
		{"Create the admin account", createAdmin},
	}
	for i, step := range steps {
		fmt.Printf("[%d/%d] %s\n", i+1, len(steps), step.name)
		if err := step.fn(cfg); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}

	env, err := config.ReadEnvFile(envPath(cfg.InstallDir))
	if err != nil {
		return err
	}
	fmt.Printf(`
WHCMS API and worker are running.
  API:           %s
  Configuration: %s
  Status:        whcms status

The web interface is not part of this installer. Run the frontend with
API_URL set to this API and ORIGIN=%s.
`, env["APP_BASE_URL"], envPath(cfg.InstallDir), env["FRONTEND_URL"])
	return nil
}

func parseInstallFlags(args []string) (installConfig, error) {
	cfg := installConfig{InstallDir: getInstallDir(), Password: os.Getenv("WHCMS_ADMIN_PASSWORD")}
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.BoolVar(&cfg.NonInteractive, "non-interactive", false, "do not ask questions; needs --domain and --email")
	fs.StringVar(&cfg.Domain, "domain", "", "domain or IP address of this server")
	fs.StringVar(&cfg.Email, "email", "", "email of the first admin")
	fs.BoolVar(&cfg.SkipDeps, "skip-deps", false, "fail instead of installing Docker when it is missing")
	fs.IntVar(&cfg.Port, "port", 8080, "API port")
	return cfg, fs.Parse(args)
}

func checkHost() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("installer only supports Linux (got %s); see README.md for the Docker setup", runtime.GOOS)
	}
	if !isRoot() {
		return errors.New("the installer must run as root")
	}
	if !commandExists("systemctl") {
		return errors.New("systemd is required to run the WHCMS services")
	}
	return nil
}

func readLine(r *bufio.Reader) string {
	line, _ := r.ReadString('\n')
	return strings.TrimSpace(line)
}

// readPassword hides the input on a terminal and reads a plain line otherwise.
func readPassword(r *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return readLine(r), nil
	}
	b, err := term.ReadPassword(fd)
	fmt.Println()
	return string(b), err
}

func promptInstallConfig(r *bufio.Reader, cfg *installConfig) error {
	if cfg.Domain == "" {
		hostname, _ := os.Hostname()
		fmt.Printf("Domain [%s]: ", hostname)
		if cfg.Domain = readLine(r); cfg.Domain == "" {
			cfg.Domain = hostname
		}
	}
	if cfg.Email == "" {
		fmt.Print("Admin email: ")
		cfg.Email = readLine(r)
	}
	if cfg.Password == "" {
		var err error
		if cfg.Password, err = readPassword(r, "Admin password (min 8 characters): "); err != nil {
			return err
		}
		return validatePassword(cfg.Password)
	}
	return nil
}

// validatePassword mirrors the rule of the install and auth modules.
func validatePassword(password string) error {
	if len(password) < 8 || len(password) > 72 {
		return errors.New("password must be 8 to 72 characters")
	}
	return nil
}

var domainPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

func validateInstallConfig(cfg installConfig) error {
	if !domainPattern.MatchString(cfg.Domain) {
		return fmt.Errorf("--domain must be a host name or IP address, got %q", cfg.Domain)
	}
	if addr, err := mail.ParseAddress(cfg.Email); err != nil || addr.Address != cfg.Email {
		return fmt.Errorf("--email must be an email address, got %q", cfg.Email)
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("--port must be 1-65535, got %d", cfg.Port)
	}
	if cfg.Password != "" {
		return validatePassword(cfg.Password)
	}
	return nil
}

func installDocker(cfg installConfig) error {
	if !commandExists("docker") {
		if cfg.SkipDeps {
			return errors.New("docker is not installed")
		}
		if err := run("sh", "-c", "curl -fsSL https://get.docker.com | sh"); err != nil {
			return err
		}
		if err := run("systemctl", "enable", "--now", "docker"); err != nil {
			return err
		}
	}
	if _, err := output("docker", "compose", "version"); err != nil {
		return fmt.Errorf("docker compose plugin not found, install the docker-compose-plugin package: %w", err)
	}
	return nil
}

var executable = os.Executable

// installBinaries uses the binaries next to the running one (an unpacked
// release, which is how install.sh starts it) and downloads the latest release
// when there are none.
func installBinaries(cfg installConfig) error {
	binDir := filepath.Join(cfg.InstallDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	srcDir := filepath.Dir(exe)
	if srcDir == binDir {
		return linkCLI(binDir)
	}
	if _, err := os.Stat(filepath.Join(srcDir, "whcms-api")); err == nil {
		err = stageDir(srcDir, binDir)
		if err != nil {
			return err
		}
	} else {
		release, err := fetchRelease("")
		if err != nil {
			return err
		}
		if err := downloadRelease(release, binDir); err != nil {
			return err
		}
	}
	if err := swapBinaries(binDir); err != nil {
		return err
	}
	return linkCLI(binDir)
}

// linkCLI puts whcms on the PATH. A link, so that an update replaces it too.
func linkCLI(binDir string) error {
	if err := os.Remove(cliLink); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(filepath.Join(binDir, "whcms"), cliLink)
}

// infraCompose holds no secrets: Compose reads them from whcms.env. The project
// name differs from deploy/docker-compose.yml, so that both can exist on one
// host without sharing volumes.
const infraCompose = `name: whcms-infra

services:
  postgres:
    image: postgres:18-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: whcms
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?}
      POSTGRES_DB: whcms
    volumes:
      - pgdata:/var/lib/postgresql
    ports:
      - "127.0.0.1:5432:5432"
    healthcheck:
      # Over TCP: the first start runs a temporary server on the socket only.
      test: ["CMD-SHELL", "pg_isready -h 127.0.0.1 -U whcms -d whcms"]
      interval: 5s
      timeout: 5s
      retries: 20

  redis:
    image: redis:7-alpine
    restart: unless-stopped
    command: ["sh", "-c", "exec redis-server --appendonly yes --requirepass \"$$REDISCLI_AUTH\""]
    environment:
      REDISCLI_AUTH: ${REDIS_PASSWORD:?}
    volumes:
      - redisdata:/data
    ports:
      - "127.0.0.1:6379:6379"
    healthcheck:
      test: ["CMD-SHELL", "redis-cli ping | grep -q PONG"]
      interval: 5s
      timeout: 5s
      retries: 20

  rustfs:
    image: rustfs/rustfs:1.0.0-beta.11
    restart: unless-stopped
    environment:
      RUSTFS_ACCESS_KEY: ${RUSTFS_ACCESS_KEY:?}
      RUSTFS_SECRET_KEY: ${RUSTFS_SECRET_KEY:?}
    volumes:
      - rustfsdata:/data
    ports:
      - "127.0.0.1:9000:9000"
    healthcheck:
      test: ["CMD-SHELL", "curl -sf http://127.0.0.1:9000/health || exit 1"]
      interval: 5s
      timeout: 5s
      retries: 20

volumes:
  pgdata:
  redisdata:
  rustfsdata:
`

// writeConfig generates whcms.env once. A second run keeps it: a new
// APP_ENCRYPTION_KEY would make every encrypted value in the database unreadable.
func writeConfig(cfg installConfig) error {
	configDir := filepath.Join(cfg.InstallDir, "config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(configDir, "docker-compose.yml"), []byte(infraCompose), 0o600); err != nil {
		return err
	}

	path := envPath(cfg.InstallDir)
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return err
	}
	volume, err := output("docker", "volume", "ls", "-q", "--filter", "name=^whcms-infra_pgdata$")
	if err != nil {
		return err
	}
	if volume != "" {
		return fmt.Errorf("the database volume %s exists but %s does not: put the original file back, because new secrets cannot decrypt that database", volume, path)
	}

	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails: crypto/rand aborts the process instead
	dbPassword := rand.Text()
	return config.WriteEnvFile(path, map[string]string{
		"APP_ENV":            "production",
		"APP_PORT":           strconv.Itoa(cfg.Port),
		"APP_BASE_URL":       fmt.Sprintf("http://%s:%d", cfg.Domain, cfg.Port),
		"FRONTEND_URL":       fmt.Sprintf("http://%s:3000", cfg.Domain),
		"INSTALL_CODE":       rand.Text(),
		"JWT_SECRET":         rand.Text() + rand.Text(),
		"APP_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(key),
		"DATABASE_URL":       "postgres://whcms:" + dbPassword + "@127.0.0.1:5432/whcms?sslmode=disable",
		"POSTGRES_PASSWORD":  dbPassword,
		"REDIS_ADDR":         "127.0.0.1:6379",
		"REDIS_PASSWORD":     rand.Text(),
		"REDIS_DB":           "0",
		"RUSTFS_ENDPOINT":    "http://127.0.0.1:9000",
		"RUSTFS_ACCESS_KEY":  "whcms",
		"RUSTFS_SECRET_KEY":  rand.Text(),
		"RUSTFS_BUCKET":      "whmcs",
		"RUSTFS_USE_SSL":     "false",
		"MAIL_DRIVER":        "log",
		"WORKER_CONCURRENCY": "10",
		"ADMIN_ALERT_EMAIL":  cfg.Email,
	})
}

func startInfrastructure(cfg installConfig) error {
	return run("docker", composeArgs(cfg.InstallDir, "up", "-d", "--wait", "--wait-timeout", "180")...)
}

func installSystemdServices(cfg installConfig) error {
	for name, unit := range map[string]string{
		"whcms-api.service":    serviceUnit(cfg.InstallDir, "API", "whcms-api", ""),
		"whcms-worker.service": serviceUnit(cfg.InstallDir, "worker", "whcms-worker", " whcms-api.service"),
	} {
		if err := os.WriteFile(filepath.Join(systemdUnitDir, name), []byte(unit), 0o644); err != nil {
			return err
		}
	}
	if err := run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	return run("systemctl", "enable", "whcms-api", "whcms-worker")
}

func serviceUnit(installDir, title, binary, after string) string {
	return fmt.Sprintf(`[Unit]
Description=WHCMS %s
After=network-online.target docker.service%s
Wants=network-online.target docker.service

[Service]
WorkingDirectory=%s
EnvironmentFile=%s
ExecStart=%s
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, title, after, installDir, envPath(installDir), filepath.Join(installDir, "bin", binary))
}

func stopServices() error {
	return run("systemctl", "stop", "whcms-worker", "whcms-api")
}

// startServices (re)starts the API, which applies the migrations, and starts
// the worker once the API is ready.
func startServices(installDir string) error {
	env, err := config.ReadEnvFile(envPath(installDir))
	if err != nil {
		return err
	}
	// restart keeps NRestarts, which waitReady reads: without this, a rollback
	// would be blamed for the crashes of the version it replaces.
	if err := run("systemctl", "reset-failed", "whcms-api"); err != nil {
		return err
	}
	if err := run("systemctl", "restart", "whcms-api"); err != nil {
		return err
	}
	if err := waitReady(apiURL(env) + "/readyz"); err != nil {
		return err
	}
	return run("systemctl", "restart", "whcms-worker")
}

func apiURL(env map[string]string) string {
	return "http://127.0.0.1:" + env["APP_PORT"]
}

var (
	readyTimeout = 5 * time.Minute
	readyPoll    = time.Second
)

// waitReady polls /readyz, not /healthz: the setup wizard that runs when the
// configuration is broken answers /healthz too.
func waitReady(url string) error {
	client := http.Client{Timeout: 5 * time.Second}
	for deadline := time.Now().Add(readyTimeout); time.Now().Before(deadline); time.Sleep(readyPoll) {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		restarts, _ := output("systemctl", "show", "-p", "NRestarts", "--value", "whcms-api")
		if n, _ := strconv.Atoi(restarts); n >= 3 {
			return errors.New("the API keeps crashing, see 'whcms logs --api'")
		}
	}
	return fmt.Errorf("the API was not ready after %s, see 'whcms logs --api'", readyTimeout)
}

// createAdmin creates the first admin through the API's own setup endpoint.
func createAdmin(cfg installConfig) error {
	env, err := config.ReadEnvFile(envPath(cfg.InstallDir))
	if err != nil {
		return err
	}
	if cfg.Email == "" {
		cfg.Email = env["ADMIN_ALERT_EMAIL"]
	}
	if cfg.Password == "" {
		fmt.Printf("  Skipped, no password given. If there is no admin yet, run the installer again with\n"+
			"  WHCMS_ADMIN_PASSWORD set, or open /install on the frontend with the INSTALL_CODE from %s.\n", envPath(cfg.InstallDir))
		return nil
	}

	body, err := json.Marshal(map[string]string{"email": cfg.Email, "password": cfg.Password})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, apiURL(env)+"/api/v1/install/admin", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Install-Code", env["INSTALL_CODE"])
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusCreated:
		fmt.Printf("  Created %s\n", cfg.Email)
		return nil
	case http.StatusConflict:
		fmt.Println("  Skipped, an admin already exists.")
		return nil
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("the API answered HTTP %d: %s", resp.StatusCode, msg)
}
