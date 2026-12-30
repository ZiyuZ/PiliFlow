package app

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func seasonSnapshot(sid, eid int64, title string) tabs.VideoSnapshot {
	id := fmt.Sprintf("ss%d", sid)
	if eid > 0 {
		id = fmt.Sprintf("ep%d", eid)
	}
	if title == "" {
		title = id
	}
	return tabs.VideoSnapshot{ID: id, IsPGC: true, SeasonID: sid, EpisodeID: eid, Title: title}
}

func episodeVideo(s *bili.Season, e bili.Episode) tabs.VideoSnapshot {
	v := seasonSnapshot(s.ID, e.ID, s.Title+" · "+e.Name())
	v.CoverURL = e.Cover
	if v.CoverURL == "" {
		v.CoverURL = s.Cover
	}
	v.AID, v.CID, v.BVID = e.AID, e.CID, e.BVID
	if v.BVID == "" {
		v.BVID = bili.BVIDForAID(e.AID)
	}
	v.DurationSec = float64(e.Duration) / 1000
	v.Author = s.Title
	return v
}

type seasonData struct {
	info    bili.Season
	current tabs.VideoSnapshot
	queue   []tabs.VideoSnapshot
}
type seasonPlayback struct {
	seasonData
	following *ui.Signal[bool]
}

func prepareSeason(s bili.Season, v tabs.VideoSnapshot, resume bool) (seasonData, error) {
	out := seasonData{info: s}
	var e bili.Episode
	var ok bool
	if v.EpisodeID > 0 {
		e, ok = s.Episode(v.EpisodeID)
	}
	if v.EpisodeID == 0 {
		if resume && s.Status.Progress.EpisodeID > 0 {
			e, ok = s.Episode(s.Status.Progress.EpisodeID)
		}
		if !ok && len(s.Episodes) > 0 {
			e, ok = s.Episodes[0], true
			for _, ep := range s.Episodes {
				if ep.ID > 0 && !ep.Preview() && ep.AID > 0 && ep.CID > 0 {
					e = ep
					break
				}
			}
		}
	}
	if !ok || e.ID <= 0 {
		return out, bili.PlaybackRestriction("找不到该剧集，请确认链接是否正确或剧集是否已上线")
	}
	out.current = episodeVideo(&s, e)
	for _, ep := range s.Episodes {
		if ep.ID > 0 && !ep.Preview() && ep.CID > 0 && ep.AID > 0 {
			out.queue = append(out.queue, episodeVideo(&s, ep))
		}
	}
	return out, nil
}

func fetchSeasonData(ctx context.Context, client *bili.Client, v tabs.VideoSnapshot, signed, resume bool) (seasonData, error) {
	s, err := client.FetchSeason(ctx, v.SeasonID, v.EpisodeID)
	if err != nil {
		return seasonData{}, err
	}
	// The public season response can omit account state, even on ep links.
	if signed && s.Status.Progress.EpisodeID == 0 && (s.Status.Follow == 0 || v.EpisodeID == 0 && resume) {
		if st, err := client.FetchSeasonStatus(ctx, s.ID); err == nil {
			s.Status = st
		}
	}
	return prepareSeason(s, v, resume)
}

func (a *App) startSeason(b *playback, v tabs.VideoSnapshot) {
	client := a.bili
	signed := a.auth.Peek().IsSignedIn()
	resume := !a.cfg.Peek().Player.Incognito
	fetchPlayback(a, b.ctx, func(ctx context.Context) (seasonData, error) {
		return fetchSeasonData(ctx, client, v, signed, resume)
	}, func(data seasonData, err error) {
		if a.live.Peek() != b {
			return
		}
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			return
		}
		a.applySeason(b, v, data, nil)
	})
}

func (data *seasonData) detail() *bili.VideoDetail {
	x := data.current
	return &bili.VideoDetail{VideoItem: bili.VideoItem{BVID: x.BVID, AID: x.AID, CID: x.CID, Title: x.Title, Author: x.Author, CoverURL: x.CoverURL, DurationSec: int(x.DurationSec), Desc: data.info.Evaluate}}
}

func (a *App) applySeason(b *playback, v tabs.VideoSnapshot, data seasonData, pre *streamPrefetch) {
	x := data.current
	// A season link becomes an episode tab once its resume point is known.
	if v.ID != x.ID {
		if entry := a.media.entries[v.ID]; entry != nil && a.media.entries[x.ID] == nil {
			a.media.entries[x.ID] = entry
			delete(a.media.entries, v.ID)
		}
	}
	x.PositionSec = v.PositionSec
	state := &seasonPlayback{seasonData: data, following: ui.NewSignal(data.info.Status.Follow > 0)}
	b.vod.season = state
	a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) { x.DrawerTab, x.DrawerOpen = t.DrawerTab, t.DrawerOpen; *t = x })
	b.vod.detail.Set(data.detail())
	if x.CID <= 0 || x.AID <= 0 || x.BVID == "" {
		b.stream.Set(&streamInfo{err: bili.PlaybackRestriction("本集尚未上线，请在「选集」中选择其他集数")})
		return
	}
	a.refreshOpened(x, v.ID, false)
	a.loadPartWithPrefetch(b, 0, x.PositionSec, 0, pre)
	b.vod.oid = x.AID
	a.openVideoComments(b)
}

func (a *App) seasonQueue(id tabs.TabID) []tabs.VideoSnapshot {
	if b := a.drawerPlayback(id); b.isVOD() && b.vod.detail.Get() != nil && b.vod.season != nil {
		return b.vod.season.queue
	}
	return nil
}

func (a *App) toggleSeason(b *playback) {
	if !a.requireLogin() || b.vod.busy.Peek() || b.ctx.Err() != nil {
		return
	}
	state := b.vod.season
	next, id, client := !state.following.Peek(), state.info.ID, a.bili
	b.vod.busy.Set(true)
	fetchPlayback(a, b.ctx, func(ctx context.Context) (bool, error) { return next, client.FollowSeason(ctx, id, next) }, func(on bool, err error) {
		b.vod.busy.Set(false)
		if err != nil {
			a.writeError(err)
			return
		}
		state.following.Set(on)
		for tab, cached := range a.savedVOD {
			if cached.season.info.ID == id {
				cached.season.info.Status.Follow = int(boolCount(on))
				a.savedVOD[tab] = cached
			}
		}
		for _, other := range a.warmPlaybacks {
			if other.isVOD() && other.vod.season != nil && other.vod.season.info.ID == id {
				other.vod.season.following.Set(on)
			}
		}
		if active := a.live.Peek(); active.isVOD() && active.vod.season != nil && active.vod.season.info.ID == id {
			active.vod.season.following.Set(on)
		}
		if k := a.libraryKind.Peek(); k > 0 && k != librarySubscriptions && a.tabs.ActiveID.Peek() == tabs.BrowseTabID && a.tabs.BrowseSec.Peek() == tabs.SectionFavorites {
			a.loadLibrary(k, false)
		}
	})
}

func (a *App) seasonOverview(b *playback, p theme.Palette) {
	state := b.vod.season
	season := &state.info
	ui.Text(season.Title).Style(theme.SectionTitle, s.TextColor(p.Text))
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		if season.Rating.Score > 0 {
			w.Badge(p, fmt.Sprintf("B 站 %.1f 分", season.Rating.Score))
		}
		update := season.NewEP.Desc
		if season.Publish.Finished == 1 {
			update = "已完结"
		}
		if season.Total > 0 {
			if update != "" {
				update += " · "
			}
			update += fmt.Sprintf("共 %d 集", season.Total)
		}
		ui.Text(update).Style(theme.Caption, s.TextColor(p.TextMuted))
	})
	a.bangumiOverview(b, p)
	ui.Dynamic(func() {
		label := "追番"
		if season.Type != 1 && season.Type != 4 {
			label = "追剧"
		}
		if state.following.Get() {
			label = "已" + label
		}
		if b.vod.busy.Get() {
			label = "处理中…"
		}
		w.ActionButton(ui.Button(""), w.Bookmark, label).OnClick(func() { a.toggleSeason(b) })
	})
	ui.Text(state.current.Title).Style(theme.CardTitle)
	w.CopyableText(season.Evaluate, nil).Style(theme.Body, s.LineHeight(1.55), s.TextColor(p.TextSecondary))
}

func (a *App) seasonEpisodes(b *playback, p theme.Palette) {
	state := b.vod.season
	season := &state.info
	if len(season.Seasons) > 1 {
		w.FilterStrip(p, ui.NewScrollState(), "季度", func(add w.FilterButton) {
			for _, item := range season.Seasons {
				title := item.SeasonTitle
				if title == "" {
					title = item.Title
				}
				add(title, func() bool { return item.ID == season.ID }, func() {
					if item.ID != season.ID {
						a.openSeasonPart(seasonSnapshot(item.ID, 0, title))
					}
				})
			}
		}).Style(s.Width(s.Fill))
	}
	section := func(title string, episodes []bili.Episode) {
		if len(episodes) == 0 {
			return
		}
		ui.Text(title).Style(theme.CardTitle, s.Padding(0, 4))
		for _, e := range episodes {
			active := e.ID == state.current.EpisodeID
			ui.ButtonBase().Label("播放 "+e.Name()).Style(theme.HoverMotion(), s.Width(s.Fill), s.Padding(9), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), s.When(active, s.TextColor(p.AccentText), s.Background(p.AccentSoft))).OnClick(func() {
				if !active {
					a.openSeasonPart(episodeVideo(season, e))
				}
			}).Children(func() {
				ui.Text(e.Name()).TooltipTruncated().Style(theme.Body, s.Grow(1), s.MinWidth(0), s.MaxLines(2))
				if e.Badge != "" {
					w.Badge(p, e.Badge)
				}
				if e.Duration > 0 {
					ui.Text(stamp(seconds(float64(e.Duration)/1000))).Style(theme.Caption, s.TextColor(p.TextMuted))
				}
			})
		}
	}
	section("正片", season.Episodes)
	for _, sec := range season.Sections {
		section(sec.Title, sec.Episodes)
	}
}

func (a *App) openSeasonPart(v tabs.VideoSnapshot) {
	id := a.openVideoTab(v)
	a.tabs.UpdateVideo(id, func(t *tabs.VideoSnapshot) { t.DrawerOpen = true; t.DrawerTab = tabs.DrawerTabEpisodes })
	a.playTab(id, false)
}
