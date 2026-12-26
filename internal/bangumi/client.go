// Package bangumi talks to the Bangumi API independently of the Bilibili client.
package bangumi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	Want     = 1
	Watched  = 2
	Watching = 3
)

type Client struct{ HTTP *http.Client }

func New() Client {
	return Client{HTTP: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type Account struct {
	Username, Nickname string
	Token              string
}

type Subject struct {
	ID         int64
	Type       int
	Name, Date string
	Chinese    string `json:"name_cn"`
	Eps        int
	Infobox    []struct {
		Key   string
		Value json.RawMessage
	}
	Rating struct {
		Rank, Total int
		Count       map[int]int
		Score       float64
	}
}

func (s Subject) Title() string {
	if s.Chinese != "" {
		return s.Chinese
	}
	return s.Name
}

var errNotFound = errors.New("未找到 Bangumi 条目")

func (c Client) request(ctx context.Context, method, path, token string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.bgm.tv/v0"+path, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "PiliFlow/0.1 (https://github.com/ZiyuZ/PiliFlow)")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("无法连接 Bangumi")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("Bangumi 授权失效或权限不足，请重新连接")
	case http.StatusNotFound:
		return errNotFound
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		if out == nil {
			return nil
		}
		if json.NewDecoder(res.Body).Decode(out) != nil {
			return errors.New("无法读取 Bangumi 数据")
		}
		return nil
	default:
		return fmt.Errorf("Bangumi 请求失败（%d）", res.StatusCode)
	}
}

func (c Client) Me(ctx context.Context, token string) (Account, error) {
	var a Account
	err := c.request(ctx, "GET", "/me", token, nil, &a)
	if err == nil && a.Username == "" {
		return Account{}, errors.New("无法读取 Bangumi 账号")
	}
	a.Token = token
	return a, err
}

func (c Client) Search(ctx context.Context, title string) ([]Subject, error) {
	var result struct{ Data []Subject }
	err := c.request(ctx, "POST", "/search/subjects?limit=10", "", map[string]any{"keyword": searchTitle(title), "filter": map[string]any{"type": []int{2}}}, &result)
	return result.Data, err
}

func (c Client) Subject(ctx context.Context, id int64) (Subject, error) {
	var s Subject
	err := c.request(ctx, "GET", fmt.Sprintf("/subjects/%d", id), "", nil, &s)
	if err == nil && (s.ID != id || s.Type != 2) {
		return Subject{}, errors.New("请选择动画条目")
	}
	return s, err
}

// Drop only explicit audio-language labels, keeping editions and story arcs.
func searchTitle(title string) string {
	title = strings.TrimSpace(title)
	for _, suffix := range []string{"中配版", "中文配音", "普通话版", "国语版", "日语版", "原声版", "中配"} {
		for _, tag := range []string{"（" + suffix + "）", "(" + suffix + ")", " " + suffix} {
			if len(title) > len(tag) && strings.HasSuffix(title, tag) {
				return strings.TrimSpace(strings.TrimSuffix(title, tag))
			}
		}
	}
	return title
}

var seasonNumbers = strings.NewReplacer(
	"第一季", "第1季", "第二季", "第2季", "第三季", "第3季", "第四季", "第4季", "第五季", "第5季",
	"第六季", "第6季", "第七季", "第7季", "第八季", "第8季", "第九季", "第9季", "第十季", "第10季",
)

func normalized(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		return unicode.ToLower(r)
	}, searchTitle(s))
	return seasonNumbers.Replace(s)
}

func (s Subject) hasAlias(key string) bool {
	for _, field := range s.Infobox {
		if field.Key != "别名" {
			continue
		}
		var names []struct{ V string }
		if json.Unmarshal(field.Value, &names) != nil {
			var name string
			if json.Unmarshal(field.Value, &name) == nil && normalized(name) == key {
				return true
			}
			continue
		}
		for _, name := range names {
			if normalized(name.V) == key {
				return true
			}
		}
	}
	return false
}

// Match only an unambiguous title. Search order alone cannot identify a season.
func Match(items []Subject, title string, total int) Subject {
	var result Subject
	key := normalized(title)
	if key == "" {
		return result
	}
	for _, s := range items {
		if total > 0 && s.Eps > 0 && total != s.Eps {
			continue
		}
		// Aliases are less specific than primary titles. Require matching
		// episode counts too before using one for progress synchronization.
		if normalized(s.Chinese) != key && normalized(s.Name) != key && !(total > 0 && s.Eps == total && s.hasAlias(key)) {
			continue
		}
		if result.ID != 0 {
			return Subject{}
		}
		result = s
	}
	return result
}

func (c Client) Collection(ctx context.Context, a Account, id int64) (int, error) {
	var col struct{ Type int }
	err := c.request(ctx, "GET", fmt.Sprintf("/users/%s/collections/%d", url.PathEscape(a.Username), id), a.Token, nil, &col)
	if errors.Is(err, errNotFound) {
		return 0, nil
	}
	return col.Type, err
}

func (c Client) SetCollection(ctx context.Context, a Account, id int64, status int) error {
	return c.request(ctx, "POST", fmt.Sprintf("/users/-/collections/%d", id), a.Token, map[string]int{"type": status}, nil)
}

type episodeCollection struct {
	Type    int
	Episode struct {
		ID        int64
		SubjectID int64 `json:"subject_id"`
		Type      int
		Ep, Sort  float64
	}
}

// MarkEpisode only updates one unambiguously numbered regular episode.
func (c Client) MarkEpisode(ctx context.Context, a Account, id int64, title string) (bool, error) {
	title = strings.TrimSpace(title)
	if strings.HasPrefix(title, "第") {
		title = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(title, "第"), "集"), "话")
	}
	n, err := strconv.Atoi(strings.TrimSpace(title))
	if err != nil || n < 1 {
		return false, nil
	}
	status, err := c.Collection(ctx, a, id)
	if err != nil || status != Watching {
		return false, err
	}
	var episodes struct{ Data []episodeCollection }
	err = c.request(ctx, "GET", fmt.Sprintf("/users/-/collections/%d/episodes?episode_type=0&limit=1000", id), a.Token, nil, &episodes)
	if err != nil {
		return false, err
	}
	var target int64
	for _, item := range episodes.Data {
		e := item.Episode
		if e.SubjectID != id || e.Type != 0 || (e.Sort != float64(n) && e.Ep != float64(n)) {
			continue
		}
		if target != 0 || e.ID <= 0 || item.Type == Watched || e.Sort > 0 && e.Ep > 0 && e.Sort != e.Ep {
			return false, nil
		}
		target = e.ID
	}
	if target == 0 {
		return false, nil
	}
	err = c.request(ctx, "PUT", fmt.Sprintf("/users/-/collections/-/episodes/%d", target), a.Token, map[string]int{"type": Watched}, nil)
	return err == nil, err
}
