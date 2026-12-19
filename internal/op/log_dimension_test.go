package op

import (
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"testing"
)

func TestLogDimensions(t *testing.T) {
	ctx := setupAPIKeyTestDB(t)
	if e := InitCache(); e != nil {
		t.Fatal(e)
	}
	if err := SettingSetString(model.SettingKeyRelayLogKeepEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	row := model.RelayLog{ID: 123, RequestModelName: "alias", ActualModelName: "x", Protocol: "websocket", Outcome: "failed", RequestAPIKeyName: "dev"}
	if err := db.GetDB().Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	f := RelayLogFilter{Model: "alias", Key: "dev", Protocol: "websocket", Outcome: "failed"}
	for _, name := range []string{"alias", "x", "other"} {
		f.Model = name
		rows, e := RelayLogList(ctx, f, 0, 1, 20)
		if e != nil || f.Matches(row) != (name != "other") || len(rows) != map[bool]int{true: 1}[name != "other"] {
			t.Fatal(name, e, len(rows))
		}
	}
}
