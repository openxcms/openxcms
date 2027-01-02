package objstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

// On a full disk nothing is half kept: no object, no staged upload, and no
// temporary file is left, and the same bytes are stored once there is room.
func TestAFullDiskKeepsNothing(t *testing.T) {
	d, data := Dir{Root: t.TempDir()}, []byte(strings.Repeat("Declaración ñ 王 ", 20_000))
	t.Run("full", func(t *testing.T) {
		testenv.FullDisk(t, 200_000)
		if ref, err := d.Put(t.Context(), data); err == nil || ref != "" {
			t.Errorf("stored on a full disk as %q", ref)
		}
		if u, err := d.Stage(t.Context(), "zoë", "ñ.pdf", "application/pdf", data); err == nil || u.ID != "" {
			t.Errorf("staged on a full disk as %q", u.ID)
		}
	})
	_ = filepath.WalkDir(d.Root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			t.Errorf("left behind: %s %v", path, err)
		}
		return nil
	})
	if ref, err := d.Put(t.Context(), data); err != nil {
		t.Errorf("with room again: %v", err)
	} else if got, err := d.Get(t.Context(), ref); err != nil || string(got) != string(data) {
		t.Errorf("read back %d bytes: %v", len(got), err)
	}
}

// A staged file the disk cannot read is not a missing one: "add it again"
// would send the filer to do what they have already done.
func TestUnreadableIsNotMissing(t *testing.T) {
	d := Dir{Root: t.TempDir()}
	stage := func(broken string) Upload {
		u, err := d.Stage(t.Context(), "zoë", "ñ.pdf", "application/pdf", []byte("王"))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(d.stagingPath(u.ID), broken)
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil { // reading a folder fails
			t.Fatal(err)
		}
		return u
	}
	u := stage("upload.json")
	if _, err := d.Lookup(t.Context(), "zoë", u.ID); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("an unreadable record: %v", err)
	}
	u = stage("data")
	if _, _, err := d.Claim(t.Context(), "zoë", u.ID, u.SHA256); err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrMismatch) {
		t.Errorf("unreadable bytes: %v", err)
	}
	if err := os.Remove(filepath.Join(d.stagingPath(u.ID), "data")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Claim(t.Context(), "zoë", u.ID, u.SHA256); !errors.Is(err, ErrNotFound) {
		t.Errorf("bytes that are gone: %v", err)
	}
}
