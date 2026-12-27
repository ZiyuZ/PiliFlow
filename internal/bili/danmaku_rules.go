package bili

import (
	"context"
	"strings"
)

type DanmakuRules struct{ Keywords, Regex, Users []string }

func (r DanmakuRules) Count() int {
	return len(r.Keywords) + len(r.Regex) + len(r.Users)
}

func (c *Client) DanmakuRules(ctx context.Context) (DanmakuRules, error) {
	var data struct {
		Rule []struct {
			Type   int
			Filter string
		}
	}
	var out DanmakuRules
	if err := c.get(ctx, "/x/dm/filter/user", nil, &data); err != nil {
		return out, err
	}
	for _, r := range data.Rule {
		value := strings.TrimSpace(r.Filter)
		if value == "" {
			continue
		}
		switch r.Type {
		case 0:
			out.Keywords = append(out.Keywords, value)
		case 1:
			out.Regex = append(out.Regex, value)
		case 2:
			out.Users = append(out.Users, value)
		}
	}
	return out, nil
}
