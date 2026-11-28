package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/backup"
)

// maxBackupBytes bounds an uploaded backup.
const maxBackupBytes = 256 << 20

// Backup exports the database as a single consistent file and replaces its contents from another
// one, while the application keeps running.
type Backup struct {
	db   *sql.DB
	path string
}

// NewBackup works on the database opened from path. Its temporary files and the safety copy of a
// restore are written next to it.
func NewBackup(db *sql.DB, path string) *Backup { return &Backup{db: db, path: path} }

// Export writes a snapshot of the database to w. The file is built with VACUUM INTO because the
// database is in WAL mode, so copying income.db alone would lose what is still in the WAL.
func (b *Backup) Export(ctx context.Context, w io.Writer) error {
	tmp, err := b.tempPath("export")
	if err != nil {
		return err
	}
	defer removeDB(tmp)
	if _, err := b.db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return fmt.Errorf("snapshot the database: %w", err)
	}
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// Restore replaces everything in the database with the contents of the Quri database read from r.
// The file is checked first, and the replacement is a single transaction: it either completes or
// leaves the data as it was. The previous contents are kept as <database>.before-restore.
func (b *Backup) Restore(ctx context.Context, r io.Reader) error {
	tmp, err := b.tempPath("restore")
	if err != nil {
		return err
	}
	defer removeDB(tmp)
	if err := receive(r, tmp); err != nil {
		return err
	}
	if err := verify(ctx, tmp); err != nil {
		return fmt.Errorf("%w: %v", backup.ErrInvalid, err)
	}

	// VACUUM INTO refuses to overwrite.
	keep := b.path + ".before-restore"
	removeDB(keep)
	if _, err := b.db.ExecContext(ctx, "VACUUM INTO ?", keep); err != nil {
		return fmt.Errorf("keep the current database: %w", err)
	}
	return replaceContents(ctx, b.db, tmp)
}

func (b *Backup) tempPath(kind string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(b.path), filepath.Base(b.path)+"."+kind+"-*")
	if err != nil {
		return "", fmt.Errorf("temporary file: %w", err)
	}
	name := f.Name()
	_ = f.Close()
	// VACUUM INTO needs a file that does not exist; receive recreates it.
	_ = os.Remove(name)
	return name, nil
}

func removeDB(path string) {
	for _, ext := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(path + ext)
	}
}

func receive(r io.Reader, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxBackupBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n > maxBackupBytes {
		return fmt.Errorf("%w: pesa más de %d MB", backup.ErrInvalid, maxBackupBytes>>20)
	}
	return nil
}

// verify checks that path is an intact Quri database and brings it to the schema of this
// version (it modifies the file, which is why Restore works on a private copy).
func verify(ctx context.Context, path string) error {
	raw, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	var check string
	err = raw.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check)
	if err == nil && check != "ok" {
		err = errors.New(check)
	}
	if err == nil {
		var n int
		err = raw.QueryRowContext(ctx, "SELECT count(*) FROM goose_db_version").Scan(&n)
		if err == nil {
			err = raw.QueryRowContext(ctx, "SELECT count(*) FROM incomes").Scan(&n)
		}
	}
	_ = raw.Close()
	if err != nil {
		return err
	}

	db, err := Open(ctx, path)
	if err != nil {
		return err
	}
	return db.Close()
}

// replaceContents copies every table of the database at src into db, replacing its rows. Both
// have the same schema (src was migrated by verify). Foreign keys are off only while copying and
// checked before the commit.
func replaceContents(ctx context.Context, db *sql.DB, src string) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() {
		if _, e := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); e != nil && err == nil {
			err = e
		}
	}()
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS incoming", src); err != nil {
		return fmt.Errorf("open the backup: %w", err)
	}
	defer func() {
		if _, e := conn.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE incoming"); e != nil && err == nil {
			err = e
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	tables, err := stringsFrom(ctx, tx, "SELECT name FROM main.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		return err
	}
	for _, table := range tables {
		cols, err := stringsFrom(ctx, tx, "SELECT name FROM pragma_table_info(?, 'main')", table)
		if err != nil {
			return err
		}
		list := quoteList(cols)
		q := quote(table)
		if _, err := tx.ExecContext(ctx, "DELETE FROM main."+q); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO main.%s (%s) SELECT %s FROM incoming.%s", q, list, list, q)); err != nil {
			return fmt.Errorf("copy %s: %w", table, err)
		}
	}

	var violations int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil {
		return err
	}
	if violations > 0 {
		return fmt.Errorf("%w: hay %d filas con referencias rotas", backup.ErrInvalid, violations)
	}
	return tx.Commit()
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func stringsFrom(ctx context.Context, q queryer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func quote(ident string) string { return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"` }

func quoteList(idents []string) string {
	q := make([]string, len(idents))
	for i, s := range idents {
		q[i] = quote(s)
	}
	return strings.Join(q, ", ")
}
