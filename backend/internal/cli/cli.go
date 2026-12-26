// Package cli implements the `whcms` command-line tool for installing,
// updating, and managing a WHCMS deployment. It provides commands for
// one-command installation, auto-update from GitHub Releases, service
// status/logs, backup/restore, and admin password reset.
package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tsdlamongan/whcms/backend/internal/platform/config"
)

// Overridden at release time via -ldflags -X (only works on vars).
var (
	Version   = "0.1.0"
	BuildDate = "dev"
	GitCommit = "dev"
)

// Run executes the subcommand in args[1].
func Run(args []string) error {
	if err := dispatch(args); err != nil && !errors.Is(err, flag.ErrHelp) {
		return err
	}
	return nil
}

func dispatch(args []string) error {
	if len(args) < 2 {
		return printUsage()
	}

	cmd := args[1]
	switch cmd {
	case "version", "--version", "-v":
		return cmdVersion()
	case "help", "--help", "-h":
		return printUsage()
	case "install":
		return cmdInstall(args[2:])
	case "update":
		return cmdUpdate(args[2:])
	case "status":
		return cmdStatus(args[2:])
	case "logs":
		return cmdLogs(args[2:])
	case "backup":
		return cmdBackup(args[2:])
	case "restore":
		return cmdRestore(args[2:])
	case "reset-admin":
		return cmdResetAdmin(args[2:])
	case "uninstall":
		return cmdUninstall(args[2:])
	default:
		return fmt.Errorf("unknown command: %s\nRun 'whcms help' for usage", cmd)
	}
}

func printUsage() error {
	fmt.Printf(`WHCMS CLI v%s (%s) - Open-source hosting billing platform

Usage:
  whcms <command> [options]

Commands (run as root):
  install       Install the API, the worker, and Postgres/Redis/RustFS
  update        Update WHCMS to the latest version
  status        Show the status of all WHCMS services
  logs          Show the API and worker logs
  backup        Back up the database, configuration and stored files
  restore       Restore from a backup
  reset-admin   Reset an admin or staff password
  uninstall     Remove WHCMS, keeping its data, configuration and backups
  version       Show version information
  help          Show this help message

Run 'whcms <command> --help' for the options of a command. The admin password
is read from WHCMS_ADMIN_PASSWORD or asked for; it is never a flag, because
command lines are visible to every user of the host.

Examples:
  whcms install --domain billing.example.com --email admin@example.com
  whcms update --check
  whcms backup --output /backups/whcms.tar.gz
  whcms reset-admin --email admin@example.com

Documentation: https://github.com/tsdlamongan/whcms
`, Version, shortCommit())
	return nil
}

func cmdVersion() error {
	fmt.Printf("WHCMS CLI v%s\n", Version)
	fmt.Printf("  Build date: %s\n", BuildDate)
	fmt.Printf("  Git commit: %s\n", GitCommit)
	fmt.Printf("  Go version: %s\n", runtime.Version())
	fmt.Printf("  OS/Arch:    %s/%s\n", runtime.GOOS, runtime.GOARCH)
	return nil
}

func getInstallDir() string {
	if dir := os.Getenv("WHCMS_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil { // cloud-init runs without HOME, and systemd needs an absolute path
		home = "/root"
	}
	return filepath.Join(home, ".whcms")
}

func shortCommit() string {
	n := len(GitCommit)
	if n > 7 {
		n = 7
	}
	return GitCommit[:n]
}

// Every contact with the host goes through these variables. TestMain replaces
// them, so a test cannot run a command or write outside its temp directory.
var (
	runCmd = func(stdin io.Reader, stdout io.Writer, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}
		return nil
	}
	commandExists = func(name string) bool {
		_, err := exec.LookPath(name)
		return err == nil
	}
	isRoot         = func() bool { return os.Geteuid() == 0 }
	systemdUnitDir = "/etc/systemd/system"
	cliLink        = "/usr/local/bin/whcms"
)

func run(name string, args ...string) error {
	return runCmd(nil, os.Stdout, name, args...)
}

func output(name string, args ...string) (string, error) {
	var out bytes.Buffer
	err := runCmd(nil, &out, name, args...)
	return strings.TrimSpace(out.String()), err
}

// composeArgs targets the Postgres/Redis/RustFS containers of installDir.
func composeArgs(installDir string, args ...string) []string {
	return append([]string{
		"compose", "--env-file", envPath(installDir),
		"-f", filepath.Join(installDir, "config", "docker-compose.yml"),
	}, args...)
}

func envPath(installDir string) string {
	return filepath.Join(installDir, "config", "whcms.env")
}

// requireInstall returns the configuration of the installation in installDir.
func requireInstall(installDir string) (map[string]string, error) {
	if !isRoot() {
		return nil, errors.New("this command must run as root")
	}
	env, err := config.ReadEnvFile(envPath(installDir))
	if err != nil {
		return nil, fmt.Errorf("no WHCMS installation in %s, run 'whcms install' first: %w", installDir, err)
	}
	return env, nil
}
