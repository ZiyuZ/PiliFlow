package app

import (
	"context"
	"fmt"
	"os"
	"runtime/metrics"
	"slices"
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
	cpu      string
	delay    time.Duration
	delayAt  time.Time
	gc, draw time.Duration
	drawAt   time.Time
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
	frame    player.FrameStats
	gap      time.Duration
}

type playbackLog struct {
	recording bool
	stream    int
	samples   []playbackSample
	count     int
	latest    *ui.Signal[playbackLoad]
	peakDraw  time.Duration
	drawAt    time.Time
	incident  []playbackSample
	remaining int
}

func (log *playbackLog) finishDanmakuDraw(start time.Time) {
	if elapsed := time.Since(start); elapsed > log.peakDraw {
		log.peakDraw, log.drawAt = elapsed, start
	}
}

func (log *playbackLog) recent(limit int) []playbackSample {
	n := min(limit, log.count, len(log.samples))
	out := make([]playbackSample, 0, n)
	for i := log.count - n; i < log.count; i++ {
		out = append(out, log.samples[i%len(log.samples)])
	}
	return out
}

func (log *playbackLog) add(s playbackSample) {
	log.samples[log.count%len(log.samples)] = s
	log.count++
	if log.remaining > 0 {
		log.incident = append(log.incident, s)
		log.remaining--
		return
	}
	if s.trigger() != "" {
		log.incident = log.recent(7)
		log.remaining = 5
	}
}

func (s playbackSample) trigger() string {
	d := s.diag
	if s.status != player.Playing || d.Seeking || d.VideoHidden || d.AudioOnly || d.PausedForCache {
		return ""
	}
	fps := d.FPS * s.rate
	// Slow playback and low frame rates can legitimately space pictures apart.
	longGap := fps > 0 && s.gap.Seconds() >= max(.075, 2.5/fps)
	var reasons []string
	if longGap {
		reasons = append(reasons, "提交间隔过长")
	}
	if s.load.delay >= 60*time.Millisecond {
		reasons = append(reasons, "界面排队")
	}
	if s.frame.TextureSkips > 0 {
		reasons = append(reasons, "纹理不可用")
	}
	if s.frame.MaxWork >= 40*time.Millisecond {
		reasons = append(reasons, "取帧耗时较长")
	}
	if s.load.draw >= 32*time.Millisecond {
		reasons = append(reasons, "弹幕绘制耗时较长")
	}
	if s.load.gc >= 32*time.Millisecond {
		reasons = append(reasons, "GC 暂停较长")
	}
	return strings.Join(reasons, "、")
}

func (a *App) watchPlaybackLog() {
	log := &a.playLog
	if log.samples == nil {
		log.samples = make([]playbackSample, 120)
	}
	log.recording = true
	player.EnableFrameTiming(true)
	ui.OnCleanup(func() {
		log.recording = false
		player.EnableFrameTiming(false)
	})
	c := a.ctrl
	var frame player.FrameStats
	var gap time.Duration
	ui.Watch(func() string { return c.Source.Get().ID }, func(_, _ string) { log.stream++; frame = player.FrameStats{}; gap = 0; log.remaining = 0 })
	// The renderer publishes at frame boundaries, independently of the CPU ticker.
	ui.Watch(func() time.Time { return c.Diag.Get().GapAt }, func(at, _ time.Time) {
		if at.IsZero() {
			return
		}
		d := c.Diag.Peek()
		if d.MaxFrameGap > gap {
			gap, frame.GapAt = d.MaxFrameGap, at
		}
		if d.MaxWork > frame.MaxWork {
			frame.MaxWork, frame.WorkAt = d.MaxWork, d.WorkAt
			frame.BeforeRender, frame.NativeRender, frame.AfterRender = d.BeforeRender, d.NativeRender, d.AfterRender
		}
		frame.TextureSkips += d.TextureSkips
	})
	ui.Watch(func() bool {
		switch c.Status.Get() {
		case player.Loading, player.Playing, player.Buffering:
			return true
		}
		return false
	}, func(active, _ bool) {
		log.latest.Set(playbackLoad{})
		log.peakDraw, log.drawAt = 0, time.Time{}
		frame, gap = player.FrameStats{}, 0
		if !active {
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		go monitorPlayback(ctx, a.post, func(load playbackLoad) {
			load.draw, load.drawAt = log.peakDraw, log.drawAt
			log.peakDraw, log.drawAt = 0, time.Time{}
			log.add(playbackSample{time.Now(), log.stream, c.Source.Peek().Kind, c.Status.Peek(), c.Position.Peek(), c.Rate.Peek(), load, c.Diag.Peek(), frame, gap})
			frame, gap = player.FrameStats{}, 0
			log.latest.Set(load)
		})
	})
}

// Keep at most one UI probe outstanding, even if the window stops responding.
func monitorPlayback(ctx context.Context, post func(func()), record func(playbackLoad)) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{}, 1)
	prev := readCPUTimes()
	last := time.Now()
	var peak time.Duration // UI thread only
	var peakAt time.Time
	gc := newGCPauseReader()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		sample := time.Since(last) >= time.Second-10*time.Millisecond
		var cpu string
		var pause time.Duration
		if sample {
			now := readCPUTimes()
			cpu = now.usage(prev)
			pause = gc()
			prev, last = now, time.Now()
		}
		sent := time.Now()
		post(func() {
			defer func() { done <- struct{}{} }()
			if ctx.Err() != nil {
				return
			}
			if elapsed := time.Since(sent); elapsed > peak {
				peak, peakAt = elapsed, sent
			}
			if sample {
				record(playbackLoad{cpu: cpu, delay: peak, delayAt: peakAt, gc: pause})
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
	samples := log.recent(len(log.samples))
	incident := slices.Clone(log.incident)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出播放诊断", DefaultPath: time.Now().Format("PiliFlow-20060102-150405.txt"), Filters: []mygo.FileFilter{{Name: "文本文件", Extensions: []string{"txt"}}}})
	if err != nil {
		a.toast("无法打开保存窗口")
		return
	}
	if path == "" {
		return
	}
	a.finish(func() {
		err := os.WriteFile(path, formatPlaybackLog(samples, incident), 0600)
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

func formatPlaybackLog(samples, incident []playbackSample) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "PiliFlow %s · 播放诊断 · %d 条记录\n", version.Current().Version, len(samples))
	b.WriteString("CPU 为整机 / PiliFlow 占整机的比例。界面延迟为本次采样间隔内探测到的最大排队时间。\n缓冲耗尽时优先排查数据读取和线路。缓冲充足但持续掉帧时关注解码、渲染与系统负载。未采集 GPU，单项指标不能确定原因。\n\n")
	b.WriteString("耗时为采样间隔内的峰值。帧统计在约一秒的渲染窗口结束后发布，请按事件时间对照。GC 暂停为直方图区间下界。时间为本地时间，— 表示无数据。\n")
	if len(incident) > 0 {
		b.WriteString("\n最近一次异常附近的记录（可能与下方重叠）\n")
		for _, v := range incident {
			if why := v.trigger(); why != "" {
				fmt.Fprintf(&b, "%s · 进度 %.1f 秒 · %s\n", eventTime(v.at), v.position.Seconds(), why)
			}
		}
		writeSamples(&b, incident)
	}
	b.WriteString("\n最近播放记录\n")
	writeSamples(&b, samples)
	return []byte(b.String())
}

func eventTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("15:04:05.000")
}

func writeSamples(b *strings.Builder, samples []playbackSample) {
	b.WriteString("本地时间\t片段\t类型\t状态\t进度秒\t倍速\t诊断\tCPU 整机 / 应用\t界面延迟ms\t缓冲秒\t读取速度\t缓存到尾\t等待缓存\t跳转中\t帧率 片源/输出/提交\t最长帧间隔ms\t间隔结束\t取帧耗时ms\t取帧结束\t该帧渲染前ms\tlibmpv绘制ms\t绘制后提交ms\t纹理跳帧次数\t弹幕绘制ms\t弹幕绘制开始\t界面探测发出\tGC暂停ms≥\t近期掉帧\t累计掉帧 渲染/解码\t片源尺寸\t编码\t硬解\t渲染路径\t仅音频\t隐藏画面\t引擎\n")
	for _, s := range samples {
		d := s.diag
		d.MaxFrameGap = s.gap
		_, hint := d.StutterDiagnosis(s.kind == player.KindLive, s.status, s.rate)
		fmt.Fprintf(b, "%s\t%d\t%s\t%s\t%.2f\t%.2f\t%s\t%s\t%d\t%.2f\t%s\t%t\t%t\t%t\t%.1f/%.1f/%.1f\t%d\t%s\t%.2f\t%s\t%.2f\t%.2f\t%.2f\t%d\t%.2f\t%s\t%s\t%.3f\t%d\t%d/%d\t%dx%d\t%s\t%s\t%s\t%t\t%t\t%s %s\n",
			s.at.Format("2006-01-02 15:04:05.000"), s.stream, s.kind, s.status, s.position.Seconds(), s.rate, hint, s.load.cpu, s.load.delay.Milliseconds(), d.CacheDurationSec, cacheSpeed(d), d.CacheEOF, d.PausedForCache, d.Seeking, d.FPS, d.ActualFPS, d.RenderFPS, s.gap.Milliseconds(), eventTime(s.frame.GapAt), s.frame.MaxWork.Seconds()*1000, eventTime(s.frame.WorkAt), s.frame.BeforeRender.Seconds()*1000, s.frame.NativeRender.Seconds()*1000, s.frame.AfterRender.Seconds()*1000, s.frame.TextureSkips, s.load.draw.Seconds()*1000, eventTime(s.load.drawAt), eventTime(s.load.delayAt), s.load.gc.Seconds()*1000, d.RecentDrops, d.DroppedFrames, d.DecoderDroppedFrames, d.Width, d.Height, d.VideoCodec, d.HWDec, d.RenderPath, d.AudioOnly, d.VideoHidden, d.BackendName, d.EngineVersion)
	}
}

// Read the runtime histogram without forcing a stop-the-world memory snapshot.
func newGCPauseReader() func() time.Duration {
	samples := []metrics.Sample{{Name: "/sched/pauses/total/gc:seconds"}}
	metrics.Read(samples)
	prev := slices.Clone(samples[0].Value.Float64Histogram().Counts)
	return func() time.Duration {
		metrics.Read(samples)
		h := samples[0].Value.Float64Histogram()
		var pause time.Duration
		for i, n := range h.Counts {
			if n > prev[i] && h.Buckets[i] > 0 {
				pause = time.Duration(h.Buckets[i] * float64(time.Second))
			}
		}
		copy(prev, h.Counts)
		return pause
	}
}
