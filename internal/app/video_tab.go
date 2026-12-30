package app

import (
	"context"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

// A tab owns user input and reading position even with no player attached.
// Replacing a continuous-view video ends the old discussion like a close.
type videoTabData struct {
	tabCtx context.Context
	cancel context.CancelFunc
	*commentState
	relatedLoading              bool
	related                     *ui.Signal[*result[bili.VideoItem]]
	relatedScroll, authorScroll *ui.ScrollState
	authorVideos                *feed
	choices                     map[int64]subtitleChoice
}

type subtitleChoice struct {
	primary, secondary int64
	local              []bili.SubtitleCue
}

func (a *App) newVideoPlayback(id tabs.TabID) *playback {
	data := a.tabData[id]
	if data == nil {
		ctx, cancel := context.WithCancel(a.session)
		data = &videoTabData{
			tabCtx: ctx, cancel: cancel, commentState: newCommentState(ctx, 0, 1), choices: make(map[int64]subtitleChoice),
			related: ui.NewSignal((*result[bili.VideoItem])(nil)), relatedScroll: ui.NewScrollState(),
			authorVideos: newFeed(), authorScroll: ui.NewScrollState(),
		}
		a.tabData[id] = data
	}
	ctx, cancel := context.WithCancel(a.session)
	return makePlayback(ctx, cancel, id, data)
}

func (a *App) releaseVideoTab(id tabs.TabID) {
	if data := a.tabData[id]; data != nil {
		data.cancel()
		delete(a.tabData, id)
	}
	a.media.forget(id, a.tabs.Tabs.Peek())
}

func (a *App) rememberSubtitles(b *playback) {
	if !b.isVOD() || b.vod.dmCID <= 0 {
		return
	}
	data := a.tabData[b.id]
	if data == nil || data != b.vod.videoTabData {
		return
	}
	v := b.vod
	choice := subtitleChoice{primary: v.activeSub.Peek(), secondary: v.secondary.activeSub.Peek()}
	if choice.primary == -1 {
		choice.local = v.subCues.Peek()
	}
	data.choices[v.dmCID] = choice
}

func (a *App) restoreSubtitles(b *playback, cid int64, tracks []bili.SubtitleTrack) {
	v := b.vod
	if v.activeSub.Peek() != 0 || v.cancelImport != nil {
		return
	}
	if d := a.tabData[b.id]; d == v.videoTabData && d != nil {
		if selected, ok := d.choices[cid]; ok {
			if selected.primary == 0 {
				return
			}
			if selected.primary == -1 {
				v.activeSub.Set(-1)
				v.subCues.Set(selected.local)
			}
			for _, track := range tracks {
				if track.ID == selected.primary {
					a.selectSubtitle(b, track)
					break
				}
			}
			if v.activeSub.Peek() != 0 {
				for _, track := range tracks {
					if track.ID == selected.secondary {
						a.setTrack(b, &v.secondary, track)
						break
					}
				}
				return
			}
		}
	}
	if t := preferredSubtitle(tracks, a.cfg.Peek().Player.SubtitlePref); t.ID != 0 {
		a.selectSubtitle(b, t)
	}
}
