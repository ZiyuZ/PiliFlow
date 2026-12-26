package bili

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
)

type VideoShots struct {
	Columns int      `json:"img_x_len"`
	Rows    int      `json:"img_y_len"`
	Width   int      `json:"img_x_size"`
	Height  int      `json:"img_y_size"`
	Images  []string `json:"image"`
	Index   []int    `json:"index"`
}

func (c *Client) FetchVideoShots(ctx context.Context, bvid string, cid int64) (*VideoShots, error) {
	var d VideoShots
	q := url.Values{"bvid": {bvid}, "cid": {num(cid)}, "index": {"1"}}
	if err := c.get(ctx, "/x/player/videoshot", q, &d); err != nil {
		return nil, err
	}
	if d.Columns < 1 || d.Columns > 32 || d.Rows < 1 || d.Rows > 32 || d.Width < 1 || d.Height < 1 || d.Width > 1024 || d.Height > 1024 || len(d.Images) == 0 || len(d.Index) < 2 {
		return nil, nil
	}
	for i, v := range d.Images {
		d.Images[i] = AllowedMediaURL(v)
	}
	// The first entry is the index header, followed by one timestamp per tile.
	d.Index = d.Index[1:]
	if d.Index[0] < 0 || !slices.IsSorted(d.Index) {
		return nil, nil
	}
	d.Index = d.Index[:min(len(d.Index), len(d.Images)*d.Columns*d.Rows)]
	return &d, nil
}

type VideoShot struct {
	URL  string
	X, Y int
}

func (d *VideoShots) At(seconds float64) VideoShot {
	if d == nil || len(d.Index) == 0 {
		return VideoShot{}
	}
	i := max(0, sort.Search(len(d.Index), func(i int) bool { return float64(d.Index[i]) > seconds })-1)
	return VideoShot{d.Images[i/(d.Columns*d.Rows)], i % d.Columns, i / d.Columns % d.Rows}
}

type Heatmap struct {
	Step   float64
	Values []float64
}
type heatData struct {
	Step   float64 `json:"step_sec"`
	Events struct{ Default []float64 }
}

func (c *Client) FetchHeatmap(ctx context.Context, bvid string, aid, cid int64) (*Heatmap, error) {
	q := url.Values{"aid": {num(aid)}, "bvid": {bvid}, "cid": {num(cid)}, "r": {"loader"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://bvc.bilivideo.com/pbp/data?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	for k, v := range c.StreamHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Origin", site)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bili: heatmap HTTP %d", res.StatusCode)
	}
	var payload struct {
		heatData
		Modules []struct {
			Name   string
			Params struct{ Data heatData }
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 512<<10)).Decode(&payload); err != nil {
		return nil, err
	}
	d := payload.heatData
	for _, m := range payload.Modules {
		if m.Name == "pbp" || m.Name == "" && len(payload.Modules) == 1 {
			d = m.Params.Data
			break
		}
	}
	values := d.Events.Default
	if len(values) < 2 || len(values) > 4096 || d.Step <= 0 {
		return nil, nil
	}
	peak := slices.Max(values)
	if peak <= 0 {
		return nil, nil
	}
	for i, v := range values {
		values[i] = max(0, v) / peak
	}
	return &Heatmap{Step: d.Step, Values: values}, nil
}
