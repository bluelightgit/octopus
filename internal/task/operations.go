package task

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/utils/log"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

type Policy struct {
	Keep           int
	Alerts         bool
	FailurePercent int
	Webhook        bool
}
type OpsStatus struct {
	Policy     Policy
	Checked    int64
	Alerts     []string
	Backup     string
	HasWebhook bool
}

const hookEnv = "OCTOPUS_ALERT_WEBHOOK"

var monitor struct {
	sync.Mutex
	checked     int64
	alerts      []string
	backup      string
	lastSent    time.Time
	fingerprint string
}
var checkLock sync.Mutex

func (p Policy) valid() bool {
	return p.Keep >= 0 && p.Keep <= 90 && p.FailurePercent >= 0 && p.FailurePercent <= 100
}
func SavePolicy(p Policy) error {
	if !p.valid() || p.Webhook && os.Getenv(hookEnv) == "" {
		return fmt.Errorf("invalid retention, threshold or webhook")
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return op.SettingSetString(model.SettingKeyOperations, string(b))
}
func Status() OpsStatus {
	raw, _ := op.SettingGetString(model.SettingKeyOperations)
	var p Policy
	if json.Unmarshal([]byte(raw), &p) != nil || !p.valid() {
		p = Policy{}
	}
	if p.FailurePercent == 0 {
		p.FailurePercent = 20
	}
	monitor.Lock()
	defer monitor.Unlock()
	return OpsStatus{p, monitor.checked, append([]string{}, monitor.alerts...), monitor.backup, os.Getenv(hookEnv) != ""}
}

func notify(ctx context.Context, endpoint string, alerts []string) bool {
	target, err := url.Parse(endpoint)
	if err != nil || target.Scheme != "https" || target.Hostname() == "" {
		return false
	}
	data, _ := json.Marshal(map[string]any{"source": "octopus", "alerts": alerts})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300
}

func detectAlerts(ctx context.Context, now time.Time, threshold int) []string {
	var alerts []string
	rows, err := op.AnalyzeSince(ctx, now.Add(-15*time.Minute).Unix(), "model")
	if err != nil {
		alerts = append(alerts, "metrics_error")
	}
	var calls, failed, unpriced int
	for _, r := range rows {
		calls += r.Calls
		failed += r.Failures
		unpriced += r.Unpriced
	}
	if calls >= 5 && failed*100 >= threshold*calls {
		alerts = append(alerts, "failure_rate")
	}
	if unpriced > 0 {
		alerts = append(alerts, "price_missing")
	}
	health, err := relay.Health(ctx)
	if err != nil {
		alerts = append(alerts, "health_error")
	}
	for _, r := range health {
		if r.State == "circuit" || r.State == "cooling" || r.State == "unavailable" {
			alerts = append(alerts, "route_unhealthy")
			break
		}
	}
	keys, _ := op.APIKeyList(ctx)
	for _, key := range keys {
		if !key.Enabled {
			continue
		}
		if key.ExpireAt > 0 && key.ExpireAt < now.Add(24*time.Hour).Unix() {
			alerts = append(alerts, "key_expiring")
			break
		}
	}
	for _, key := range keys {
		if !key.Enabled || key.DailyBudget <= 0 && key.MonthlyBudget <= 0 && key.MaxCost <= 0 {
			continue
		}
		day, month, e := op.PeriodSpend(ctx, key.ID, now)
		if e != nil {
			alerts = append(alerts, "metrics_error")
			break
		}
		if key.DailyBudget > 0 && day >= key.DailyBudget*.8 || key.MonthlyBudget > 0 && month >= key.MonthlyBudget*.8 || key.MaxCost > 0 && op.StatsAPIKeyGet(key.ID).TotalCost() >= key.MaxCost*.8 {
			alerts = append(alerts, "budget_warning")
			break
		}
	}
	return alerts
}
func RunOperations() {
	if !checkLock.TryLock() {
		return
	}
	defer checkLock.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	now := time.Now()
	p := Status().Policy
	var alerts []string
	if p.Alerts {
		alerts = detectAlerts(ctx, now, p.FailurePercent)
	}
	// Local spending alerts are on even if other operational checks are off.
	// The existing webhook is still strictly opt-in.
	if r, e := op.BudgetReport(ctx); e != nil {
		alerts = append(alerts, "spend_ledger_error")
	} else {
		for _, code := range r.Alerts {
			alerts = append(alerts, "spend_"+code)
		}
	}
	backup := ""
	if p.Keep > 0 {
		var err error
		backup, err = dailyBackup(ctx, "data/backups", now, p.Keep)
		if err != nil {
			alerts = append(alerts, "backup_failed")
			log.Errorf("daily backup: %v", err)
		}
	}
	signature := fmt.Sprint(alerts)
	if len(alerts) > 0 && (signature != monitor.fingerprint || now.Sub(monitor.lastSent) >= time.Hour) {
		log.Warnf("operations alerts %v", alerts)
		if p.Alerts && p.Webhook && !notify(ctx, os.Getenv(hookEnv), alerts) {
			alerts = append(alerts, "hook_failed")
		} else {
			monitor.lastSent = now
			monitor.fingerprint = signature
		}
	} else if len(alerts) == 0 {
		monitor.fingerprint = ""
	}
	monitor.Lock()
	monitor.checked = now.Unix()
	monitor.alerts = alerts
	monitor.backup = backup
	monitor.Unlock()
}
