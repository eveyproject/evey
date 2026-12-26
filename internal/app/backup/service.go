package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/backup"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/bgloop"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// ErrInvalidBackup is returned when the uploaded archive is malformed, tampered,
// or fails integrity validation. Callers can distinguish this from genuine
// internal/IO failures with errors.Is.
var ErrInvalidBackup = errors.New("backup rejected: invalid or tampered archive")

// ErrOperationInProgress refuses a restore while a backup or another restore
// runs, and a backup while a restore runs: the restore TRUNCATEs and reloads
// every table, so anything overlapping it reads or writes a half-loaded base.
var ErrOperationInProgress = errors.New("backup or restore already in progress")

// ErrDumpTooLarge is returned when the database dump is above the size this
// server restores. A backup refuses to be created past it and a restore refuses
// the archive: the two sides share the limit, so an archive that was created
// is one that restores.
var ErrDumpTooLarge = errors.New("database dump above the size a restore accepts")

// DefaultMaxDumpBytes bounds the decompressed dump.sql: on restore a gzip-bomb
// guard (G110), on backup the promise that the archive restores here. The dump
// is row data only, never the media files, so a large catalogue stays far
// below it.
const DefaultMaxDumpBytes int64 = 8 << 30 // 8 GiB

type Service struct {
	store            backup.BackupStore
	dumper           backup.DatabaseDumper
	version          string
	events           shared.EventBus
	includeTelemetry func() bool
	maxDumpBytes     int64
	// opMu: backups share it (RLock), a restore owns it (Lock).
	opMu sync.RWMutex
}

type Option func(*Service)

// WithIncludeTelemetry injects a live reader for the "include telemetry in
// backups" setting (default: exclude, keeping routine backups lean). Read per
// run by both manual and scheduled backups, so a panel or CLI change applies to
// the next backup.
func WithIncludeTelemetry(f func() bool) Option {
	return func(s *Service) { s.includeTelemetry = f }
}

// WithMaxDumpBytes sets the largest dump a backup produces and a restore
// accepts (DefaultMaxDumpBytes when n is not positive).
func WithMaxDumpBytes(n int64) Option {
	return func(s *Service) {
		if n > 0 {
			s.maxDumpBytes = n
		}
	}
}

func WithEventBus(bus shared.EventBus) Option {
	return func(s *Service) { s.events = bus }
}

func NewService(store backup.BackupStore, dumper backup.DatabaseDumper, version string, opts ...Option) *Service {
	s := &Service{store: store, dumper: dumper, version: version, maxDumpBytes: DefaultMaxDumpBytes}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// MaxDumpBytes is the largest dump this service backs up and restores.
func (s *Service) MaxDumpBytes() int64 { return s.maxDumpBytes }

// CreateBackup dumps, stores and announces a backup: backup.created on
// success, backup.failed otherwise, whoever asked for it (admin or schedule).
func (s *Service) CreateBackup(ctx context.Context) (*backup.BackupManifest, error) {
	ctx, span := tracing.StartSpan(ctx, "app.backup.CreateBackup")
	defer span.End()
	m, err := s.createBackup(ctx)
	if s.events == nil {
		return m, err
	}
	var evt shared.Event
	if err != nil {
		evt = backup.BackupFailed{Error: err.Error(), OccurredAt: time.Now()}
	} else {
		evt = backup.BackupCreated{BackupID: m.ID, SizeBytes: m.Size, OccurredAt: time.Now()}
	}
	if pubErr := s.events.Publish(ctx, evt); pubErr != nil {
		slog.WarnContext(ctx, "publish backup event", slog.String("event", evt.EventName()), slog.Any("err", pubErr))
	}
	return m, err
}

func (s *Service) createBackup(ctx context.Context) (*backup.BackupManifest, error) {
	if !s.opMu.TryRLock() {
		return nil, fmt.Errorf("backup: %w", ErrOperationInProgress)
	}
	defer s.opMu.RUnlock()

	schemaVersion, err := s.dumper.CurrentSchemaVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: check schema version: %w", err)
	}
	return s.dumpToStore(ctx, schemaVersion)
}

// dumpToStore dumps the database into the store under a new manifest. The
// caller holds opMu in the mode its operation needs: a backup shares the lock,
// a restore owns it and takes its safety dump through here.
func (s *Service) dumpToStore(ctx context.Context, schemaVersion string, opts ...backup.BackupManifestOption) (*backup.BackupManifest, error) {
	includeTelemetry := false
	if s.includeTelemetry != nil {
		includeTelemetry = s.includeTelemetry()
	}
	// The manifest names the tables this dump carries, read from the same
	// catalogue the dump is taken from.
	tables, err := s.dumper.Tables(ctx, includeTelemetry)
	if err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: list tables: %w", err)
	}
	data, err := s.dumper.DumpAll(ctx, includeTelemetry)
	if err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: %w", err)
	}
	// MUST close on every exit path: the dump's writer goroutine blocks on Write
	// until drained, so an early return below (temp-file or copy error) that
	// abandons `data` unread would wedge that goroutine + leak the pg_dump child.
	defer data.Close()

	tmp, err := os.CreateTemp("", "evey-backup-*.sql")
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // best-effort cleanup
	defer tmp.Close()

	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(data, s.maxDumpBytes+1))
	if err != nil {
		return nil, fmt.Errorf("stream dump to temp: %w", err)
	}
	if written > s.maxDumpBytes {
		// Stored, this archive would be refused the day it is needed.
		return nil, fmt.Errorf("Service.CreateBackup: dump exceeds %d bytes: %w", s.maxDumpBytes, ErrDumpTooLarge)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: %w", err)
	}

	opts = append([]backup.BackupManifestOption{
		backup.WithBackupSHA256(hex.EncodeToString(h.Sum(nil))),
		backup.WithBackupSchemaVersion(schemaVersion),
	}, opts...)
	m, err := backup.NewBackupManifest(id.New("bk-"), s.version, tables, opts...)
	if err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: %w", err)
	}

	if err := s.store.Create(ctx, m, tmp); err != nil {
		return nil, fmt.Errorf("Service.CreateBackup: %w", err)
	}
	return m, nil
}

func (s *Service) ListBackups(ctx context.Context) ([]*backup.BackupManifest, error) {
	ctx, span := tracing.StartSpan(ctx, "app.backup.ListBackups")
	defer span.End()

	return s.store.List(ctx)
}

func (s *Service) GetBackup(ctx context.Context, backupID string) (*backup.BackupManifest, io.ReadCloser, error) {
	ctx, span := tracing.StartSpan(ctx, "app.backup.GetBackup")
	defer span.End()

	return s.store.Get(ctx, backupID)
}

func (s *Service) RestoreBackup(ctx context.Context, data io.Reader) error {
	ctx, span := tracing.StartSpan(ctx, "app.backup.RestoreBackup")
	defer span.End()
	if !s.opMu.TryLock() {
		return fmt.Errorf("restore: %w", ErrOperationInProgress)
	}
	defer s.opMu.Unlock()

	// Obtain the current schema version before extracting the archive so that
	// a dirty schema (failed migration) is caught immediately, before we spend
	// time decompressing a potentially large dump.
	currentSchemaVersion, err := s.dumper.CurrentSchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("restore: check current schema version: %w", err)
	}

	archive, extractErr := extractTarGz(data, s.maxDumpBytes)
	if extractErr != nil {
		// extractTarGz already wraps bad-input errors with ErrInvalidBackup and
		// a dump above the limit with ErrDumpTooLarge; IO errors (temp-file
		// creation) are plain and propagate as-is.
		return fmt.Errorf("restore: %w", extractErr)
	}
	defer os.Remove(archive.dumpPath) //nolint:errcheck

	if archive.manifest.DumpSHA256 == "" {
		return fmt.Errorf("restore: missing dump checksum in manifest: %w", ErrInvalidBackup)
	}
	if archive.dumpSHA256 != archive.manifest.DumpSHA256 {
		return fmt.Errorf("restore: dump integrity check failed (sha256 mismatch): %w", ErrInvalidBackup)
	}

	// Schema version guard. Backups created before this field was added carry an
	// empty SchemaVersion - skip the check rather than breaking existing backups.
	if archive.manifest.SchemaVersion == "" {
		slog.WarnContext(ctx, "restore: backup predates schema-version stamping, skipping schema check")
	} else if archive.manifest.SchemaVersion != currentSchemaVersion {
		return fmt.Errorf("restore: backup schema version %q does not match current schema %q; restore aborted to avoid corruption",
			archive.manifest.SchemaVersion, currentSchemaVersion)
	}

	// The tables are about to be replaced in one transaction with no way
	// back: the database as it stands goes to the store first, so a restore
	// of the wrong archive is undone by restoring this one. Without it the
	// restore does not run.
	safety, err := s.dumpToStore(ctx, currentSchemaVersion, backup.WithBackupReason(backup.ReasonPreRestore))
	if err != nil {
		return fmt.Errorf("restore: safety backup of the current database: %w", err)
	}
	slog.InfoContext(ctx, "restore: current database saved before the tables are replaced",
		slog.String("backup_id", safety.ID))

	f, err := os.Open(archive.dumpPath)
	if err != nil {
		return fmt.Errorf("restore: open dump temp file: %w", err)
	}
	defer f.Close()

	return s.dumper.RestoreTables(ctx, f)
}

func (s *Service) DeleteBackup(ctx context.Context, backupID string) error {
	ctx, span := tracing.StartSpan(ctx, "app.backup.DeleteBackup")
	defer span.End()

	return s.store.Delete(ctx, backupID)
}

// StartScheduler runs an initial CleanupOldBackups then enters the periodic
// loop. The optional `initDone` channel is closed once the initial cleanup
// has returned - tests pass it to deterministically wait for the goroutine
// to make progress instead of sleeping.
func (s *Service) StartScheduler(ctx context.Context, intervalHours, retentionDays int, initDone ...chan<- struct{}) {
	if intervalHours <= 0 {
		return
	}
	go func() {
		// Recovery is per tick: a recover around the loop would end the
		// schedule at its first panic, and a backup that silently stops
		// is its own outage.
		bgloop.Tick("backup.retention", func() {
			if err := s.CleanupOldBackups(ctx, retentionDays); err != nil {
				slog.WarnContext(ctx, "backup retention cleanup", slog.Any("err", err))
			}
		})
		for _, ch := range initDone {
			if ch != nil {
				close(ch)
			}
		}
		ticker := time.NewTicker(time.Duration(intervalHours) * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				bgloop.Tick("backup.schedule", func() { s.runScheduledBackupCycle(ctx, retentionDays) })
			}
		}
	}()
}

// runScheduledBackupCycle performs one scheduled backup pass: create a backup
// (which announces itself, backup.failed included), then run retention cleanup.
// Extracted from the ticker loop so the failure-notification path is unit-testable
// without waiting on the hour-scale ticker.
func (s *Service) runScheduledBackupCycle(ctx context.Context, retentionDays int) {
	if _, err := s.CreateBackup(ctx); err != nil {
		// CreateBackup already published backup.failed for alerting.
		// Nothing is deleted behind a failure: the retention would eat the
		// good backups one by one while no new one replaces them.
		slog.WarnContext(ctx, "scheduled backup failed", slog.Any("err", err))
		return
	}
	slog.Info("scheduled backup created")
	if err := s.CleanupOldBackups(ctx, retentionDays); err != nil {
		slog.WarnContext(ctx, "backup retention cleanup", slog.Any("err", err))
	}
}

// CleanupOldBackups deletes the backups older than retentionDays, but never the
// latest one: whatever its age, it is the only way back.
func (s *Service) CleanupOldBackups(ctx context.Context, retentionDays int) error {
	ctx, span := tracing.StartSpan(ctx, "app.backup.CleanupOldBackups")
	defer span.End()

	if retentionDays <= 0 {
		return nil
	}
	list, err := s.store.List(ctx)
	if err != nil {
		return fmt.Errorf("Service.CleanupOldBackups: %w", err)
	}
	var latest *backup.BackupManifest
	for _, m := range list {
		if latest == nil || m.CreatedAt.After(latest.CreatedAt) {
			latest = m
		}
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
	for _, m := range list {
		if m != latest && m.CreatedAt.Before(cutoff) {
			if delErr := s.store.Delete(ctx, m.ID); delErr != nil {
				return fmt.Errorf("delete backup %s: %w", m.ID, delErr)
			}
		}
	}
	return nil
}

type backupArchive struct {
	manifestJSON []byte
	manifest     *backup.BackupManifest
	dumpPath     string
	dumpSHA256   string
}

func extractTarGz(r io.Reader, maxDumpBytes int64) (*backupArchive, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("not a valid gzip archive: %w", ErrInvalidBackup)
	}
	defer func() {
		if closeErr := gz.Close(); closeErr != nil {
			slog.Debug("close gzip reader", slog.Any("err", closeErr))
		}
	}()

	tr := tar.NewReader(gz)
	a := &backupArchive{}

	for {
		hdr, tarErr := tr.Next()
		if tarErr == io.EOF {
			break
		}
		if tarErr != nil {
			return nil, fmt.Errorf("read tar: %w", ErrInvalidBackup)
		}
		switch hdr.Name {
		case "manifest.json":
			const maxManifest = 16 << 20 // 16 MiB - a real manifest is a few KB
			content, readErr := io.ReadAll(io.LimitReader(tr, maxManifest+1))
			if readErr != nil {
				return nil, fmt.Errorf("read tar entry %s: %w", hdr.Name, ErrInvalidBackup)
			}
			if len(content) > maxManifest {
				return nil, fmt.Errorf("manifest.json too large (> 16 MiB), refusing: %w", ErrInvalidBackup)
			}
			a.manifestJSON = content
		case "dump.sql":
			tmp, tmpErr := os.CreateTemp("", "evey-restore-*.sql")
			if tmpErr != nil {
				// OS-level temp file creation failure - internal error, not bad input.
				return nil, fmt.Errorf("create temp file for dump: %w", tmpErr)
			}
			h := sha256.New()
			// Bound the decompressed dump to guard against a gzip bomb (G110):
			// an upload that expands past the limit is refused rather than
			// left to fill the disk. A backup of this server never does, the
			// same limit holds when it is created.
			written, cpErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(tr, maxDumpBytes+1))
			if cpErr != nil {
				tmp.Close()
				os.Remove(tmp.Name()) //nolint:errcheck
				return nil, fmt.Errorf("read tar entry %s: %w", hdr.Name, ErrInvalidBackup)
			}
			if written > maxDumpBytes {
				tmp.Close()
				os.Remove(tmp.Name()) //nolint:errcheck
				return nil, fmt.Errorf("dump.sql exceeds %d bytes: %w", maxDumpBytes, ErrDumpTooLarge)
			}
			// The integrity SHA is computed from the stream, but the restore reads
			// it back from this file. A dropped Close error could leave the file
			// truncated (e.g. a deferred flush hitting ENOSPC) while the stream SHA
			// still matches the manifest - the corruption would pass the integrity
			// check. Fail closed so a non-persisted dump never reaches the database.
			if closeErr := tmp.Close(); closeErr != nil {
				os.Remove(tmp.Name()) //nolint:errcheck
				return nil, fmt.Errorf("flush temp dump file for restore: %w", closeErr)
			}
			a.dumpPath = tmp.Name()
			a.dumpSHA256 = hex.EncodeToString(h.Sum(nil))
		}
	}

	if a.manifestJSON == nil {
		if a.dumpPath != "" {
			os.Remove(a.dumpPath) //nolint:errcheck
		}
		return nil, fmt.Errorf("archive missing manifest.json: %w", ErrInvalidBackup)
	}
	if a.dumpPath == "" {
		return nil, fmt.Errorf("archive missing dump.sql: %w", ErrInvalidBackup)
	}

	var m backup.BackupManifest
	if err := json.Unmarshal(a.manifestJSON, &m); err != nil {
		os.Remove(a.dumpPath) //nolint:errcheck
		return nil, fmt.Errorf("parse manifest: %w", ErrInvalidBackup)
	}
	a.manifest = &m
	return a, nil
}
