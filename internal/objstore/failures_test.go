package objstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A store whose folders cannot be made says so. It never answers with a
// reference to bytes it does not hold.
func TestStoreOnABrokenDisk(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "not-a-folder")
	write(t, file, "x")
	d := Dir{Root: file}
	if ref, err := d.Put(ctx, []byte("Petición")); err == nil || ref != "" {
		t.Errorf("stored under a file: %q %v", ref, err)
	}
	if u, err := d.Stage(ctx, "a", "n.pdf", "application/pdf", []byte("x")); err == nil || u.ID != "" {
		t.Errorf("staged under a file: %+v %v", u, err)
	}

	d = Dir{Root: t.TempDir()}
	data := []byte("Declaración de Zoë\x00\xff")
	ref, err := d.Put(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	p := d.objectPath(ref.Digest())
	// The object's place taken by a folder: reading is an error, not "missing".
	if err := errors.Join(os.Remove(p), os.Mkdir(p, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Get(ctx, ref); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("an unreadable object: %v", err)
	}
	// Bytes changed on disk are neither served nor accepted as the same.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	write(t, p, "Declaracion de Zoe")
	if _, err := d.Get(ctx, ref); !errors.Is(err, ErrMismatch) {
		t.Errorf("changed bytes were served: %v", err)
	}
	if _, err := d.Put(ctx, data); !errors.Is(err, ErrMismatch) {
		t.Errorf("changed bytes were taken for the document: %v", err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, []byte("Declaracion de Zoe")) {
		t.Error("the changed object was replaced, which would hide the change")
	}
}

func TestReferencesThatNameNothing(t *testing.T) {
	d := Dir{Root: t.TempDir()}
	digest := strings.Repeat("a", 64)
	for _, ref := range []Ref{"", "sha256:", Ref("sha256:" + digest), Ref("sha256:" + strings.Repeat("A", 64)), Ref("sha256:" + digest + "a"),
		Ref("sha256:../../../../etc/passwd" + strings.Repeat("a", 41)), Ref("sha256:" + strings.Repeat("é", 32)), Ref("sha512:" + digest)} {
		if _, err := d.Get(context.Background(), ref); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", ref, err)
		}
	}
}

func TestStagedFilesThatChanged(t *testing.T) {
	ctx, now := context.Background(), time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)
	d := Dir{Root: t.TempDir(), Now: func() time.Time { return now }}
	stage := func(body string) Upload {
		u, err := d.Stage(ctx, "rosa", "Poder notarial.pdf", "application/pdf", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	u := stage("one")
	if _, _, err := d.Claim(ctx, "daniel", u.ID, u.SHA256); !errors.Is(err, ErrNotFound) {
		t.Errorf("another person's upload: %v", err)
	}
	if _, _, err := d.Claim(ctx, "rosa", u.ID, strings.Repeat("0", 64)); !errors.Is(err, ErrMismatch) {
		t.Errorf("another file's digest: %v", err)
	}
	write(t, filepath.Join(d.stagingPath(u.ID), "data"), "two")
	if _, ref, err := d.Claim(ctx, "rosa", u.ID, u.SHA256); !errors.Is(err, ErrMismatch) || ref != "" {
		t.Errorf("bytes changed after staging: %q %v", ref, err)
	}
	if err := os.Remove(filepath.Join(d.stagingPath(u.ID), "data")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Claim(ctx, "rosa", u.ID, u.SHA256); !errors.Is(err, ErrNotFound) {
		t.Errorf("staged bytes gone: %v", err)
	}
	write(t, filepath.Join(d.stagingPath(u.ID), "upload.json"), `{"owner":"rosa"`)
	if _, err := d.Lookup(ctx, "rosa", u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a damaged record: %v", err)
	}
	// A store that cannot take the object keeps the upload unclaimed.
	v := stage("three")
	write(t, filepath.Join(d.Root, "sha256", v.SHA256[:2]), "a file where the folder goes")
	if _, _, err := d.Claim(ctx, "rosa", v.ID, v.SHA256); err == nil {
		t.Error("claimed without storing")
	}
	now = now.Add(UploadTTL + time.Second)
	if _, err := d.Lookup(ctx, "rosa", v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("an old upload: %v", err)
	}
	for _, id := range []string{"", "..", "../sha256", "a/b", v.ID + "\n", strings.ToLower(v.ID)} {
		if err := d.Release(ctx, id); err != nil {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := d.Lookup(ctx, "rosa", id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := os.Stat(d.stagingPath(v.ID)); err != nil {
		t.Error("a malformed ID released another upload")
	}
	if err := d.Release(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.stagingPath(v.ID)); !os.IsNotExist(err) {
		t.Error("a released upload is still there")
	}
}
