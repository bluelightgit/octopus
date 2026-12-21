package op

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BudgetCap struct{ Daily, Monthly float64 }

type SpendPolicy struct {
	Enforce, BlockUnpriced, Paused bool
	Global                         BudgetCap
	Channels                       map[int]BudgetCap
	NewKey                         BudgetCap
	Hourly, Minimum                float64
}

type SpendTotals struct{ Hourly, Daily, Monthly, Pending float64 }
type SpendReport struct {
	Policy   SpendPolicy
	Global   SpendTotals
	Channels map[int]SpendTotals
	Alerts   []string
}

const utcHour = "2006-01-02T15"

func validAmount(v float64) bool { return v >= 0 && v <= 1e12 && !math.IsNaN(v) }
func (c BudgetCap) valid() bool  { return validAmount(c.Daily) && validAmount(c.Monthly) }
func (p SpendPolicy) valid() bool {
	if !p.Global.valid() || !p.NewKey.valid() || !validAmount(p.Hourly) || !validAmount(p.Minimum) || len(p.Channels) > 4096 {
		return false
	}
	for id, limit := range p.Channels {
		if id <= 0 || !limit.valid() {
			return false
		}
	}
	return true
}

func CurrentSpendPolicy() (SpendPolicy, error) {
	raw, err := SettingGetString(model.SettingKeySpendPolicy)
	// InitCache creates the setting before the server starts. In isolated
	// handlers there may be no settings cache at all.
	p := SpendPolicy{Channels: map[int]BudgetCap{}}
	if err != nil {
		return p, nil
	}
	if json.Unmarshal([]byte(raw), &p) != nil || !p.valid() {
		return p, errors.New("invalid spend policy")
	}
	if p.Channels == nil {
		p.Channels = map[int]BudgetCap{}
	}
	return p, nil
}

func SetSpendPolicy(p SpendPolicy) error {
	if !p.valid() {
		return errors.New("invalid spend policy")
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	book.Lock()
	defer book.Unlock()
	return SettingSetString(model.SettingKeySpendPolicy, string(raw))
}

// First installation of the ledger seeds only retained, priced entries from
// this UTC month. A new hourly ledger is never layered on top of an old one.
// There is no reliable per-key identifier in old logs, so don't guess by name.
func InitSpend(ctx context.Context) error {
	if _, err := CurrentSpendPolicy(); err != nil {
		return err
	}
	return db.GetDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row []model.ChannelSpend
		if err := tx.Limit(1).Find(&row).Error; err != nil || len(row) != 0 {
			return err
		}
		now := time.Now().UTC()
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		var batch []model.RelayLog
		type bucket struct {
			id   int
			hour string
		}
		totals := map[bucket]float64{}
		err := tx.Select("id", "time", "cost", "channel_id").Where("time >= ? AND time <= ? AND cost > 0", start.Unix(), now.Unix()).FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
			for _, r := range batch {
				totals[bucket{r.ChannelId, time.Unix(r.Time, 0).UTC().Format(utcHour)}] += r.Cost
			}
			return nil
		}).Error
		if err != nil {
			return err
		}
		for k, v := range totals {
			row = append(row, model.ChannelSpend{ChannelID: k.id, Hour: k.hour, Amount: model.StatsCost(v)})
		}
		if len(row) == 0 {
			return nil
		}
		return tx.CreateInBatches(row, 100).Error
	})
}

func (s *SpendTotals) add(hour, now string, n float64) {
	s.Monthly += n
	if strings.HasPrefix(hour, now[:10]) {
		s.Daily += n
	}
	if hour == now {
		s.Hourly += n
	}
}

type Reservation struct {
	key, channel int
	usd          float64
}

var book = struct {
	sync.Mutex
	active     map[*Reservation]struct{}
	uncertain  bool
	unpricedAt time.Time
}{active: make(map[*Reservation]struct{})}

func (r *Reservation) Release() {
	if r == nil {
		return
	}
	book.Lock()
	delete(book.active, r)
	book.Unlock()
}

func (c BudgetCap) exceeds(s SpendTotals, extra float64) bool {
	return c.Daily > 0 && s.Daily+s.Pending+extra > c.Daily+1e-12 ||
		c.Monthly > 0 && s.Monthly+s.Pending+extra > c.Monthly+1e-12
}
func (c BudgetCap) warning(s SpendTotals) bool {
	return c.Daily > 0 && s.Daily+s.Pending >= .8*c.Daily || c.Monthly > 0 && s.Monthly+s.Pending >= .8*c.Monthly
}

func spendReportLocked(ctx context.Context, p SpendPolicy, now time.Time) (SpendReport, error) {
	report := SpendReport{Policy: p, Channels: map[int]SpendTotals{}, Alerts: []string{}}
	hour := now.UTC().Format(utcHour)
	var rows []model.ChannelSpend
	if err := db.GetDB().WithContext(ctx).Where("hour BETWEEN ? AND ?", hour[:7]+"-01T00", hour).Find(&rows).Error; err != nil {
		return report, err
	}
	for _, r := range rows {
		row := report.Channels[r.ChannelID]
		row.add(r.Hour, hour, float64(r.Amount))
		report.Channels[r.ChannelID] = row
		report.Global.add(r.Hour, hour, float64(r.Amount))
	}
	for hold := range book.active {
		row := report.Channels[hold.channel]
		row.Pending += hold.usd
		report.Channels[hold.channel] = row
		report.Global.Pending += hold.usd
	}
	var queued []model.ResponseBinding
	if err := db.GetDB().WithContext(ctx).Model(&model.ResponseBinding{}).Select("channel_id, SUM(reserved_usd) AS reserved_usd").Where("reserved_usd > 0 AND expires_at > ?", now.Unix()).Group("channel_id").Scan(&queued).Error; err != nil {
		return report, err
	}
	for _, pending := range queued {
		row := report.Channels[pending.ChannelID]
		row.Pending += float64(pending.ReservedUSD)
		report.Global.Pending += float64(pending.ReservedUSD)
		report.Channels[pending.ChannelID] = row
	}
	if book.uncertain {
		report.Alerts = append(report.Alerts, "ledger_error")
	}
	if now.Sub(book.unpricedAt) < 15*time.Minute {
		report.Alerts = append(report.Alerts, "unpriced")
	}
	if p.Paused {
		report.Alerts = append(report.Alerts, "paused")
	}
	if p.Global.warning(report.Global) {
		report.Alerts = append(report.Alerts, "global")
	}
	if p.Hourly > 0 && report.Global.Hourly+report.Global.Pending >= .8*p.Hourly {
		report.Alerts = append(report.Alerts, "hourly")
	}
	for id, cap := range p.Channels {
		if cap.warning(report.Channels[id]) {
			report.Alerts = append(report.Alerts, "channel")
			break
		}
	}
	return report, nil
}

func BudgetReport(ctx context.Context) (SpendReport, error) {
	book.Lock()
	defer book.Unlock()
	p, err := CurrentSpendPolicy()
	if err != nil {
		return SpendReport{}, err
	}
	return spendReportLocked(ctx, p, time.Now())
}

// A reservation is local to this single-process gateway. Serialize admission,
// settlement and policy changes to avoid spending the same remaining balance twice.
func ReserveSpend(ctx context.Context, keyID, channel int, estimate float64, priced bool) (*Reservation, error) {
	book.Lock()
	defer book.Unlock()
	p, err := CurrentSpendPolicy()
	if err != nil {
		return nil, err
	}
	if p.Paused {
		return nil, errors.New("generation paused by administrator")
	}
	now := time.Now()
	if !priced {
		book.unpricedAt = now
		if p.Enforce && p.BlockUnpriced {
			return nil, errors.New("pricing required for this route")
		}
	}
	minimum := p.Minimum
	if minimum == 0 {
		minimum = .01
	}
	amount := max(estimate, minimum)
	if math.IsInf(amount, 0) || math.IsNaN(amount) {
		return nil, errors.New("invalid spend estimate")
	}
	if p.Enforce {
		if book.uncertain {
			return nil, errors.New("spend ledger needs review")
		}
		s, err := spendReportLocked(ctx, p, now)
		if err != nil {
			return nil, errors.New("spend ledger unavailable")
		}
		if p.Hourly > 0 && s.Global.Hourly+s.Global.Pending+amount > p.Hourly+1e-12 {
			return nil, errors.New("hourly spend limit reached")
		}
		if p.Global.exceeds(s.Global, amount) {
			return nil, errors.New("gateway budget reached")
		}
		if p.Channels[channel].exceeds(s.Channels[channel], amount) {
			return nil, errors.New("channel budget reached")
		}
		if keyID > 0 {
			k, err := APIKeyGet(keyID, ctx)
			if err != nil {
				return nil, errors.New("key unavailable")
			}
			if k.MaxCost > 0 || k.DailyBudget > 0 || k.MonthlyBudget > 0 {
				key := SpendTotals{}
				if err := db.GetDB().WithContext(ctx).Model(&model.ResponseBinding{}).Select("COALESCE(SUM(reserved_usd),0)").Where("owner=? AND reserved_usd > 0 AND expires_at > ?", keyID, now.Unix()).Scan(&key.Pending).Error; err != nil {
					return nil, errors.New("pending spend unavailable")
				}
				for h := range book.active {
					if h.key == keyID {
						key.Pending += h.usd
					}
				}
				if k.MaxCost > 0 && StatsAPIKeyGet(keyID).TotalCost()+key.Pending+amount > k.MaxCost+1e-12 {
					return nil, errors.New("key budget reached")
				}
				key.Daily, key.Monthly, err = PeriodSpend(ctx, keyID, now)
				if err != nil || (BudgetCap{k.DailyBudget, k.MonthlyBudget}).exceeds(key, amount) {
					return nil, errors.New("key period budget reached")
				}
			}
		}
	}
	hold := &Reservation{keyID, channel, amount}
	book.active[hold] = struct{}{}
	return hold, nil
}

func (r *Reservation) Settle(id, channel, tokens int, amount float64) error {
	return settleSpend(r, id, channel, tokens, amount, "")
}

// Preserve a queued Responses reservation until the first terminal usage
// event, deletion or binding expiry, even across a service restart.
func (r *Reservation) Park(digest string) error {
	if r == nil || digest == "" {
		return nil
	}
	book.Lock()
	defer book.Unlock()
	if _, ok := book.active[r]; !ok {
		return nil
	}
	result := db.GetDB().Model(&model.ResponseBinding{}).Where("owner=? AND digest=? AND billed=?", r.key, digest, false).Update("reserved_usd", r.usd)
	if result.Error != nil {
		book.uncertain = true
		return result.Error
	}
	delete(book.active, r)
	return nil
}

func (r *Reservation) SettleResponse(id, channel, tokens int, amount float64, digest string) error {
	return settleSpend(r, id, channel, tokens, amount, digest)
}

func settleSpend(r *Reservation, id, channel, tokens int, amount float64, digest string) error {
	book.Lock()
	defer book.Unlock()
	if r != nil {
		if _, ok := book.active[r]; !ok {
			return nil
		}
		delete(book.active, r)
		id, channel = r.key, r.channel
	}
	now := time.Now().UTC()
	if id > 0 {
		windows.Lock()
		getWindow(id, now).tokens += max(tokens, 0)
		windows.Unlock()
	}
	if (amount <= 0 && digest == "") || db.GetDB() == nil {
		return nil
	}
	err := db.GetDB().Transaction(func(tx *gorm.DB) error {
		if digest != "" {
			if err := tx.Model(&model.ResponseBinding{}).Where("owner=? AND digest=? AND reserved_usd>0", id, digest).Update("reserved_usd", 0).Error; err != nil {
				return err
			}
		}
		if amount <= 0 {
			return nil
		}
		if err := addKeySpend(tx, id, now, amount); err != nil {
			return err
		}
		row := model.ChannelSpend{ChannelID: channel, Hour: now.Format(utcHour), Amount: model.StatsCost(amount)}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "channel_id"}, {Name: "hour"}}, DoUpdates: clause.Assignments(map[string]any{"amount": gorm.Expr("channel_spends.amount + ?", amount)})}).Create(&row).Error
	})
	if err != nil {
		book.uncertain = true
		return fmt.Errorf("settle spend: %w", err)
	}
	return nil
}
