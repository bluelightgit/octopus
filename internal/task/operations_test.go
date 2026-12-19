package task

import (
	"context"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestOperationAlerts(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "demo.db"), false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := op.InitCache(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Setenv(hookEnv, "")
	if SavePolicy(Policy{Keep: 91}) == nil || SavePolicy(Policy{Webhook: true}) == nil {
		t.Fatal("invalid policy")
	}
	if err := SavePolicy(Policy{Alerts: true, FailurePercent: 40}); err != nil {
		t.Fatal(err)
	}
	key := model.APIKey{Name: "sample", APIKey: "local", Enabled: true, DailyBudget: 10}
	if op.APIKeyCreate(&key, ctx) != nil || op.SettleKey(key.ID, 10, 8) != nil {
		t.Fatal("seed failed")
	}
	for i := 1; i <= 5; i++ {
		r := model.RelayLog{ID: int64(i), Time: time.Now().Unix(), Unpriced: true, Outcome: "failed"}
		if err := db.GetDB().Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	RunOperations()
	for _, a := range []string{"failure_rate", "price_missing", "budget_warning"} {
		if !slices.Contains(Status().Alerts, a) {
			t.Fatal(a, Status())
		}
	}
	if err := SavePolicy(Policy{}); err != nil {
		t.Fatal(err)
	}
	RunOperations()
	if len(Status().Alerts) > 0 {
		t.Fatal(Status())
	}
}
