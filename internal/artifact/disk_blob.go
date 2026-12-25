package artifact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const blobMaintenanceLock int64 = 88410302003
const blobMarkerName = ".aegis-blob-store-id"

var blobKeyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// DiskBlobStore stores immutable content-addressed objects under
// <Directory>/<first-two-hash-hex>/<sha256>.blob.
type DiskBlobStore struct{ Directory string }

type diskPreparedBlob struct {
	store      DiskBlobStore
	tempPath   string
	Key        string
	ByteLength int64
	SHA256     []byte
	finished   bool
}

func (b DiskBlobStore) Prepare(ctx context.Context, src io.Reader, max int64) (PreparedBlob, error) {
	if !filepath.IsAbs(b.Directory) || src == nil || max <= 0 {
		return nil, platform.ErrInvalid
	}
	if err := ensurePrivateDir(b.Directory); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(b.Directory, ".aegis-blob-tmp-")
	if err != nil {
		return nil, err
	}
	_ = f.Chmod(0600)
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	buf := make([]byte, streamChunkSize)
	var total int64
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		n, readErr := readChunk(src, buf)
		if n > 0 {
			total += int64(n)
			if total > max {
				return nil, platform.ErrInvalid
			}
			part := buf[:n]
			if _, err = f.Write(part); err != nil {
				return nil, err
			}
			_, _ = h.Write(part)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, classifyInputReadError(readErr)
		}
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	sum := h.Sum(nil)
	prepared := &diskPreparedBlob{store: b, tempPath: f.Name(), Key: hex.EncodeToString(sum), ByteLength: total, SHA256: sum}
	keep = true
	return prepared, nil
}

// Abort removes only a still-temporary file. Once Commit renames the object,
// callers must leave it for reconciliation if SQL commit outcome is uncertain.
func (p *diskPreparedBlob) Object() BlobObject {
	return BlobObject{Key: p.Key, ByteLength: p.ByteLength, SHA256: append([]byte(nil), p.SHA256...)}
}
func (p *diskPreparedBlob) Abort() {
	if p != nil && !p.finished {
		_ = os.Remove(p.tempPath)
		p.finished = true
	}
}

func (p *diskPreparedBlob) Commit() error {
	if p == nil || p.finished || !blobKeyPattern.MatchString(p.Key) {
		return platform.ErrInvalid
	}
	root := p.store.Directory
	if err := ensurePrivateDir(root); err != nil {
		return err
	}
	shard := filepath.Join(root, p.Key[:2])
	if _, err := os.Lstat(shard); errors.Is(err, os.ErrNotExist) {
		if err = os.Mkdir(shard, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := checkPrivateDir(shard); err != nil {
		return err
	}
	target := filepath.Join(shard, p.Key+".blob")
	if _, err := os.Lstat(target); err == nil {
		if err = (DiskBlobStore{Directory: root}).ReadTo(context.Background(), p.Key, p.ByteLength, p.SHA256, io.Discard); err == nil {
			_ = os.Remove(p.tempPath)
			p.finished = true
			if err = syncDir(shard); err != nil {
				return err
			}
			return syncDir(root)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(p.tempPath, target); err != nil {
		return err
	}
	p.finished = true
	if err := syncDir(shard); err != nil {
		return err
	}
	return syncDir(root)
}

func (b DiskBlobStore) ReadTo(ctx context.Context, key string, length int64, expected []byte, dst io.Writer) error {
	if dst == nil {
		return platform.ErrInvalid
	}
	if !blobKeyPattern.MatchString(key) || len(expected) != sha256.Size || hex.EncodeToString(expected) != key || length < 0 {
		return fmt.Errorf("%w: invalid immutable object reference", ErrIntegrity)
	}
	f, err := os.Open(filepath.Join(b.Directory, key[:2], key+".blob"))
	if errors.Is(err, os.ErrNotExist) {
		if rootErr := checkPrivateDir(b.Directory); rootErr != nil {
			return rootErr
		}
		return fmt.Errorf("%w: %w", ErrIntegrity, err)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != length {
		return fmt.Errorf("%w: external blob length mismatch", ErrIntegrity)
	}
	h := sha256.New()
	n, err := io.CopyN(h, ctxReader{ctx: ctx, r: f}, length)
	if err != nil && length > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
		return fmt.Errorf("%w: truncated object: %w", ErrIntegrity, err)
	}
	if err != nil && !(length == 0 && errors.Is(err, io.EOF)) {
		return err
	}
	if n != length || !equalBytes(h.Sum(nil), expected) || hex.EncodeToString(h.Sum(nil)) != key {
		return fmt.Errorf("%w: external blob checksum mismatch", ErrIntegrity)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if length == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	n, err = io.CopyN(dst, ctxReader{ctx: ctx, r: f}, length)
	if err != nil {
		return err
	}
	if n != length {
		return io.ErrUnexpectedEOF
	}
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	default:
		return r.r.Read(p)
	}
}

// OpenStore binds database metadata to one private, explicitly configured
// directory. The identity marker prevents a different or empty directory from
// being mistaken for the store containing committed blobs.
func OpenStore(ctx context.Context, db *sql.DB, dir string, maxBytes, projectBytes int64) (Store, error) {
	if db == nil {
		return Store{}, errors.New("artifact: nil database")
	}
	if maxBytes <= 0 {
		maxBytes = StreamMaxBytes
	}
	if projectBytes < 0 {
		return Store{}, platform.ErrInvalid
	}
	s := Store{DB: db, MaxBlobBytes: maxBytes, ProjectBlobBytes: projectBytes}
	if dir == "" {
		var refs int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM corec2_blob_inventory WHERE backend='file_sha256'`).Scan(&refs); err != nil {
			return Store{}, err
		}
		if refs > 0 {
			return Store{}, errors.New("artifact: external blob directory required by existing data")
		}
		return s, nil
	}
	if !filepath.IsAbs(dir) {
		return Store{}, errors.New("artifact: blob directory must be absolute")
	}
	if err := ensurePrivateDir(dir); err != nil {
		return Store{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Store{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, blobMaintenanceLock); err != nil {
		return Store{}, err
	}
	var id string
	if err = tx.QueryRowContext(ctx, `SELECT storage_id::text FROM artifact_blob_store_identity WHERE singleton`).Scan(&id); err != nil {
		return Store{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Store{}, err
	}
	marker := filepath.Join(dir, blobMarkerName)
	data, readErr := readPrivateMarker(marker)
	if readErr == nil {
		if strings.TrimSpace(string(data)) != id {
			return Store{}, errors.New("artifact: blob directory identity mismatch")
		}
	} else if errors.Is(readErr, os.ErrNotExist) {
		var refs int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM corec2_blob_inventory WHERE backend='file_sha256'`).Scan(&refs); err != nil {
			return Store{}, err
		}
		if refs > 0 || len(entries) > 0 {
			return Store{}, errors.New("artifact: refusing unmarked non-empty blob directory")
		}
		if err = writeMarker(dir, id); err != nil {
			return Store{}, err
		}
	} else {
		return Store{}, readErr
	}
	if err = tx.Commit(); err != nil {
		return Store{}, err
	}
	s.BlobDir = dir
	s.BlobStore = DiskBlobStore{Directory: dir}
	s.BlobStoreID = id
	return s, nil
}

type ReconcileReport struct {
	Mode          string   `json:"mode,omitempty"`
	PrunableFiles int      `json:"prunable_files"`
	PrunableBytes int64    `json:"prunable_bytes"`
	PrunablePaths []string `json:"prunable_paths,omitempty"`
	RemovedFiles  int      `json:"removed_files"`
	RemovedBytes  int64    `json:"removed_bytes"`
	Missing       int      `json:"missing"`
	Corrupt       int      `json:"corrupt"`
}

// CheckBlobs holds the exclusive maintenance lock to verify every database-
// referenced blob and inventory prunable temp/orphan files WITHOUT deleting any
// file on disk.
func (s Store) CheckBlobs(ctx context.Context) (ReconcileReport, error) {
	return s.reconcileBlobs(ctx, false)
}

// ReconcileBlobs holds the exclusive maintenance lock while removing only
// unreferenced files matching the managed object naming scheme and temp prefix.
func (s Store) ReconcileBlobs(ctx context.Context) (ReconcileReport, error) {
	return s.reconcileBlobs(ctx, true)
}

func (s Store) reconcileBlobs(ctx context.Context, prune bool) (ReconcileReport, error) {
	out := ReconcileReport{Mode: "check_only"}
	if prune {
		out.Mode = "prune"
	}
	if s.BlobDir == "" || s.BlobStoreID == "" {
		return out, errors.New("artifact: configured blob store required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, blobMaintenanceLock); err != nil {
		return out, err
	}
	data, err := readPrivateMarker(filepath.Join(s.BlobDir, blobMarkerName))
	if err != nil || strings.TrimSpace(string(data)) != s.BlobStoreID {
		return out, errors.New("artifact: blob directory identity mismatch")
	}
	rows, err := tx.QueryContext(ctx, `SELECT storage_key,byte_length,sha256,version_sha256 FROM corec2_blob_inventory WHERE backend='file_sha256' ORDER BY storage_key`)
	if err != nil {
		return out, err
	}
	refs := map[string]struct{}{}
	if s.BlobStore == nil {
		return out, errors.New("artifact: external blob store is not configured")
	}
	for rows.Next() {
		var key string
		var length int64
		var sum, versionSum []byte
		if err = rows.Scan(&key, &length, &sum, &versionSum); err != nil {
			rows.Close()
			return out, err
		}
		refs[key] = struct{}{}
		if !equalBytes(sum, versionSum) {
			out.Corrupt++
			continue
		}
		if err = s.BlobStore.ReadTo(ctx, key, length, sum, io.Discard); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				out.Missing++
			} else {
				out.Corrupt++
			}
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	recordPrunable := func(path string, size int64) error {
		out.PrunableFiles++
		out.PrunableBytes += size
		if rel, rErr := filepath.Rel(s.BlobDir, path); rErr == nil && len(out.PrunablePaths) < 50 {
			out.PrunablePaths = append(out.PrunablePaths, filepath.ToSlash(rel))
		}
		if !prune {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		out.RemovedFiles++
		out.RemovedBytes += size
		return nil
	}
	err = filepath.WalkDir(s.BlobDir, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if path == s.BlobDir {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".aegis-blob-tmp-") {
			info, e := d.Info()
			if e != nil {
				return e
			}
			return recordPrunable(path, info.Size())
		}
		if len(name) != 69 || !strings.HasSuffix(name, ".blob") {
			return nil
		}
		key := strings.TrimSuffix(name, ".blob")
		if !blobKeyPattern.MatchString(key) || filepath.Base(filepath.Dir(path)) != key[:2] {
			return nil
		}
		if _, ok := refs[key]; ok {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		return recordPrunable(path, info.Size())
	})
	if err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return out, nil
}

// WithExclusiveBlobLock coordinates a consistent database-plus-directory
// backup/restore operation. Keep fn synchronous and perform both sides of the
// operation before it returns; all external writers use the conflicting
// shared transaction lock on the same key.
func WithExclusiveBlobLock(ctx context.Context, db *sql.DB, fn func() error) error {
	if db == nil || fn == nil {
		return platform.ErrInvalid
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, blobMaintenanceLock); err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, blobMaintenanceLock)
	}()
	return fn()
}

func streamToDisk(ctx context.Context, tx *sql.Tx, s Store, project, id, material int64, name string, version int64, filename string, src io.Reader, max int64) (Metadata, error) {
	obj, err := s.PutBlobTx(ctx, tx, project, src, max)
	if err != nil {
		return Metadata{}, err
	}
	var at time.Time
	if err = tx.QueryRowContext(ctx, `INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES($1,$2,$3,$4,NULL,$5) RETURNING created_at`, project, id, version, filename, obj.SHA256).Scan(&at); err != nil {
		return Metadata{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO artifact_blob_versions(project_id,artifact_id,version,byte_length,sha256,backend,storage_key) VALUES($1,$2,$3,$4,$5,'file_sha256',$6)`, project, id, version, obj.ByteLength, obj.SHA256, obj.Key); err != nil {
		return Metadata{}, err
	}
	return Metadata{ID: id, ProjectID: project, MaterialID: material, Name: name, Filename: filename, Version: version, SHA256: obj.Key, ByteLength: int(obj.ByteLength), CreatedAt: at, StorageBackend: "file_sha256", StorageKey: obj.Key}, nil
}

// PutBlobTx publishes verified content under shared maintenance and project
// quota locks. The caller registers the authorization-scoped manifest in this
// transaction. Reconciliation removes objects left by an aborted transaction.
func (s Store) PutBlobTx(ctx context.Context, tx *sql.Tx, project int64, src io.Reader, max int64) (BlobObject, error) {
	if project <= 0 || tx == nil || src == nil || max <= 0 {
		return BlobObject{}, platform.ErrInvalid
	}
	if s.MaxBlobBytes > 0 && max > s.MaxBlobBytes {
		max = s.MaxBlobBytes
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, blobMaintenanceLock); err != nil {
		return BlobObject{}, err
	}
	quotaKey := fmt.Sprintf("aegis:blob-quota:%d", project)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, quotaKey); err != nil {
		return BlobObject{}, err
	}
	if s.ProjectBlobBytes > 0 {
		var used int64
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(byte_length),0) FROM corec2_blob_inventory WHERE project_id=$1`, project).Scan(&used); err != nil {
			return BlobObject{}, err
		}
		remaining := s.ProjectBlobBytes - used
		if remaining <= 0 {
			return BlobObject{}, platform.ErrInvalid
		}
		if max > remaining {
			max = remaining
		}
	}
	if s.BlobStore == nil {
		return BlobObject{}, errors.New("artifact: external blob store is not configured")
	}
	prepared, err := s.BlobStore.Prepare(ctx, src, max)
	if err != nil {
		return BlobObject{}, err
	}
	defer prepared.Abort()
	obj := prepared.Object()
	if obj.ByteLength < 0 || obj.ByteLength > max || !blobKeyPattern.MatchString(obj.Key) || len(obj.SHA256) != sha256.Size || hex.EncodeToString(obj.SHA256) != obj.Key {
		return BlobObject{}, errors.New("artifact: invalid prepared blob metadata")
	}
	if err = prepared.Commit(); err != nil {
		return BlobObject{}, err
	}
	return obj, nil
}

func ensurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return checkPrivateDir(path)
}
func checkPrivateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("artifact: blob directory must be a private non-symlink directory")
	}
	return nil
}
func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func writeMarker(dir, id string) error {
	f, err := os.CreateTemp(dir, ".aegis-marker-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.WriteString(id + "\n"); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, filepath.Join(dir, blobMarkerName)); err != nil {
		return err
	}
	return syncDir(dir)
}
func readPrivateMarker(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("artifact: blob identity marker must be a private regular file")
	}
	return os.ReadFile(path)
}
