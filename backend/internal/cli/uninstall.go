package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	force := fs.Bool("force", false, "do not ask before removing the services and binaries")
	purge := fs.Bool("purge-data", false, "also delete the database, stored files, configuration and backups; always asks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	installDir := getInstallDir()
	if _, err := requireInstall(installDir); err != nil {
		return err
	}

	stdin := bufio.NewReader(os.Stdin)
	if !*force {
		fmt.Printf("This stops WHCMS and removes its services, containers and binaries in %s.\nContinue? [y/N] ", installDir)
		if answer := strings.ToLower(readLine(stdin)); answer != "y" && answer != "yes" {
			fmt.Println("Uninstall cancelled.")
			return nil
		}
	}
	if *purge {
		fmt.Printf("--purge-data also deletes the database, all stored files, the encryption key and %s.\n"+
			"This cannot be undone. Type 'delete all data' to continue: ", filepath.Join(installDir, "backups"))
		if readLine(stdin) != "delete all data" {
			fmt.Println("Uninstall cancelled.")
			return nil
		}
	}

	// Containers first: when this fails, the installation is still complete
	// enough to run the command again.
	if err := run("systemctl", "disable", "--now", "whcms-worker", "whcms-api"); err != nil {
		fmt.Printf("Warning: %v\n", err)
	}
	down := composeArgs(installDir, "down")
	if *purge {
		down = append(down, "--volumes")
	}
	if err := run("docker", down...); err != nil {
		return err
	}

	paths := []string{
		filepath.Join(systemdUnitDir, "whcms-api.service"),
		filepath.Join(systemdUnitDir, "whcms-worker.service"),
		cliLink,
		filepath.Join(installDir, "bin"),
	}
	if *purge {
		paths = append(paths, filepath.Join(installDir, "backups"), filepath.Join(installDir, "config"))
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, os.RemoveAll(path))
	}
	errs = append(errs, run("systemctl", "daemon-reload"))
	if err := errors.Join(errs...); err != nil {
		return err
	}

	if *purge {
		_ = os.Remove(installDir) // only succeeds when nothing else is in there
		fmt.Println("WHCMS and all its data have been removed.")
		return nil
	}
	fmt.Printf("WHCMS has been removed. Kept:\n"+
		"  - %s, needed to read the database\n"+
		"  - %s\n"+
		"  - the Docker volumes whcms-infra_pgdata, whcms-infra_redisdata and whcms-infra_rustfsdata\n"+
		"'whcms install' picks them up again.\n",
		filepath.Join(installDir, "config"), filepath.Join(installDir, "backups"))
	return nil
}
