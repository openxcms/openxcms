// Package objstore keeps document bytes outside PostgreSQL, write-once and
// addressed by SHA-256 (AGENTS.md: document bytes live in object storage
// with object lock). Store is the interface the processor and API use;
// Dir is the development implementation, a directory where each object is
// written once, read-only, and checked against its digest on every read.
// Production uses an object store with object lock (WORM) behind the same
// interface.
//
// Staging holds uploads before the filing that uses them (ADR 0020). An
// upload is the uploader's until a filing claims it or it expires.
package objstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Ref names a stored object: "sha256:<hex>".
type Ref string

// Digest is the object's SHA-256, in hex.
func (r Ref) Digest() string { return string(r)[len("sha256:"):] }

// Store keeps document bytes, write-once.
type Store interface {
	// Put stores data and returns its reference. Storing the same bytes
	// again returns the same reference.
	Put(ctx context.Context, data []byte) (Ref, error)
	// Get returns an object's bytes, verified against its digest.
	Get(ctx context.Context, ref Ref) ([]byte, error)
}

// Upload is a staged attachment.
type Upload struct {
	ID        string    `json:"uploadId"`
	Owner     string    `json:"owner"`
	Name      string    `json:"name"`
	MediaType string    `json:"mediaType"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	At        time.Time `json:"at"`
}

// Staging holds uploads until a filing claims them.
type Staging interface {
	Stage(ctx context.Context, owner, name, mediaType string, data []byte) (Upload, error)
	// Lookup returns a staged upload's record, for its owner only.
	Lookup(ctx context.Context, owner, id string) (Upload, error)
	// Claim checks that an upload is the owner's, unexpired, and has the
	// digest the filer verified, then stores its bytes and returns their
	// reference. It does not remove the upload: Release does, once the
	// filing has committed.
	Claim(ctx context.Context, owner, id, sha string) (Upload, Ref, error)
	Release(ctx context.Context, id string) error
}

var (
	ErrNotFound = errors.New("objstore: no such object")
	ErrMismatch = errors.New("objstore: the bytes do not match their digest")
	reHex       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reUpload    = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

// UploadTTL is how long an unclaimed upload is kept.
const UploadTTL = 24 * time.Hour

// Dir is a Store and Staging in a local directory, for development.
type Dir struct {
	Root string
	Now  func() time.Time
}

func (d Dir) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Dir) objectPath(digest string) string {
	return filepath.Join(d.Root, "sha256", digest[:2], digest[2:])
}

func (d Dir) Put(_ context.Context, data []byte) (Ref, error) {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	p := d.objectPath(digest)
	if existing, err := os.ReadFile(p); err == nil {
		if !bytes.Equal(existing, data) {
			return "", fmt.Errorf("%w: %s", ErrMismatch, p)
		}
		return Ref("sha256:" + digest), nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".put-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(data)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr, os.Chmod(tmp.Name(), 0o400)); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	// Link, not rename: an object that appeared meanwhile is never replaced.
	if err := os.Link(tmp.Name(), p); err != nil && !errors.Is(err, fs.ErrExist) {
		os.Remove(tmp.Name())
		return "", err
	}
	os.Remove(tmp.Name())
	return Ref("sha256:" + digest), nil
}

func (d Dir) Get(_ context.Context, ref Ref) ([]byte, error) {
	if len(ref) != len("sha256:")+64 || !reHex.MatchString(ref.Digest()) {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(d.objectPath(ref.Digest()))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ref.Digest() {
		return nil, ErrMismatch
	}
	return data, nil
}

func (d Dir) stagingPath(id string) string { return filepath.Join(d.Root, "staging", id) }

func (d Dir) Stage(ctx context.Context, owner, name, mediaType string, data []byte) (Upload, error) {
	sum := sha256.Sum256(data)
	u := Upload{ID: rand.Text(), Owner: owner, Name: name, MediaType: mediaType, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), At: d.now()}
	dir := d.stagingPath(u.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Upload{}, err
	}
	meta, _ := json.Marshal(u)
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "data"), data, 0o600), os.WriteFile(filepath.Join(dir, "upload.json"), meta, 0o600)); err != nil {
		os.RemoveAll(dir)
		return Upload{}, err
	}
	return u, nil
}

func (d Dir) Lookup(_ context.Context, owner, id string) (Upload, error) {
	if !reUpload.MatchString(id) {
		return Upload{}, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(d.stagingPath(id), "upload.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return Upload{}, ErrNotFound
	} else if err != nil {
		return Upload{}, err // the disk's trouble, not a file the user must send again
	}
	var u Upload
	if json.Unmarshal(b, &u) != nil || u.Owner != owner || d.now().Sub(u.At) > UploadTTL {
		return Upload{}, ErrNotFound
	}
	return u, nil
}

func (d Dir) Claim(ctx context.Context, owner, id, sha string) (Upload, Ref, error) {
	u, err := d.Lookup(ctx, owner, id)
	if err != nil {
		return Upload{}, "", err
	}
	if u.SHA256 != sha {
		return Upload{}, "", ErrMismatch
	}
	data, err := os.ReadFile(filepath.Join(d.stagingPath(id), "data"))
	if errors.Is(err, fs.ErrNotExist) {
		return Upload{}, "", ErrNotFound
	} else if err != nil {
		return Upload{}, "", err
	}
	ref, err := d.Put(ctx, data)
	if err != nil {
		return Upload{}, "", err
	}
	if ref.Digest() != sha { // the staged bytes changed after staging
		return Upload{}, "", ErrMismatch
	}
	return u, ref, nil
}

func (d Dir) Release(_ context.Context, id string) error {
	if !reUpload.MatchString(id) {
		return nil
	}
	return os.RemoveAll(d.stagingPath(id))
}
