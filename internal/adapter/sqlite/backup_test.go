package sqlite

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oswaldoaquinas/go-income-mgr/internal/core/backup"
)

func openAt(t *testing.T, path string) *Backup {
	t.Helper()
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewBackup(db, path)
}

func TestRestoreReplacesTheDataAndKeepsTheOldOne(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	source := openAt(t, filepath.Join(dir, "source.db"))
	if _, err := source.db.Exec("INSERT INTO accounts (id, name, kind, currency, amount_minor, updated_at) VALUES ('a', 'BCP', 'bank', 'PEN', 100, '2026-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	var snapshot bytes.Buffer
	if err := source.Export(ctx, &snapshot); err != nil {
		t.Fatalf("export: %v", err)
	}

	target := openAt(t, filepath.Join(dir, "income.db"))
	if _, err := target.db.Exec("INSERT INTO accounts (id, name, kind, currency, amount_minor, updated_at) VALUES ('old', 'Viejo', 'bank', 'PEN', 5, '2026-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	if err := target.Restore(ctx, &snapshot); err != nil {
		t.Fatalf("restore: %v", err)
	}

	var name string
	if err := target.db.QueryRow("SELECT name FROM accounts").Scan(&name); err != nil || name != "BCP" {
		t.Fatalf("accounts after restore: %q, %v", name, err)
	}
	if n := count(t, target.db, "accounts"); n != 1 {
		t.Fatalf("accounts = %d, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "income.db.before-restore")); err != nil {
		t.Fatalf("the previous database was not kept: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "income.db.*-[0-9]*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	// The connection works normally afterwards, with foreign keys enforced again.
	if _, err := target.db.Exec("INSERT INTO transfers (id, from_account_id, to_account_id, currency, amount_minor, description, transferred_on, created_at) VALUES ('t', 'a', 'nope', 'PEN', 1, '', '2026-01-01', '2026-01-01T00:00:00Z')"); err == nil {
		t.Fatal("foreign keys are not enforced after the restore")
	}
}

func TestRestoreRejectsOtherFilesAndChangesNothing(t *testing.T) {
	dir := t.TempDir()
	target := openAt(t, filepath.Join(dir, "income.db"))
	if _, err := target.db.Exec("INSERT INTO accounts (id, name, kind, currency, amount_minor, updated_at) VALUES ('old', 'Viejo', 'bank', 'PEN', 5, '2026-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	err := target.Restore(context.Background(), strings.NewReader("hello"))
	if !errors.Is(err, backup.ErrInvalid) {
		t.Fatalf("err = %v, want backup.ErrInvalid", err)
	}
	if n := count(t, target.db, "accounts"); n != 1 {
		t.Fatalf("accounts = %d: a rejected file changed the data", n)
	}
}
