package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bangumi"
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type bangumiTransport func(*http.Request) string

func TestBangumiScorePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "bangumi-scores.json")
	a, _, _ := batchPlayback(t)
	var writes []func()
	a.SetShutdownRunner(func(write func()) { writes = append(writes, write) })
	a.AttachBangumiScores(path, nil)
	a.bgm.rememberScore("12", 8.2)
	a.bgm.rememberScore("12", 8.2)
	a.bgm.rememberScore("12", 8.3)
	if len(writes) != 2 {
		t.Fatal("unchanged rating triggered a write", len(writes))
	}
	writes[1]()
	writes[0]()
	scores, err := store.LoadBangumiScores(path)
	if err != nil || scores["12"] != 8.3 {
		t.Fatal(scores, err)
	}
	restarted, _, _ := batchPlayback(t)
	restarted.AttachBangumiScores(path, scores)
	poster := restarted.posterScores(bili.SeasonBrief{ID: 12})
	if ui.Untrack(poster) != "" {
		t.Fatal("disabled service exposed a saved rating")
	}
	restarted.change(func(c *store.Config) { c.Bangumi.Enabled = true })
	if got := ui.Untrack(poster); got != "Bangumi 8.3" {
		t.Fatal(got)
	}
	restarted.SetShutdownRunner(func(write func()) { write() })
	restarted.bindBangumi("12", 34)
	scores, err = store.LoadBangumiScores(path)
	if err != nil || len(scores) != 0 {
		t.Fatal("old score survived remapping", scores, err)
	}
}

func (f bangumiTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(req)))}, nil
}

func TestBangumiOverviewAndSync(t *testing.T) {
	a, b, post := batchPlayback(t)
	a.tabs.SetPlaying(b.id)
	b.stream.Set(&streamInfo{})
	d, err := prepareSeason(bili.Season{ID: 9, Type: 1, Title: "测试番剧", Total: 12, Episodes: []bili.Episode{{ID: 32, AID: 11, CID: 12, Title: "第2话"}}}, seasonSnapshot(9, 32, ""), false)
	if err != nil {
		t.Fatal(err)
	}
	b.vod.season = &seasonPlayback{seasonData: d, following: ui.NewSignal(false)}
	g := a.bgm
	g.ready.Set(true)
	scores := a.posterScores(bili.SeasonBrief{ID: 9, Score: 9.1})
	g.account.Set(&bangumi.Account{Username: "tester", Token: "test-token"})
	var marked, added bool
	g.client.HTTP.Transport = bangumiTransport(func(r *http.Request) string {
		if r.URL.Path == "/v0/search/subjects" {
			if r.Header.Get("Authorization") != "" {
				t.Error("unexpected credentials on search")
			}
			return `{"data":[{"id":25,"type":2,"name_cn":"测试番剧","eps":12,"rating":{"score":8.2,"rank":567,"total":2,"count":{"8":2}}}]}`
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing token")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v0/users/tester/collections/25":
			if added {
				return `{"type":3}`
			}
			return `{"type":1}`
		case "POST /v0/users/-/collections/25":
			data, _ := io.ReadAll(r.Body)
			added = strings.TrimSpace(string(data)) == `{"type":3}`
		case "GET /v0/users/-/collections/25/episodes":
			return `{"data":[{"type":0,"episode":{"id":100,"subject_id":25,"sort":2,"ep":2,"type":0}}]}`
		case "PUT /v0/users/-/collections/-/episodes/100":
			data, _ := io.ReadAll(r.Body)
			marked = strings.TrimSpace(string(data)) == `{"type":2}`
		default:
			t.Error("unexpected request", r.URL.Path)
		}
		return ""
	})
	a.change(func(c *store.Config) { c.Bangumi.Enabled = true })
	v := ui.NewTester(func() { a.watchBangumi(); a.seasonOverview(b, theme.Dark) }, 410, 630)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	step()
	awaitDispatch(t, post)()
	step()
	if got := ui.Untrack(scores); got != "B站 9.1\nBangumi 8.2" {
		t.Fatal(got)
	}
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
		step()
	}
	click("Bangumi 评分分布")
	click("关闭评分分布")
	click("匹配 Bangumi 条目")
	click("关闭条目匹配")
	click("在看")
	awaitDispatch(t, post)()
	step()
	if !added || g.view.Peek().status != 3 || g.syncCtx != nil {
		t.Fatal("collection update must not enable automatic marking")
	}
	a.change(func(c *store.Config) { c.Bangumi.AutoMark = true })
	a.ctrl.Status.Set(player.Playing)
	step()
	a.ctrl.Status.Set(player.Ended)
	step()
	awaitDispatch(t, post)()
	if !marked {
		t.Fatal("regular episode not marked")
	}
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	step()
	if g.view.Peek() != nil || g.syncCtx != nil {
		t.Fatal("private browsing must suspend Bangumi")
	}
	if got := ui.Untrack(scores); got != "B站 9.1" {
		t.Fatal(got)
	}
}

func TestBangumiSettingsOptIn(t *testing.T) {
	a, _, _ := batchPlayback(t)
	v := ui.NewTester(func() { a.bangumiSettings(theme.Dark) }, 640, 520)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	step()
	if _, found := v.Find("连接账号"); found || a.cfg.Peek().Bangumi.Enabled {
		t.Fatal("service should start disabled")
	}
	for _, label := range []string{"启用 Bangumi", "连接账号", "关闭连接窗口"} {
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
	}
	a.bgm.account.Set(&bangumi.Account{Username: "tester"})
	step()
	if _, found := v.Find("看完后自动标记"); !found || a.cfg.Peek().Bangumi.AutoMark {
		t.Fatal("account connection must leave automatic marking off")
	}
}

func TestBangumiConservativeMatch(t *testing.T) {
	one := bangumi.Subject{ID: 1, Chinese: "作品", Eps: 12}
	two := bangumi.Subject{ID: 2, Chinese: "作品", Eps: 12}
	for _, query := range []string{"作品", "作品第二季"} {
		if bangumi.Match([]bangumi.Subject{one, two}, query, 12).ID != 0 {
			t.Fatal("ambiguous subject")
		}
	}
	if bangumi.Match([]bangumi.Subject{one}, "作品", 24).ID != 0 {
		t.Fatal("different episode count")
	}
	var titles []bangumi.Subject
	if err := json.Unmarshal([]byte(`[{"id":7,"name_cn":"作品 第二季","eps":12,"infobox":[{"key":"别名","value":[{"v":"别名 第二季"}]}]}]`), &titles); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"作品 第２季（中配版）", "别名 第2季"} {
		if bangumi.Match(titles, title, 12).ID != 7 {
			t.Fatal(title)
		}
	}
	for _, title := range []string{"作品 第三季", "作品 第二季 特别篇", "别名"} {
		if bangumi.Match(titles, title, 12).ID != 0 {
			t.Fatal(title)
		}
	}
	c := bangumi.New()
	for _, item := range []string{`{"type":2,"episode":{"id":8,"subject_id":1,"ep":1,"sort":1}}`, `{"episode":{"id":8,"subject_id":1,"ep":1,"sort":13}}`, `{"episode":{"id":8,"subject_id":1,"ep":1,"type":1}}`, `{"episode":{"id":8,"subject_id":1,"ep":1}},{"episode":{"id":9,"subject_id":1,"ep":1}}`} {
		c.HTTP.Transport = bangumiTransport(func(r *http.Request) string {
			if r.Method != "GET" {
				t.Fatal("unexpected write")
			}
			if strings.HasSuffix(r.URL.Path, "/episodes") {
				return fmt.Sprintf(`{"data":[%s]}`, item)
			}
			return `{"type":3}`
		})
		if ok, err := c.MarkEpisode(t.Context(), bangumi.Account{Username: "test"}, 1, "1"); ok || err != nil {
			t.Fatal(item, err)
		}
	}
}
