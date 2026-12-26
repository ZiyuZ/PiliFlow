package app

import (
	"context"
	"log"
	"maps"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/ZiyuZ/PiliFlow/internal/bangumi"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/egoist/mygo/ui"
)

type bangumiState struct {
	client      bangumi.Client
	account     *ui.Signal[*bangumi.Account]
	busy, ready *ui.Signal[bool]
	view        *ui.Signal[*bangumiView]
	retry       *ui.Signal[int]
	cached      *bangumiView
	scores      *ui.Signal[map[string]float64]
	saveScores  func(map[string]float64)
	syncCtx     context.Context
}

func newBangumiState() *bangumiState {
	return &bangumiState{
		client: bangumi.New(), account: ui.NewSignal[*bangumi.Account](nil),
		busy: ui.NewSignal(false), ready: ui.NewSignal(false),
		view: ui.NewSignal[*bangumiView](nil), retry: ui.NewSignal(0),
		scores: ui.NewSignalFunc(map[string]float64{}, nil),
	}
}

// AttachBangumiScores keeps ratings independent of tab restoration. The UI
// publishes immutable maps, so only background writers need to serialize.
func (a *App) AttachBangumiScores(path string, initial map[string]float64) {
	if initial != nil {
		a.bgm.scores.Set(initial)
	}
	if path == "" {
		return
	}
	var writeMu sync.Mutex
	var latest atomic.Uint64
	a.bgm.saveScores = func(scores map[string]float64) {
		revision := latest.Add(1)
		a.finish(func() {
			writeMu.Lock()
			defer writeMu.Unlock()
			if revision != latest.Load() {
				return
			}
			if err := store.SaveBangumiScores(path, scores); err != nil {
				log.Print(err)
			}
		})
	}
}

func (g *bangumiState) rememberScore(season string, score float64) {
	old := g.scores.Peek()
	if old[season] == score {
		return
	}
	next := maps.Clone(old)
	if score > 0 {
		next[season] = score
	} else {
		delete(next, season)
	}
	g.scores.Set(next)
	if g.saveScores != nil {
		g.saveScores(next)
	}
}

type bangumiQuery struct {
	season  string
	title   string
	total   int
	binding int64
	account *bangumi.Account
	retry   int
}

type bangumiView struct {
	key             bangumiQuery
	candidates      []bangumi.Subject
	subject         bangumi.Subject
	status          int
	loading, saving bool
	err             error
}

func (a *App) bangumiQuery() bangumiQuery {
	cfg := a.cfg.Get()
	if !cfg.Bangumi.Enabled || cfg.Player.Incognito || !a.bgm.ready.Get() {
		return bangumiQuery{}
	}
	b := a.live.Get()
	if !b.isVOD() || b.vod.detail.Get() == nil || b.vod.season == nil {
		return bangumiQuery{}
	}
	info := &b.vod.season.info
	if info.ID <= 0 || info.Title == "" || (info.Type != 1 && info.Type != 4) {
		return bangumiQuery{}
	}
	key := strconv.FormatInt(info.ID, 10)
	return bangumiQuery{key, info.Title, info.Total, cfg.Bangumi.Subjects[key], a.bgm.account.Get(), a.bgm.retry.Get()}
}

func (a *App) watchBangumi() {
	g := a.bgm
	ui.Watch(func() bool { return a.cfg.Get().Bangumi.Enabled }, func(enabled, _ bool) {
		if !enabled {
			g.cached = nil
			return
		}
		if !g.ready.Peek() && !g.busy.Peek() {
			a.updateBangumiAccount(loadBangumiAccount)
		}
	})
	ui.Watch(a.bangumiQuery, func(key, _ bangumiQuery) {
		if key.season == "" {
			g.view.Set(nil)
			return
		}
		if g.cached != nil && g.cached.key == key {
			g.rememberScore(key.season, g.cached.subject.Rating.Score)
			g.view.Set(g.cached)
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		g.view.Set(&bangumiView{key: key, loading: true})
		client := g.client
		fetchPlayback(a, ctx, func(ctx context.Context) (*bangumiView, error) {
			v := &bangumiView{key: key}
			var err error
			if key.binding > 0 {
				v.subject, err = client.Subject(ctx, key.binding)
			} else {
				v.candidates, err = client.Search(ctx, key.title)
				v.subject = bangumi.Match(v.candidates, key.title, key.total)
			}
			if err == nil && v.subject.ID > 0 && key.account != nil {
				v.status, err = client.Collection(ctx, *key.account, v.subject.ID)
			}
			return v, err
		}, func(v *bangumiView, err error) {
			if ui.Untrack(a.bangumiQuery) != key {
				return
			}
			v.err = err
			if err == nil || v.subject.ID > 0 {
				g.rememberScore(key.season, v.subject.Rating.Score)
			}
			if err == nil {
				g.cached = v
			}
			g.view.Set(v)
		})
	})
	// A completed episode can finish syncing after auto-advance. Cancel on
	// disconnect, privacy changes or opting out, independently of the next tab.
	ui.Watch(func() *bangumi.Account {
		c := a.cfg.Get()
		if !c.Bangumi.Enabled || !c.Bangumi.AutoMark || c.Player.Incognito {
			return nil
		}
		return g.account.Get()
	}, func(account, _ *bangumi.Account) {
		g.syncCtx = nil
		if account == nil {
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		g.syncCtx = ctx
	})
	ui.Watch(a.ctrl.Status.Get, func(status, previous player.BackendStatus) {
		if status == player.Ended && (previous == player.Playing || previous == player.Buffering || previous == player.Paused) {
			a.markBangumiEpisode()
		}
	})
}

func (a *App) setBangumiStatus(v *bangumiView, status int) {
	g := a.bgm
	if v != g.view.Peek() || v.key.account == nil || v.saving || v.status == status || ui.Untrack(a.bangumiQuery) != v.key {
		return
	}
	pending := *v
	pending.saving = true
	g.view.Set(&pending)
	g.cached = nil
	client := g.client
	fetchPlayback(a, a.lifetime, func(ctx context.Context) (int, error) {
		return status, client.SetCollection(ctx, *v.key.account, v.subject.ID, status)
	}, func(status int, err error) {
		if g.view.Peek() != &pending || ui.Untrack(a.bangumiQuery) != v.key {
			return
		}
		if err != nil {
			a.toast(err.Error())
			g.view.Set(v)
			return
		}
		next := *v
		next.status = status
		g.cached = &next
		g.view.Set(&next)
	})
}

func (a *App) markBangumiEpisode() {
	g := a.bgm
	v, b := g.view.Peek(), a.live.Peek()
	if g.syncCtx == nil || !a.cfg.Peek().Bangumi.AutoMark || v == nil || v.key.account == nil || v.status != bangumi.Watching || v.saving || v.err != nil || ui.Untrack(a.bangumiQuery) != v.key {
		return
	}
	if b.vod.preview || b.stream.Peek() == nil || b.stream.Peek().err != nil || a.tabs.PlayingID.Peek() != b.id {
		return
	}
	state := b.vod.season
	for _, e := range state.info.Episodes {
		if e.ID != state.current.EpisodeID || e.Preview() {
			continue
		}
		client := g.client
		fetchPlayback(a, g.syncCtx, func(ctx context.Context) (bool, error) {
			return client.MarkEpisode(ctx, *v.key.account, v.subject.ID, e.Title)
		}, func(marked bool, err error) {
			if err != nil {
				a.toast("Bangumi 未同步 · " + err.Error())
			} else if marked {
				a.toast("Bangumi 已标记看过 · " + state.current.Title)
			}
		})
		return
	}
}

func (a *App) bindBangumi(season string, id int64) {
	if a.cfg.Peek().Bangumi.Subjects[season] == id {
		return
	}
	a.bgm.rememberScore(season, 0)
	a.change(func(c *store.Config) {
		if id == 0 {
			delete(c.Bangumi.Subjects, season)
			return
		}
		if c.Bangumi.Subjects == nil {
			c.Bangumi.Subjects = map[string]int64{}
		}
		c.Bangumi.Subjects[season] = id
	})
}
