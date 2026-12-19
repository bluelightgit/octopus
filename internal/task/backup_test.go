package task

import (
	"context"
	"encoding/json"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyBackup(t *testing.T) {
	root := t.TempDir()
	if err := db.InitDB("sqlite", filepath.Join(root, "db"), false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	dir := filepath.Join(root, "backups")
	db.GetDB().Create(&model.APIKeySpend{APIKeyID: 77, Day: "2026-01-01", Amount: 3})
	for _, d := range []int{1, 1, 2, 3} {
		name, err := dailyBackup(ctx, dir, time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC), 2)
		if err != nil {
			t.Fatal(err)
		}
		var dump model.DBDump
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || json.Unmarshal(b, &dump) != nil || dump.IncludeLogs || !dump.IncludeStats || len(dump.APIKeySpends) != 1 {
			t.Fatal("invalid backup", err)
		}
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 2 || files[0].Name() != "octopus-2026-01-02.json" {
		t.Fatal(files)
	}
}
