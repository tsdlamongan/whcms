package cli

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsdlamongan/whcms/backend/internal/platform/config"
	"github.com/tsdlamongan/whcms/backend/internal/platform/storage"
)

// A backup is a .tar.gz with, in this order, database.sql, whcms.env and one
// storage/<key> entry per stored file.
const (
	dumpEntry       = "database.sql"
	envEntry        = "whcms.env"
	storagePrefix   = "storage/"
	contentTypeAttr = "WHCMS.content-type"
)

// hostKeys belong to the containers of one installation. A restore keeps the
// current values, so that a backup also works on a new server.
var hostKeys = []string{
	"DATABASE_URL", "POSTGRES_PASSWORD",
	"REDIS_ADDR", "REDIS_PASSWORD", "REDIS_DB",
	"RUSTFS_ENDPOINT", "RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY", "RUSTFS_BUCKET", "RUSTFS_USE_SSL",
}

type fileStore interface {
	Walk(ctx context.Context, fn func(key, contentType string, size int64, r io.Reader) error) error
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
}

var openStore = func(ctx context.Context, env map[string]string) (fileStore, error) {
	return storage.New(ctx, storage.Options{
		Endpoint:  env["RUSTFS_ENDPOINT"],
		AccessKey: env["RUSTFS_ACCESS_KEY"],
		SecretKey: env["RUSTFS_SECRET_KEY"],
		Bucket:    env["RUSTFS_BUCKET"],
		UseSSL:    env["RUSTFS_USE_SSL"] == "true",
	})
}

func cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	outputPath := fs.String("output", "", "backup file (default: backups/ in the install directory)")
	noStorage := fs.Bool("no-storage", false, "leave out the stored files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	installDir := getInstallDir()
	if _, err := requireInstall(installDir); err != nil {
		return err
	}
	if *outputPath == "" {
		path, err := defaultBackupPath(installDir)
		if err != nil {
			return err
		}
		*outputPath = path
	}
	if err := writeBackup(installDir, *outputPath, !*noStorage); err != nil {
		return err
	}
	fmt.Printf("Backup written to %s\nIt contains the encryption key and all customer data: store it safely.\n", *outputPath)
	return nil
}

func defaultBackupPath(installDir string) (string, error) {
	dir := filepath.Join(installDir, "backups")
	return filepath.Join(dir, "whcms-"+time.Now().Format("20060102-150405")+".tar.gz"), os.MkdirAll(dir, 0o700)
}

// writeBackup writes to a temporary name first, so that a file at path is
// always a complete backup.
func writeBackup(installDir, path string, withStorage bool) error {
	partial, err := os.CreateTemp(filepath.Dir(path), ".whcms-backup-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(partial.Name())

	gw := gzip.NewWriter(partial)
	tw := tar.NewWriter(gw)
	err = addBackupEntries(tw, installDir, filepath.Dir(path), withStorage)
	if err := errors.Join(err, tw.Close(), gw.Close(), partial.Sync(), partial.Close()); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}
	return os.Rename(partial.Name(), path)
}

func addBackupEntries(tw *tar.Writer, installDir, tmpDir string, withStorage bool) error {
	dump, err := os.CreateTemp(tmpDir, ".whcms-dump-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(dump.Name())
	err = runCmd(nil, dump, "docker", composeArgs(installDir, "exec", "-T", "postgres", "pg_dump", "-U", "whcms", "-d", "whcms")...)
	if err := errors.Join(err, dump.Close()); err != nil {
		return err
	}
	if err := addFile(tw, dumpEntry, dump.Name()); err != nil {
		return err
	}
	if err := addFile(tw, envEntry, envPath(installDir)); err != nil {
		return err
	}
	if !withStorage {
		return nil
	}

	ctx := context.Background()
	env, err := config.ReadEnvFile(envPath(installDir))
	if err != nil {
		return err
	}
	store, err := openStore(ctx, env)
	if err != nil {
		return err
	}
	return store.Walk(ctx, func(key, contentType string, size int64, r io.Reader) error {
		header := &tar.Header{Name: storagePrefix + key, Mode: 0o600, Size: size, ModTime: time.Now()}
		if contentType != "" {
			header.PAXRecords = map[string]string{contentTypeAttr: contentType}
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	})
}

func addFile(tw *tar.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// readBackup calls fn for every entry and reads the archive to its end, which
// verifies the gzip checksum.
func readBackup(path string, fn func(*tar.Header, io.Reader) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read backup: %w", err)
	}
	for tr := tar.NewReader(gr); ; {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read backup: %w", err)
		}
		if err := fn(header, tr); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, gr); err != nil {
		return fmt.Errorf("read backup: %w", err)
	}
	return nil
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	input := fs.String("input", "", "backup file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *input == "" {
		return errors.New("--input <path> is required")
	}
	installDir := getInstallDir()
	current, err := requireInstall(installDir)
	if err != nil {
		return err
	}

	// Read the whole archive before touching anything: a damaged backup must
	// not replace good data.
	tmpDir, err := os.MkdirTemp("", "whcms-restore-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	dump, oldEnv := filepath.Join(tmpDir, dumpEntry), filepath.Join(tmpDir, envEntry)
	files := 0
	err = readBackup(*input, func(h *tar.Header, r io.Reader) error {
		switch {
		case h.Name == dumpEntry:
			return writeFile(dump, r, 0o600)
		case h.Name == envEntry:
			return writeFile(oldEnv, r, 0o600)
		case strings.HasPrefix(h.Name, storagePrefix):
			files++
		}
		return nil
	})
	if err != nil {
		return err
	}
	restored, err := config.ReadEnvFile(oldEnv)
	if err != nil {
		return fmt.Errorf("not a WHCMS backup: %w", err)
	}
	if _, err := os.Stat(dump); err != nil {
		return fmt.Errorf("not a WHCMS backup: %w", err)
	}
	for _, key := range hostKeys {
		delete(restored, key)
		if value, ok := current[key]; ok {
			restored[key] = value
		}
	}

	fmt.Printf("This replaces the database and configuration in %s, overwrites %d stored files and signs everyone out.\nContinue? [y/N] ", installDir, files)
	if answer := strings.ToLower(readLine(bufio.NewReader(os.Stdin))); answer != "y" && answer != "yes" {
		fmt.Println("Restore cancelled.")
		return nil
	}
	if err := stopServices(); err != nil {
		return err
	}
	if err := restoreDatabase(installDir, dump); err != nil {
		return errors.Join(fmt.Errorf("the database was not changed: %w", err), startServices(installDir))
	}
	// The database is encrypted with the key of the backup from here on.
	if err := config.WriteEnvFile(envPath(installDir), restored); err != nil {
		return err
	}
	// Queued jobs and sessions refer to rows of the replaced database.
	if _, err := output("docker", composeArgs(installDir, "exec", "-T", "redis", "redis-cli", "FLUSHALL")...); err != nil {
		return err
	}
	if files > 0 {
		if err := restoreFiles(*input, current); err != nil {
			return err
		}
	}
	if err := startServices(installDir); err != nil {
		return err
	}
	fmt.Println("Restore complete.")
	return nil
}

// restoreDatabase replaces the schema in one transaction: when the dump does
// not load, the old data stays.
func restoreDatabase(installDir, dumpPath string) error {
	dump, err := os.Open(dumpPath)
	if err != nil {
		return err
	}
	defer dump.Close()
	sql := io.MultiReader(strings.NewReader("SET client_min_messages = warning;\nDROP SCHEMA public CASCADE;\nCREATE SCHEMA public;\n"), dump)
	return runCmd(sql, io.Discard, "docker", composeArgs(installDir, "exec", "-T", "postgres",
		"psql", "-q", "--single-transaction", "-v", "ON_ERROR_STOP=1", "-U", "whcms", "-d", "whcms")...)
}

func restoreFiles(path string, env map[string]string) error {
	ctx := context.Background()
	store, err := openStore(ctx, env)
	if err != nil {
		return err
	}
	return readBackup(path, func(h *tar.Header, r io.Reader) error {
		key, ok := strings.CutPrefix(h.Name, storagePrefix)
		if !ok {
			return nil
		}
		return store.Put(ctx, key, r, h.Size, h.PAXRecords[contentTypeAttr])
	})
}
