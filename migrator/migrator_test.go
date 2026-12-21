package migrator

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/lib/pq"
)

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
