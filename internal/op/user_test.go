package op

import (
	"os"
	"testing"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
)

func TestBootstrapOnlyForEmptyDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	setupAPIKeyTestDB(t)
	t.Setenv("OCTOPUS_INITIAL_ADMIN_PASSWORD", "bad")
	if UserInit() == nil {
		t.Fatal("weak initial password accepted")
	}
	t.Setenv("OCTOPUS_INITIAL_ADMIN_PASSWORD", "safe-test-password")
	if err := UserInit(); err != nil {
		t.Fatal(err)
	}
	if _, e := UserVerify("admin", "safe-test-password"); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(initialPasswordFile); !os.IsNotExist(e) {
		t.Fatal("unexpected generated password file")
	}
	if e := db.GetDB().Migrator().DropTable(&model.User{}); e != nil {
		t.Fatal(e)
	}
	if UserInit() == nil {
		t.Fatal("database error must not be treated as an empty table")
	}
}
