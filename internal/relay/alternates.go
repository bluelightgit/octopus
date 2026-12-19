package relay

import (
	"github.com/bluelightgit/octopus/internal/model"
	"net/http"
	"strconv"
	"time"
)

// Limit retries per member and avoid the key × endpoint cross product.
type alternates struct {
	channel   *model.Channel
	keys      map[int]bool
	urls      map[string]bool
	fixed     int
	remaining int
}

func newAlternates(ch *model.Channel, key model.ChannelKey, url string, fixed int) *alternates {
	return &alternates{ch, map[int]bool{key.ID: true}, map[string]bool{url: true}, fixed, 2}
}
func (a *alternates) next(key model.ChannelKey, url string, status int) (model.ChannelKey, string, bool) {
	if a.remaining <= 0 {
		return key, url, false
	}
	a.remaining--
	switch status {
	case 401, 403, 429:
		if a.fixed != 0 {
			return key, url, false
		}
		var best model.ChannelKey
		for _, k := range a.channel.Keys {
			if !a.keys[k.ID] && k.Enabled && k.ChannelKey != "" && !k.CoolingDown(time.Now().Unix()) && (best.ID == 0 || k.TotalCost < best.TotalCost) {
				best = k
			}
		}
		if best.ID != 0 {
			a.keys[best.ID] = true
			return best, url, true
		}
	case 0, 408, 500, 502, 503, 504:
		var best model.BaseUrl
		for _, v := range a.channel.BaseUrls {
			if v.URL != "" && !a.urls[v.URL] && (best.URL == "" || v.Delay < best.Delay) {
				best = v
			}
		}
		if best.URL != "" {
			a.urls[best.URL] = true
			return key, best.URL, true
		}
	}
	return key, url, false
}
func retryUntil(status int, header string) int64 {
	now := time.Now()
	switch status {
	case 401:
		return now.Add(5 * time.Minute).Unix()
	case 429:
		if n, err := strconv.Atoi(header); err == nil && n >= 0 {
			return now.Unix() + int64(min(n, 86400))
		}
		if t, err := http.ParseTime(header); err == nil && t.After(now) {
			return min(t.Unix(), now.Unix()+86400)
		}
		return now.Add(5 * time.Minute).Unix()
	}
	return 0
}
