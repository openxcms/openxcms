package migrate

import (
	"testing"
	"testing/fstest"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestMigrationFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"primary/0010_b.sql": {Data: []byte("abc")}, "primary/0002_a.sql": {Data: []byte("")},
		"primary/readme.md": {Data: []byte("x")}, "primary/old/0001_z.sql": {Data: []byte("x")}, "queue/0001_q.sql": {Data: []byte("x")},
		"broken/0001_d.sql/x": {Data: []byte("x")},
	}
	t.Run("in the order of their names, from one folder", func(t *testing.T) {
		got, err := Load(fsys, "primary")
		if err != nil || len(got) != 2 || got[0].Name != "0002_a.sql" || got[1].Name != "0010_b.sql" {
			t.Fatalf("%+v %v", got, err)
		}
		if got[1].SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || got[1].SQL != "abc" || got[0].SHA256 != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			t.Errorf("%+v", got)
		}
	})
	for name, set := range map[string]string{"a set that is not there": "annotation", "a set whose name is a broken pattern": "pri[mary", "a folder named like a file": "broken"} {
		t.Run(name, func(t *testing.T) {
			if got, err := Load(fsys, set); err == nil {
				t.Errorf("%+v", got)
			}
		})
	}
	t.Run("the repository's own sets", func(t *testing.T) {
		for _, set := range []string{"primary", "queue", "annotation", "public", "config", "dev-seed"} {
			if got, err := Load(Dir("../../"), set); err != nil || got[0].Name[:4] > got[len(got)-1].Name[:4] {
				t.Errorf("%s: %v", set, err)
			}
		}
	})
}
