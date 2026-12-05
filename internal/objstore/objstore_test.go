package objstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Objects are written once, named by digest, and checked on every read.
func TestStoreIsWriteOnceAndVerified(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	ref, err := d.Put(ctx, []byte("fictional declaration"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := d.Put(ctx, []byte("fictional declaration"))
	if err != nil || again != ref {
		t.Fatalf("same bytes, another ref: %s %v", again, err)
	}
	if b, err := d.Get(ctx, ref); err != nil || string(b) != "fictional declaration" {
		t.Fatalf("get: %q %v", b, err)
	}
	p := d.objectPath(ref.Digest())
	if fi, _ := os.Stat(p); fi.Mode().Perm()&0o222 != 0 {
		t.Errorf("object is writable: %v", fi.Mode())
	}
	// Bytes changed behind the store's back are refused.
	os.Chmod(p, 0o600)
	os.WriteFile(p, []byte("tampered"), 0o600)
	if _, err := d.Get(ctx, ref); !errors.Is(err, ErrMismatch) {
		t.Errorf("tampered object read: %v", err)
	}
	for _, bad := range []Ref{"", "sha256:../../etc/passwd", Ref("sha256:" + filepath.Join("..", "x"))} {
		if _, err := d.Get(ctx, bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// A staged upload is its owner's, until it expires; claiming checks the
// digest the filer verified and stores the bytes.
func TestStaging(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	d := Dir{Root: t.TempDir(), Now: func() time.Time { return now }}
	up, err := d.Stage(ctx, "celia", "statement.pdf", "application/pdf", []byte("%PDF-1.7 fictional"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Lookup(ctx, "rosa", up.ID); !errors.Is(err, ErrNotFound) {
		t.Error("another user sees the upload")
	}
	if _, _, err := d.Claim(ctx, "celia", up.ID, "00"+up.SHA256[2:]); !errors.Is(err, ErrMismatch) {
		t.Errorf("wrong digest: %v", err)
	}
	u, ref, err := d.Claim(ctx, "celia", up.ID, up.SHA256)
	if err != nil || ref.Digest() != up.SHA256 || u.Name != "statement.pdf" {
		t.Fatalf("claim: %+v %s %v", u, ref, err)
	}
	if b, _ := d.Get(ctx, ref); string(b) != "%PDF-1.7 fictional" {
		t.Error("claimed bytes not stored")
	}
	if err := d.Release(ctx, up.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Lookup(ctx, "celia", up.ID); !errors.Is(err, ErrNotFound) {
		t.Error("released upload still staged")
	}
	old, _ := d.Stage(ctx, "celia", "old.pdf", "application/pdf", []byte("%PDF old"))
	now = now.Add(UploadTTL + time.Minute)
	if _, err := d.Lookup(ctx, "celia", old.ID); !errors.Is(err, ErrNotFound) {
		t.Error("an expired upload is still offered")
	}
	if _, err := d.Lookup(ctx, "celia", "../../etc"); !errors.Is(err, ErrNotFound) {
		t.Error("a path was accepted as an upload ID")
	}
}
