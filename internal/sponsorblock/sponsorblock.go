// Package sponsorblock reads community segments without a Bilibili session.
package sponsorblock

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"time"
)

const Highlight = "poi_highlight"

var Skippable = []string{"sponsor", "selfpromo", "interaction", "intro", "outro", "preview", "padding", "filler", "music_offtopic"}

type Segment struct {
	Start, End float64
	Category   string
}

var client = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func Fetch(ctx context.Context, bvid string, cid int64, duration float64) ([]Segment, error) {
	categories, _ := json.Marshal(append(slices.Clone(Skippable), Highlight))
	q := url.Values{"videoID": {bvid}, "categories": {string(categories)}, "actionTypes": {`["skip","poi"]`}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://bsb.prts.cc/api/skipSegments?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound, http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		return decode(io.LimitReader(res.Body, 1<<20), cid, duration)
	default:
		return nil, fmt.Errorf("community segments: HTTP %d", res.StatusCode)
	}
}

func decode(r io.Reader, cid int64, duration float64) ([]Segment, error) {
	var rows []struct {
		CID                  json.Number
		Category, ActionType string
		VideoDuration        float64
		Segment              []float64
		Votes                int
	}
	if err := json.NewDecoder(r).Decode(&rows); err != nil {
		return nil, err
	}
	var parts []Segment
	for _, row := range rows {
		part, err := row.CID.Int64()
		if err != nil || part != cid || row.Votes < 0 || len(row.Segment) == 0 {
			continue
		}
		// Reject stale timestamps after a re-edit. Page durations can be rounded.
		if row.VideoDuration > 0 && math.Abs(row.VideoDuration-duration) > 2 {
			continue
		}
		start := row.Segment[0]
		if row.Category == Highlight && row.ActionType == "poi" && start >= 0 && start < duration {
			parts = append(parts, Segment{start, start, Highlight})
			continue
		}
		if row.ActionType != "skip" || !slices.Contains(Skippable, row.Category) || len(row.Segment) != 2 {
			continue
		}
		end := row.Segment[1]
		if start < 0 || end <= start || end > duration+1 || start >= duration {
			continue
		}
		parts = append(parts, Segment{start, min(end, duration), row.Category})
	}
	slices.SortFunc(parts, func(a, b Segment) int { return cmp.Compare(a.Start, b.Start) })
	merged := parts[:0]
	for _, part := range parts {
		if n := len(merged); n > 0 && part.Category == merged[n-1].Category && part.Start <= merged[n-1].End {
			merged[n-1].End = max(merged[n-1].End, part.End)
		} else {
			merged = append(merged, part)
		}
	}
	return merged, nil
}
