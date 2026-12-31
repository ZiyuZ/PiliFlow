//go:build !release

package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type cpuTimes struct{ total, idle, process uint64 }

func (c cpuTimes) usage(prev cpuTimes) string {
	if prev.total == 0 || c.total <= prev.total || c.idle < prev.idle || c.process < prev.process {
		return "—"
	}
	total := c.total - prev.total
	percent := func(t uint64) float64 { return 100 * float64(min(t, total)) / float64(total) }
	return fmt.Sprintf("%.1f%% / %.1f%%", 100-percent(c.idle-prev.idle), percent(c.process-prev.process))
}

type playbackLoad struct {
	cpu   string
	delay time.Duration
}

type playbackSample struct {
	at       time.Time
	stream   int
	kind     player.MediaKind
	status   player.BackendStatus
	position time.Duration
	rate     float64
	load     playbackLoad
	diag     player.Diagnostics
}

type playbackLog struct {
	samples [120]playbackSample
	count   int
	latest  *ui.Signal[playbackLoad]
}

func (a *App) watchPlaybackLog() {
	log := &a.playLog
	log.latest = ui.NewSignal(playbackLoad{})
	c := a.ctrl
	stream := 0
	ui.Watch(func() string { return c.Source.Get().ID }, func(_, _ string) { stream++ })
	ui.Watch(func() bool {
		switch c.Status.Get() {
		case player.Loading, player.Playing, player.Buffering:
			return true
		}
		return false
	}, func(active, _ bool) {
		log.latest.Set(playbackLoad{})
		if !active {
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		go monitorPlayback(ctx, a.post, func(load playbackLoad) {
			log.samples[log.count%len(log.samples)] = playbackSample{time.Now(), stream, c.Source.Peek().Kind, c.Status.Peek(), c.Position.Peek(), c.Rate.Peek(), load, c.Diag.Peek()}
			log.count++
			log.latest.Set(load)
		})
	})
}

// Keep at most one UI probe outstanding, even if the window stops responding.
func monitorPlayback(ctx context.Context, post func(func()), record func(playbackLoad)) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{}, 1)
	prev := readCPUTimes()
	last := time.Now()
	var peak time.Duration // UI thread only
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		sample := time.Since(last) >= time.Second-10*time.Millisecond
		var cpu string
		if sample {
			now := readCPUTimes()
			cpu = now.usage(prev)
			prev, last = now, time.Now()
		}
		sent := time.Now()
		post(func() {
			defer func() { done <- struct{}{} }()
			if ctx.Err() != nil {
				return
			}
			peak = max(peak, time.Since(sent))
			if sample {
				record(playbackLoad{cpu, peak})
				peak = 0
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
	}
}

func (a *App) exportPlaybackLog() {
	log := &a.playLog
	if log.count == 0 {
		a.toast("暂无记录，请先播放几秒视频")
		return
	}
	samples := make([]playbackSample, 0, min(len(log.samples), log.count))
	for i := log.count - cap(samples); i < log.count; i++ {
		samples = append(samples, log.samples[i%len(log.samples)])
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出播放诊断", DefaultPath: time.Now().Format("PiliFlow-20060102-150405.txt"), Filters: []mygo.FileFilter{{Name: "文本文件", Extensions: []string{"txt"}}}})
	if err != nil {
		a.toast("无法打开保存窗口")
		return
	}
	if path == "" {
		return
	}
	a.finish(func() {
		err := os.WriteFile(path, formatPlaybackLog(samples), 0600)
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			if err != nil {
				a.toast("播放诊断保存失败 · " + err.Error())
				return
			}
			a.toast("播放诊断已导出")
		})
	})
}

func formatPlaybackLog(samples []playbackSample) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "PiliFlow %s · 播放诊断 · %d 条记录\n", version.Current().Version, len(samples))
	b.WriteString("CPU 为整机 / PiliFlow 占整机的比例。界面延迟为本次采样间隔内探测到的最大排队时间。\n缓冲耗尽时优先排查数据读取和线路。缓冲充足但持续掉帧时关注解码、渲染与系统负载。未采集 GPU，单项指标不能确定原因。\n\n")
	b.WriteString("本地时间\t片段\t类型\t状态\t进度秒\t倍速\t诊断\tCPU 整机 / 应用\t界面延迟ms\t缓冲秒\t读取速度\t缓存到尾\t等待缓存\t跳转中\t帧率 片源/输出/提交\t最长帧间隔ms\t近期掉帧\t累计掉帧 渲染/解码\t片源尺寸\t编码\t硬解\t渲染路径\t仅音频\t隐藏画面\t引擎\n")
	for _, s := range samples {
		d := s.diag
		_, hint := d.StutterDiagnosis(s.kind == player.KindLive, s.status, s.rate)
		fmt.Fprintf(&b, "%s\t%d\t%s\t%s\t%.2f\t%.2f\t%s\t%s\t%d\t%.2f\t%s\t%t\t%t\t%t\t%.1f/%.1f/%.1f\t%d\t%d\t%d/%d\t%dx%d\t%s\t%s\t%s\t%t\t%t\t%s %s\n",
			s.at.Format("2006-01-02 15:04:05.000"), s.stream, s.kind, s.status, s.position.Seconds(), s.rate, hint, s.load.cpu, s.load.delay.Milliseconds(), d.CacheDurationSec, cacheSpeed(d), d.CacheEOF, d.PausedForCache, d.Seeking, d.FPS, d.ActualFPS, d.RenderFPS, d.MaxFrameGap.Milliseconds(), d.RecentDrops, d.DroppedFrames, d.DecoderDroppedFrames, d.Width, d.Height, d.VideoCodec, d.HWDec, d.RenderPath, d.AudioOnly, d.VideoHidden, d.BackendName, d.EngineVersion)
	}
	return []byte(b.String())
}
