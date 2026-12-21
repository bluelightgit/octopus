package op

import (
	"context"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func setupSpend(t *testing.T) context.Context {
	ctx := setupAPIKeyTestDB(t)
	if err := settingRefreshCache(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		settingCache.Clear()
		book.Lock()
		defer book.Unlock()
		if len(book.active) != 0 {
			t.Error("leaked reservations")
		}
		clear(book.active)
		book.uncertain = false
		book.unpricedAt = time.Time{}
	})
	return ctx
}
func TestSpendLedgerBackfillIsIdempotent(t *testing.T) {
	ctx := setupSpend(t)
	now := time.Now().UTC()
	logs := []model.RelayLog{{ID: 1, ChannelId: 42, Cost: .25, Time: now.Unix()}, {ID: 2, ChannelId: 43, Cost: .75, Time: now.Unix()}, {ID: 3, ChannelId: 42, Cost: 10, Time: now.AddDate(0, 0, -40).Unix()}}
	if err := db.GetDB().Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := InitSpend(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.GetDB().Delete(&logs).Error; err != nil {
		t.Fatal(err)
	}
	report, err := BudgetReport(ctx)
	if err != nil || report.Global.Monthly != 1 || report.Global.Daily != 1 || report.Channels[42].Monthly != .25 {
		t.Fatal(report, err)
	}
	dump, err := DBExportAll(ctx, false, false)
	if err != nil || len(dump.ChannelSpends) != 2 {
		t.Fatal("backup missing budget ledger", err)
	}
}
func TestSpendConcurrentReservationAndSettlement(t *testing.T) {
	ctx := setupSpend(t)
	p := SpendPolicy{Enforce: true, Global: BudgetCap{Daily: 1}}
	if e := SetSpendPolicy(p); e != nil {
		t.Fatal(e)
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			r, err := ReserveSpend(ctx, 0, i+1, .25, true)
			if err != nil {
				return
			}
			accepted.Add(1)
			if err = r.Settle(0, i+1, 0, .25); err != nil {
				t.Error(err)
			}
			_ = r.Settle(0, i+1, 0, .25)
			r.Release()
		})
	}
	wg.Wait()
	s, err := BudgetReport(ctx)
	if err != nil || accepted.Load() != 4 || s.Global.Daily != 1 || s.Global.Pending != 0 || len(s.Alerts) == 0 {
		t.Fatal(accepted.Load(), s, err)
	}
}
func TestSpendPolicyAndNewKeyDefaults(t *testing.T) {
	ctx := setupSpend(t)
	k := model.APIKey{Name: "old", APIKey: "fixture-a", Enabled: true}
	if err := APIKeyCreate(&k, ctx); err != nil {
		t.Fatal(err)
	}
	p := SpendPolicy{BlockUnpriced: true, Hourly: 5, Channels: map[int]BudgetCap{3: {Monthly: 1}}, NewKey: BudgetCap{Daily: 2, Monthly: 12}}
	if err := SetSpendPolicy(p); err != nil {
		t.Fatal(err)
	}
	r, err := ReserveSpend(ctx, k.ID, 3, 3, false)
	if err != nil {
		t.Fatal("warn mode must admit", err)
	}
	if err = r.Settle(k.ID, 3, 0, 1); err != nil {
		t.Fatal(err)
	}
	old, _ := APIKeyGet(k.ID, ctx)
	if old.MonthlyBudget != 0 || old.DailyBudget != 0 {
		t.Fatal("edited old key")
	}
	next := model.APIKey{Name: "new", APIKey: "fixture-b", DailyBudget: .5}
	if err = APIKeyCreate(&next, ctx); err != nil || next.MonthlyBudget != 12 || next.DailyBudget != .5 {
		t.Fatal(err)
	}
	p.Enforce = true
	if err = SetSpendPolicy(p); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		k, id  int
		n      float64
		priced bool
	}{
		{k.ID, 3, .1, true}, {k.ID, 4, .1, false}, {k.ID, 4, 4.2, true}, {next.ID, 4, .6, true},
	} {
		if hold, err := ReserveSpend(ctx, tc.k, tc.id, tc.n, tc.priced); err == nil {
			hold.Release()
			t.Error("limit missed", tc)
		}
	}
	hold, err := ReserveSpend(ctx, next.ID, 4, .4, true)
	if err != nil {
		t.Fatal(err)
	}
	hold.Release()
	hold.Release()
	p.Enforce = false
	p.Paused = true
	if err = SetSpendPolicy(p); err != nil {
		t.Fatal(err)
	}
	if _, err = ReserveSpend(ctx, k.ID, 4, .4, true); err == nil {
		t.Fatal("pause ignored")
	}
	for _, n := range []float64{-1, math.Inf(1), math.NaN()} {
		p.Hourly = n
		if SetSpendPolicy(p) == nil {
			t.Fatal("bad value stored")
		}
	}
}

func TestPostgresSpendLedger(t *testing.T) {
	dsn := scopedPostgresMigrationDSN(t)
	if err := db.InitDB("postgres", dsn, false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := settingRefreshCache(ctx); err != nil {
		t.Fatal(err)
	}
	defer settingCache.Clear()
	if err := db.GetDB().Create(&model.RelayLog{ID: 1, Time: time.Now().Unix(), ChannelId: 42, Cost: .25}).Error; err != nil {
		t.Fatal(err)
	}
	if err := InitSpend(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r, err := ReserveSpend(ctx, 7, 42, .1, true)
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Settle(7, 42, 1, .125); err != nil {
			t.Fatal(err)
		}
	}
	report, err := BudgetReport(ctx)
	if err != nil || report.Global.Daily != .5 || report.Channels[42].Monthly != .5 {
		t.Fatal(report, err)
	}
	day, month, err := PeriodSpend(ctx, 7, time.Now())
	if err != nil || day != .25 || month != .25 {
		t.Fatal(day, month, err)
	}
}
