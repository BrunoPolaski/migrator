package migrator

import (
	"os"
	"testing"
)

func TestExecWithoutArgsReturns(t *testing.T) {
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = []string{"prog"}

	Exec(nil, "")
}
