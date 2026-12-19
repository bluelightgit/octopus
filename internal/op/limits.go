package op

import (
	"context"
	"errors"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sync"
	"time"
)

type keyWindow struct {
	minute                            int64
	active, sockets, requests, tokens int
}

var windows = struct {
	sync.Mutex
	keys map[int]*keyWindow
}{keys: map[int]*keyWindow{}}

func getWindow(id int, now time.Time) *keyWindow {
	w := windows.keys[id]
	if w == nil {
		w = &keyWindow{}
		windows.keys[id] = w
	}
	if m := now.Unix() / 60; w.minute != m {
		w.minute = m
		w.requests = 0
		w.tokens = 0
	}
	return w
}

func PeriodSpend(ctx context.Context, id int, now time.Time) (day, month float64, err error) {
	var rows []model.APIKeySpend
	today := now.UTC().Format("2006-01-02")
	err = db.GetDB().WithContext(ctx).Where("api_key_id = ? AND day BETWEEN ? AND ?", id, today[:8]+"01", today).Find(&rows).Error
	for _, r := range rows {
		if r.Day == today {
			day += r.Amount
		}
		month += r.Amount
	}
	return
}

// AdmitKey reserves one socket or one logical generation. Retries don't consume RPM.
func AdmitKey(ctx context.Context, key model.APIKey, socket bool) (func(), error) {
	now := time.Now()
	if !socket && (key.DailyBudget > 0 || key.MonthlyBudget > 0) {
		d, m, err := PeriodSpend(ctx, key.ID, now)
		if err != nil {
			return nil, errors.New("budget unavailable")
		}
		if key.DailyBudget > 0 && d >= key.DailyBudget {
			return nil, errors.New("daily budget reached")
		}
		if key.MonthlyBudget > 0 && m >= key.MonthlyBudget {
			return nil, errors.New("monthly budget reached")
		}
	}
	windows.Lock()
	defer windows.Unlock()
	w := getWindow(key.ID, now)
	if socket {
		if key.MaxSockets > 0 && w.sockets >= key.MaxSockets {
			return nil, errors.New("socket limit reached")
		}
		w.sockets++
	} else {
		if key.MaxConcurrent > 0 && w.active >= key.MaxConcurrent {
			return nil, errors.New("concurrent generation limit reached")
		}
		if key.RPM > 0 && w.requests >= key.RPM {
			return nil, errors.New("request rate limit reached")
		}
		if key.TPM > 0 && w.tokens >= key.TPM {
			return nil, errors.New("token rate limit reached")
		}
		w.active++
		w.requests++
	}
	return sync.OnceFunc(func() {
		windows.Lock()
		defer windows.Unlock()
		if socket {
			w.sockets--
		} else {
			w.active--
		}
	}), nil
}

// Tokens and cost are reported by the upstream after a generation ends.
func SettleKey(id int, tokens int, amount float64) error {
	if id <= 0 {
		return nil
	}
	now := time.Now().UTC()
	windows.Lock()
	getWindow(id, now).tokens += max(tokens, 0)
	windows.Unlock()
	if amount <= 0 || db.GetDB() == nil {
		return nil
	}
	row := model.APIKeySpend{APIKeyID: id, Day: now.Format("2006-01-02"), Amount: amount}
	return db.GetDB().Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "api_key_id"}, {Name: "day"}}, DoUpdates: clause.Assignments(map[string]any{"amount": gorm.Expr("api_key_spends.amount + ?", amount)})}).Create(&row).Error
}
