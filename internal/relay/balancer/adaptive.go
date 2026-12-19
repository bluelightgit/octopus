package balancer

import (
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/price"
	"math"
	"sort"
	"sync"
	"time"
)

type routeKey struct {
	channel int
	name    string
}
type observation struct {
	active                int
	first, speed, failure float64
	updated               time.Time
}

var performance = struct {
	sync.Mutex
	rows map[routeKey]observation
}{rows: make(map[routeKey]observation)}

func ChangeLoad(channel int, name string, delta int) {
	if channel == 0 {
		return
	}
	performance.Lock()
	defer performance.Unlock()
	k := routeKey{channel, name}
	o := performance.rows[k]
	o.active = max(0, o.active+delta)
	performance.rows[k] = o
}

func smooth(old, next float64) float64 {
	if old == 0 {
		return next
	}
	return .8*old + .2*next
}

// Use per-attempt results. A skipped route is not an observation.
func Observe(a model.ChannelAttempt, first, tokens int) {
	performance.Lock()
	defer performance.Unlock()
	k := routeKey{a.ChannelID, a.ModelName}
	o := performance.rows[k]
	if time.Since(o.updated) > 15*time.Minute {
		o = observation{active: o.active}
	}
	o.updated = time.Now()
	o.failure *= .8
	if a.Status == model.AttemptSuccess {
		if first > 0 {
			o.first = smooth(o.first, float64(first))
		}
		if tokens > 0 && a.Duration > 0 {
			o.speed = smooth(o.speed, float64(tokens)*1000/float64(a.Duration))
		}
	} else {
		o.failure += .2
	}
	performance.rows[k] = o
}

type Adaptive struct{ mode model.GroupMode }

func (b Adaptive) Candidates(items []model.GroupItem) []model.GroupItem {
	result := (&RoundRobin{}).Candidates(items)
	// Snapshot before sorting. Never hold the metrics lock while querying prices.
	scores := make(map[routeKey]float64, len(items))
	performance.Lock()
	for _, item := range result {
		k := routeKey{item.ChannelID, item.ModelName}
		o := performance.rows[k]
		if time.Since(o.updated) > 15*time.Minute {
			o = observation{active: o.active}
			if o.active == 0 {
				delete(performance.rows, k)
			}
		}
		switch b.mode {
		case model.GroupModeLeastActive:
			scores[k] = float64(o.active)
		case model.GroupModeFirstOutput:
			scores[k] = o.first + o.failure*30000
		case model.GroupModeThroughput:
			scores[k] = -o.speed * (1 - o.failure)
			if o.speed == 0 && o.failure == 0 {
				scores[k] = -math.MaxFloat64
			}
		case model.GroupModeBalanced:
			// Compare recent failure pressure, live load and time to first output.
			// The price term below is bounded so unknown pricing never blocks a route.
			scores[k] = 4*o.failure + math.Log1p(float64(o.active)) + math.Log1p(o.first/1000)
		case model.GroupModeReliability:
			scores[k] = o.failure
		}
	}
	performance.Unlock()
	if b.mode == model.GroupModeLowestPrice || b.mode == model.GroupModeBalanced {
		for _, item := range result {
			v := math.MaxFloat64
			if p := price.GetLLMPrice(item.ModelName); p != nil {
				v = p.Input + p.Output
			}
			k := routeKey{item.ChannelID, item.ModelName}
			if b.mode == model.GroupModeBalanced {
				scores[k] += v / (v + 10)
			} else {
				scores[k] = v
			}
		}
	}
	score := func(i int) float64 { it := result[i]; return scores[routeKey{it.ChannelID, it.ModelName}] }
	sort.SliceStable(result, func(i, j int) bool { return score(i) < score(j) })
	return result
}
