package balancer

import (
	"github.com/bluelightgit/octopus/internal/model"
	"testing"
)

func TestAdaptiveChoices(t *testing.T) {
	items := []model.GroupItem{{ChannelID: 101, ModelName: "x"}, {ChannelID: 102, ModelName: "x"}}
	ChangeLoad(101, "x", 1)
	defer ChangeLoad(101, "x", -1)
	for i, id := range []int{101, 102} {
		Observe(model.ChannelAttempt{ChannelID: id, ModelName: "x", Status: model.AttemptSuccess, Duration: 1000 - i*500}, 200-i*100, 50)
	}
	Observe(model.ChannelAttempt{ChannelID: 101, ModelName: "x", Status: model.AttemptFailed}, 0, 0)
	for _, m := range []model.GroupMode{5, 6, 7, 9, 10} {
		if GetBalancer(m).Candidates(items)[0].ChannelID != 102 || items[0].ChannelID != 101 {
			t.Fatal(m)
		}
	}
}
