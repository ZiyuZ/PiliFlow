package sponsorblock

import (
	"slices"
	"strings"
	"testing"
)

func TestSponsorIntervals(t *testing.T) {
	rows := `[
		{"cid":"25","category":"sponsor","actionType":"skip","segment":[132.757,177.897],"videoDuration":675.67,"votes":0},
		{"cid":25,"category":"sponsor","actionType":"skip","segment":[120,136]},
		{"cid":"26","category":"sponsor","actionType":"skip","segment":[10,50]},
		{"cid":"25","category":"intro","actionType":"skip","segment":[0,10]},
		{"cid":"25","category":"jumpscare","actionType":"mute","segment":[5,7]},
		{"cid":"25","category":"poi_highlight","actionType":"poi","segment":[68,68]},
		{"cid":"25","category":"sponsor","actionType":"full","segment":[0,676]},
		{"cid":"25","category":"sponsor","actionType":"skip","segment":[200,180]},
		{"cid":"25","category":"sponsor","actionType":"skip","segment":[30,90],"videoDuration":705},
		{"cid":"25","category":"sponsor","actionType":"skip","segment":[10,100],"votes":-1}
	]`
	got, err := decode(strings.NewReader(rows), 25, 676)
	if err != nil || !slices.Equal(got, []Segment{{0, 10, "intro"}, {68, 68, Highlight}, {120, 177.897, "sponsor"}}) {
		t.Fatalf("intervals = %v, err = %v", got, err)
	}
}
