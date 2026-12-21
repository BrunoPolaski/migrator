package migrator

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/lib/pq"
)

type fakeState struct {
	mu        sync.Mutex
	applied   []string
	pending   []string
	failOn    string
	commitErr error
	commits   int
	rollbacks int
}

type fakeDriver struct{ st *fakeState }

func (d fakeDriver) Open(string) (driver.Conn, error) { return &fakeConn{st: d.st}, nil }

type fakeConn struct {
	st *fakeState
	tx []string
}

func (c *fakeConn) Prepare(q string) (driver.Stmt, error) { return &fakeStmt{c: c, q: q}, nil }
func (c *fakeConn) Close() error                          { return nil }
func (c *fakeConn) Begin() (driver.Tx, error) {
	c.tx = nil
	return c, nil
}
func (c *fakeConn) Commit() error {
	c.st.mu.Lock()
	defer c.st.mu.Unlock()
	if c.st.commitErr != nil {
		return c.st.commitErr
	}
	c.st.commits++
	c.st.applied = append(c.st.applied, c.tx...)
	c.tx = nil
	return nil
}
func (c *fakeConn) Rollback() error {
	c.st.mu.Lock()
	defer c.st.mu.Unlock()
	c.st.rollbacks++
	c.tx = nil
	return nil
}

type fakeStmt struct {
	c *fakeConn
	q string
}

func (s *fakeStmt) Close() error  { return nil }
func (s *fakeStmt) NumInput() int { return -1 }
func (s *fakeStmt) Exec(args []driver.Value) (driver.Result, error) {
	if s.c.st.failOn != "" && strings.Contains(s.q, s.c.st.failOn) {
		return nil, errors.New("syntax error")
	}
	if strings.HasPrefix(s.q, "INSERT INTO migrations") {
		s.c.tx = append(s.c.tx, args[0].(string))
	}
	return driver.RowsAffected(1), nil
}
func (s *fakeStmt) Query(args []driver.Value) (driver.Rows, error) {
	s.c.st.mu.Lock()
	defer s.c.st.mu.Unlock()
	return &fakeRows{names: append([]string(nil), s.c.st.applied...)}, nil
}

type fakeRows struct {
	names []string
	i     int
}

func (r *fakeRows) Columns() []string { return []string{"name"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= len(r.names) {
		return io.EOF
	}
	dest[0] = r.names[r.i]
	r.i++
	return nil
}

var driverSeq int

func setup(t *testing.T, st *fakeState, files map[string]string) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path = dir
	driverSeq++
	name := "fake" + strings.Repeat("x", driverSeq)
	sql.Register(name, fakeDriver{st})
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrationUpCommits(t *testing.T) {
	os.Args = []string{"x", "migration-up"}
	st := &fakeState{}
	db := setup(t, st, map[string]string{"1_a_up.sql": "SELECT 1", "2_b_up.sql": "SELECT 2"})

	migrationUp(db)

	if st.commits != 1 || len(st.applied) != 2 {
		t.Fatalf("commits=%d applied=%v", st.commits, st.applied)
	}
}

func TestMigrationUpRollsBackOnFailure(t *testing.T) {
	os.Args = []string{"x", "migration-up"}
	st := &fakeState{failOn: "BROKEN"}
	db := setup(t, st, map[string]string{"1_a_up.sql": "SELECT 1", "2_b_up.sql": "BROKEN"})

	migrationUp(db)

	if st.commits != 0 || st.rollbacks != 1 || len(st.applied) != 0 {
		t.Fatalf("commits=%d rollbacks=%d applied=%v", st.commits, st.rollbacks, st.applied)
	}
}

func TestMigrationUpReportsCommitError(t *testing.T) {
	os.Args = []string{"x", "migration-up"}
	st := &fakeState{commitErr: errors.New("commit failed")}
	db := setup(t, st, map[string]string{"1_a_up.sql": "SELECT 1"})

	out := captureStdout(t, func() { migrationUp(db) })

	if !strings.Contains(out, "commit failed") || strings.Contains(out, "Completed migrations") {
		t.Fatalf("output: %s", out)
	}
}

func TestMigrationDownCommits(t *testing.T) {
	os.Args = []string{"x", "migration-down", "1"}
	st := &fakeState{applied: []string{"1_a_up.sql"}}
	db := setup(t, st, map[string]string{"1_a_down.sql": "SELECT 1"})

	migrationDown(db)

	if st.commits != 1 {
		t.Fatalf("commits=%d", st.commits)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	f()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b)
}

func TestExecWithoutArgsReturns(t *testing.T) {
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = []string{"prog"}

	Exec(nil, "")
}

type otherDriver struct{}

func (otherDriver) Open(string) (driver.Conn, error) { return nil, driver.ErrSkip }

func TestDetectDialect(t *testing.T) {
	cases := []struct {
		name string
		drv  driver.Driver
		want dialect
	}{
		{"mysql", &mysql.MySQLDriver{}, dialectMySQL},
		{"postgres", &pq.Driver{}, dialectPostgres},
		{"other", otherDriver{}, dialectUnknown},
	}

	for _, c := range cases {
		conn := sql.OpenDB(connector{c.drv})
		if got := detectDialect(conn); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

type connector struct{ drv driver.Driver }

func (c connector) Connect(_ context.Context) (driver.Conn, error) { return nil, driver.ErrSkip }
func (c connector) Driver() driver.Driver                          { return c.drv }

func TestDialectSQL(t *testing.T) {
	if !strings.Contains(dialectPostgres.idColumn(), "SERIAL") || strings.Contains(dialectPostgres.idColumn(), "AUTO_INCREMENT") {
		t.Error("postgres id column must use SERIAL")
	}

	if !strings.Contains(dialectMySQL.idColumn(), "AUTO_INCREMENT") {
		t.Error("mysql id column must keep AUTO_INCREMENT")
	}

	if dialectPostgres.placeholder() != "$1" || dialectMySQL.placeholder() != "?" {
		t.Error("wrong placeholders")
	}
}
