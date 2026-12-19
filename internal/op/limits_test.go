package op

import (
	"github.com/bluelightgit/octopus/internal/model"
	"testing"
	"time"
)

func TestGenerationLimits(t *testing.T) {
	ctx := setupAPIKeyTestDB(t)
	k := model.APIKey{ID: 777, MaxConcurrent: 1, MaxSockets: 1, RPM: 2, TPM: 20, DailyBudget: 1}
	windows.Lock()
	delete(windows.keys, k.ID)
	windows.Unlock()
	check := func(socket, ok bool) func() {
		t.Helper()
		release, err := AdmitKey(ctx, k, socket)
		if ok != (err == nil) {
			t.Fatalf("expected accepted %t, got %v", ok, err)
		}
		return release
	}
	closeSocket := check(true, true)
	check(true, false)
	release := check(false, true)
	check(false, false)
	release()
	release()
	check(false, true)()
	check(false, false)
	k.RPM = 0
	if err := SettleKey(k.ID, 20, .5); err != nil {
		t.Fatal(err)
	}
	check(false, false)
	k.TPM = 0
	check(false, true)()
	if err := SettleKey(k.ID, 1, .5); err != nil {
		t.Fatal(err)
	}
	check(false, false)
	k.DailyBudget = 0
	k.MonthlyBudget = 1
	check(false, false)
	_, m, e := PeriodSpend(ctx, k.ID, time.Now().UTC().AddDate(0, 0, 40))
	if e != nil || m != 0 {
		t.Fatal(e, m)
	}
	closeSocket()
	check(true, true)()
}
