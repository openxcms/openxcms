// Package migrate applies a migration set to a database: the primary, the
// queue database, an annotation database, the public replica (ADR 0040),
// the configuration database (ADR 0041), or the development seed. Each set
// is a directory of *.sql files applied in file-name order, each in its own
// transaction, and recorded with its SHA-256 in schema_migration. A file
// already applied is skipped; one that changed after it was applied stops
// the run, because a migration is never edited once it has run anywhere.
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Sets are the migration sets, by name, as directories under migrations/.
var Sets = []string{"primary", "queue", "annotation", "public", "config", "dev-seed"}

// File is one migration of a set.
type File struct {
	Name, SQL, SHA256 string
}

// Load reads a set's files in order.
func Load(fsys fs.FS, set string) ([]File, error) {
	names, err := fs.Glob(fsys, path.Join(set, "*.sql"))
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("migrate: no migrations in %s", set)
	}
	sort.Strings(names)
	files := make([]File, 0, len(names))
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		files = append(files, File{Name: path.Base(n), SQL: string(b), SHA256: hex.EncodeToString(sum[:])})
	}
	return files, nil
}

// Result reports what Apply did.
type Result struct {
	Applied, Skipped []string
}

// Apply runs a set's files that the database has not recorded yet. The set
// name is recorded with each file, so one database can hold several sets
// (the primary takes primary, then dev-seed). The development seed is
// refused unless OPENXCMS_ENV is DEV.
func Apply(ctx context.Context, conn *pgx.Conn, fsys fs.FS, set string) (Result, error) {
	var res Result
	if set == "dev-seed" && os.Getenv("OPENXCMS_ENV") != "DEV" {
		return res, errors.New("migrate: the dev-seed set is applied only when OPENXCMS_ENV=DEV")
	}
	files, err := Load(fsys, set)
	if err != nil {
		return res, err
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
	    set_name   text        NOT NULL,
	    file_name  text        NOT NULL,
	    sha256     text        NOT NULL,
	    applied_at timestamptz NOT NULL DEFAULT now(),
	    PRIMARY KEY (set_name, file_name))`); err != nil {
		return res, err
	}
	for _, f := range files {
		var recorded string
		err := conn.QueryRow(ctx, `SELECT sha256 FROM schema_migration WHERE set_name = $1 AND file_name = $2`, set, f.Name).Scan(&recorded)
		switch {
		case err == nil && recorded == f.SHA256:
			res.Skipped = append(res.Skipped, f.Name)
			continue
		case err == nil:
			return res, fmt.Errorf("migrate: %s/%s changed after it was applied; add a new migration instead", set, f.Name)
		case !errors.Is(err, pgx.ErrNoRows):
			return res, err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(ctx, f.SQL); err != nil {
			_ = tx.Rollback(ctx)
			return res, fmt.Errorf("migrate: %s/%s: %w", set, f.Name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migration (set_name, file_name, sha256) VALUES ($1, $2, $3)`, set, f.Name, f.SHA256); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		if err := tx.Commit(ctx); err != nil {
			return res, err
		}
		res.Applied = append(res.Applied, f.Name)
	}
	return res, nil
}

// Dir is the migrations directory as a file system, for the command line and
// for tests run from a package directory.
func Dir(root string) fs.FS { return os.DirFS(path.Join(strings.TrimRight(root, "/"), "migrations")) }
