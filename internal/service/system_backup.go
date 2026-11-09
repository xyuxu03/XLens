package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite" // pure-Go SQLite driver; keeps XLens CGO-free
)

// MaxRestoreSize is the largest accepted SQLite restore upload (1 GiB).
const MaxRestoreSize int64 = 1 << 30

var systemSQLiteHeader = []byte("SQLite format 3\x00")

// SystemBackup describes a consistent SQLite snapshot in data/backups.
type SystemBackup struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// SystemRestoreResult describes a validated restore waiting for process restart.
type SystemRestoreResult struct {
	ID              string `json:"id"`
	Size            int64  `json:"size"`
	SHA256          string `json:"sha256"`
	SchemaVersion   int64  `json:"schema_version"`
	RestartRequired bool   `json:"restart_required"`
}

// CreateBackup uses SQLite VACUUM INTO on the live connection. Unlike copying
// the main file, this includes committed pages which currently exist only in
// the WAL and produces a standalone, transactionally consistent database.
func (s *SystemService) CreateBackup(ctx context.Context) (*SystemBackup, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database is not configured")
	}
	backup, _, err := systemCreateOnlineBackup(ctx, s.db, s.dataDir, "xlens-")
	if err != nil {
		return nil, err
	}
	return &backup, nil
}

func systemCreateOnlineBackup(ctx context.Context, db *sql.DB, dataDir, prefix string) (SystemBackup, string, error) {
	var zero SystemBackup
	if dataDir == "" {
		return zero, "", fmt.Errorf("data directory is not configured")
	}
	dir := filepath.Join(dataDir, "backups")
	if err := systemEnsurePrivateDir(dir); err != nil {
		return zero, "", fmt.Errorf("prepare backup directory: %w", err)
	}
	name := fmt.Sprintf("%s%s-%s.db", prefix, time.Now().UTC().Format("20060102T150405.000000000Z"), uuid.NewString())
	path := filepath.Join(dir, name)
	temporaryPath := filepath.Join(dir, "."+uuid.NewString()+".vacuum.tmp")
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(temporaryPath)
			_ = os.Remove(path)
		}
	}()

	// SQLite accepts a string expression here. Quote the local path rather
	// than interpolating an unescaped value (apostrophes are valid in paths).
	if _, err := db.ExecContext(ctx, "VACUUM INTO "+systemSQLiteQuote(temporaryPath)); err != nil {
		return zero, "", fmt.Errorf("create online SQLite backup: %w", err)
	}
	if err := os.Chmod(temporaryPath, 0o600); err != nil {
		return zero, "", fmt.Errorf("protect backup file: %w", err)
	}
	if err := systemSyncFile(temporaryPath); err != nil {
		return zero, "", fmt.Errorf("sync backup file: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return zero, "", fmt.Errorf("publish backup file: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return zero, "", fmt.Errorf("stat backup file: %w", err)
	}
	metadata, err := systemBackupMetadata(ctx, path, info)
	if err != nil {
		return zero, "", err
	}
	keep = true
	return metadata, path, nil
}

func systemSQLiteQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "''") + "'"
}

func systemSyncFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// ListBackups returns newest snapshots first, including a streaming SHA-256
// for each regular .db file. Symlinks and temporary files are never listed.
func (s *SystemService) ListBackups(ctx context.Context) ([]SystemBackup, error) {
	if s.dataDir == "" {
		return nil, fmt.Errorf("data directory is not configured")
	}
	dir := filepath.Join(s.dataDir, "backups")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []SystemBackup{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	backups := make([]SystemBackup, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !systemValidBackupName(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("stat backup %q: %w", entry.Name(), err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		metadata, err := systemBackupMetadata(ctx, path, info)
		if err != nil {
			return nil, err
		}
		backups = append(backups, metadata)
	}
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].CreatedAt.Equal(backups[j].CreatedAt) {
			return backups[i].Name > backups[j].Name
		}
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})
	return backups, nil
}

// BackupPath resolves a listed backup for an authenticated download handler.
// Only a regular, non-symlink .db directly inside data/backups is accepted.
func (s *SystemService) BackupPath(name string) (string, error) {
	if s.dataDir == "" {
		return "", fmt.Errorf("data directory is not configured")
	}
	if !systemValidBackupName(name) {
		return "", errValidation("invalid backup name")
	}
	root := filepath.Join(s.dataDir, "backups")
	path := filepath.Join(root, name)
	relative, err := filepath.Rel(root, path)
	if err != nil || relative != name || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errValidation("invalid backup path")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errValidation("backup is not a regular file")
	}
	return path, nil
}

// DeleteBackup removes a snapshot after the same strict path validation used
// by downloads. It cannot delete the live database or traverse out of backups.
func (s *SystemService) DeleteBackup(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.BackupPath(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("delete backup: %w", err)
	}
	return nil
}

func systemValidBackupName(name string) bool {
	if name == "" || len(name) > 255 || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".db" {
		return false
	}
	if filepath.IsAbs(name) || name != filepath.Base(name) || strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	for _, char := range name {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func systemBackupMetadata(ctx context.Context, path string, info fs.FileInfo) (SystemBackup, error) {
	hash, err := systemFileSHA256(ctx, path)
	if err != nil {
		return SystemBackup{}, fmt.Errorf("hash backup %q: %w", info.Name(), err)
	}
	return SystemBackup{
		Name:      info.Name(),
		Size:      info.Size(),
		SHA256:    hash,
		CreatedAt: info.ModTime().UTC(),
	}, nil
}

func systemFileSHA256(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, &systemContextReader{ctx: ctx, reader: file}); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// StageRestore streams an upload into data/restore-staging without buffering
// the database in memory. A valid staged file is applied only at next startup.
func (s *SystemService) StageRestore(ctx context.Context, reader io.Reader, size int64) (*SystemRestoreResult, error) {
	if reader == nil {
		return nil, errValidation("restore body is required")
	}
	if size < -1 {
		return nil, errValidation("invalid restore size")
	}
	if size > MaxRestoreSize {
		return nil, errValidation("restore database exceeds 1 GiB limit")
	}
	if s.db == nil {
		return nil, fmt.Errorf("database is not configured")
	}
	currentSchema, err := systemGooseSchemaVersion(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("read current goose schema version: %w", err)
	}
	if s.dataDir == "" {
		return nil, fmt.Errorf("data directory is not configured")
	}
	dir := filepath.Join(s.dataDir, "restore-staging")
	if err := systemEnsurePrivateDir(dir); err != nil {
		return nil, fmt.Errorf("prepare restore staging directory: %w", err)
	}
	pending, err := systemPendingRestores(dir)
	if err != nil {
		return nil, err
	}
	if len(pending) != 0 {
		return nil, errValidation("a database restore is already pending; restart before uploading another")
	}

	name := uuid.NewString() + ".db"
	path := filepath.Join(dir, name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create staged restore: %w", err)
	}
	keep := false
	closed := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
		if !keep {
			_ = os.Remove(path)
		}
	}()

	hash := sha256.New()
	limited := io.LimitReader(&systemContextReader{ctx: ctx, reader: reader}, MaxRestoreSize+1)
	written, err := io.Copy(io.MultiWriter(file, hash), limited)
	if err != nil {
		return nil, fmt.Errorf("write staged restore: %w", err)
	}
	if written > MaxRestoreSize {
		return nil, errValidation("restore database exceeds 1 GiB limit")
	}
	if size >= 0 && written != size {
		return nil, errValidation(fmt.Sprintf("restore size mismatch: declared %d bytes, received %d", size, written))
	}
	if written < int64(len(systemSQLiteHeader)) {
		return nil, errValidation("restore is not a SQLite database")
	}
	if err := file.Sync(); err != nil {
		return nil, fmt.Errorf("sync staged restore: %w", err)
	}
	if err := file.Close(); err != nil {
		closed = true
		return nil, fmt.Errorf("close staged restore: %w", err)
	}
	closed = true

	schemaVersion, err := systemValidateRestoreCandidate(ctx, path, currentSchema)
	if err != nil {
		return nil, errValidation("invalid restore database: " + err.Error())
	}
	keep = true
	return &SystemRestoreResult{
		ID:              strings.TrimSuffix(name, ".db"),
		Size:            written,
		SHA256:          hex.EncodeToString(hash.Sum(nil)),
		SchemaVersion:   schemaVersion,
		RestartRequired: true,
	}, nil
}

// ApplyPendingRestore applies one staged database before the application opens
// its normal DB pool. It first creates a consistent pre-restore backup, copies
// the staged image to the DB filesystem, atomically renames it over dbPath,
// and removes stale WAL/SHM sidecars. The boolean reports whether a restore was
// applied. Any post-replacement failure triggers rollback from that backup.
func ApplyPendingRestore(dataDir, dbPath string) (bool, error) {
	if dataDir == "" || dbPath == "" || dbPath == ":memory:" {
		return false, fmt.Errorf("valid data directory and file database path are required")
	}
	stagingDir := filepath.Join(dataDir, "restore-staging")
	pending, err := systemPendingRestores(stagingDir)
	if err != nil {
		return false, err
	}
	if len(pending) == 0 {
		return false, nil
	}
	if len(pending) > 1 {
		return false, fmt.Errorf("multiple staged database restores found; refusing an ambiguous restore")
	}
	stagedPath := pending[0]
	info, err := os.Stat(dbPath)
	if err != nil {
		return false, fmt.Errorf("stat current database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("current database is not a regular file")
	}

	ctx := context.Background()
	currentDB, err := systemOpenSQLite(dbPath, false)
	if err != nil {
		return false, fmt.Errorf("open current database: %w", err)
	}
	currentSchema, schemaErr := systemGooseSchemaVersion(ctx, currentDB)
	if schemaErr != nil {
		_ = currentDB.Close()
		return false, fmt.Errorf("read current goose schema version: %w", schemaErr)
	}
	if _, err := systemValidateRestoreCandidate(ctx, stagedPath, currentSchema); err != nil {
		_ = currentDB.Close()
		return false, errValidation("invalid pending restore database: " + err.Error())
	}
	_, automaticBackupPath, backupErr := systemCreateOnlineBackup(ctx, currentDB, dataDir, "pre-restore-")
	closeErr := currentDB.Close()
	if backupErr != nil {
		return false, fmt.Errorf("back up current database before restore: %w", backupErr)
	}
	if closeErr != nil {
		return false, fmt.Errorf("close current database before restore: %w", closeErr)
	}

	temporaryPath, err := systemCopyToDBTemp(stagedPath, dbPath)
	if err != nil {
		return false, fmt.Errorf("prepare restored database: %w", err)
	}
	if err := os.Rename(temporaryPath, dbPath); err != nil {
		_ = os.Remove(temporaryPath)
		return false, fmt.Errorf("atomically replace database: %w", err)
	}
	if err := systemRemoveDBSidecars(dbPath); err != nil {
		return false, systemRestoreFailure(dbPath, automaticBackupPath, err)
	}
	if err := os.Remove(stagedPath); err != nil {
		return false, systemRestoreFailure(dbPath, automaticBackupPath, fmt.Errorf("remove applied staging file: %w", err))
	}
	return true, nil
}

func systemRestoreFailure(dbPath, backupPath string, cause error) error {
	if rollbackErr := systemRollbackDatabase(dbPath, backupPath); rollbackErr != nil {
		return fmt.Errorf("restore failed: %v; rollback also failed: %w", cause, rollbackErr)
	}
	return fmt.Errorf("restore failed; original database rolled back: %w", cause)
}

func systemRollbackDatabase(dbPath, backupPath string) error {
	temporaryPath, err := systemCopyToDBTemp(backupPath, dbPath)
	if err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, dbPath); err != nil {
		_ = os.Remove(temporaryPath)
		return err
	}
	return systemRemoveDBSidecars(dbPath)
}

func systemCopyToDBTemp(sourcePath, dbPath string) (string, error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = source.Close() }()
	temporaryPath := filepath.Join(filepath.Dir(dbPath), "."+filepath.Base(dbPath)+".restore-"+uuid.NewString()+".tmp")
	destination, err := os.OpenFile(temporaryPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	keep := false
	closed := false
	defer func() {
		if !closed {
			_ = destination.Close()
		}
		if !keep {
			_ = os.Remove(temporaryPath)
		}
	}()
	written, err := io.Copy(destination, io.LimitReader(source, MaxRestoreSize+1))
	if err != nil {
		return "", err
	}
	if written > MaxRestoreSize {
		return "", fmt.Errorf("restore database exceeds 1 GiB limit")
	}
	if err := destination.Sync(); err != nil {
		return "", err
	}
	if err := destination.Close(); err != nil {
		closed = true
		return "", err
	}
	closed = true
	keep = true
	return temporaryPath, nil
}

func systemRemoveDBSidecars(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove stale SQLite %s sidecar: %w", suffix, err)
		}
	}
	return nil
}

func systemPendingRestores(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list pending restores: %w", err)
	}
	paths := make([]string, 0, 1)
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != len(uuid.Nil.String())+len(".db") || !strings.HasSuffix(name, ".db") {
			continue
		}
		if _, err := uuid.Parse(strings.TrimSuffix(name, ".db")); err != nil {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("stat pending restore: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("pending restore %q is not a regular file", name)
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths, nil
}

func systemValidateRestoreCandidate(ctx context.Context, path string, currentSchema int64) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	header := make([]byte, len(systemSQLiteHeader))
	_, readErr := io.ReadFull(file, header)
	closeErr := file.Close()
	if readErr != nil {
		return 0, fmt.Errorf("read SQLite header: %w", readErr)
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if string(header) != string(systemSQLiteHeader) {
		return 0, fmt.Errorf("SQLite header is missing")
	}

	db, err := systemOpenSQLite(path, true)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return 0, fmt.Errorf("PRAGMA quick_check: %w", err)
	}
	resultCount := 0
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("PRAGMA quick_check: %w", err)
		}
		resultCount++
		if result != "ok" {
			_ = rows.Close()
			return 0, fmt.Errorf("PRAGMA quick_check: %s", result)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("PRAGMA quick_check: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("PRAGMA quick_check: %w", err)
	}
	if resultCount == 0 {
		return 0, fmt.Errorf("PRAGMA quick_check returned no result")
	}
	schemaVersion, err := systemGooseSchemaVersion(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("goose schema version is missing or unreadable: %w", err)
	}
	if schemaVersion > currentSchema {
		return 0, fmt.Errorf("schema version %d is newer than current schema version %d", schemaVersion, currentSchema)
	}
	return schemaVersion, nil
}

func systemGooseSchemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var version int64
	if err := db.QueryRowContext(ctx, `
SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = 1`).Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func systemOpenSQLite(path string, readOnly bool) (*sql.DB, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("_pragma", "busy_timeout(10000)")
	if readOnly {
		query.Set("mode", "ro")
		query.Add("_pragma", "query_only(1)")
	} else {
		query.Add("_pragma", "journal_mode(WAL)")
		query.Add("_pragma", "foreign_keys(1)")
		query.Add("_pragma", "synchronous(NORMAL)")
	}
	urlPath := filepath.ToSlash(absolutePath)
	if filepath.VolumeName(absolutePath) != "" && !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}
	dsn := (&url.URL{Scheme: "file", Path: urlPath, RawQuery: query.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func systemEnsurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return os.Chmod(path, 0o700)
}

type systemContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *systemContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
