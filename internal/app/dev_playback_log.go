package app

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo/ui"
)

type cpuTimes struct{ total, idle, process uint64 }

type cpuUsage struct{ system, app string }

func (c cpuTimes) usage(prev cpuTimes) cpuUsage {
	if prev.total == 0 || c.total <= prev.total || c.idle < prev.idle || c.process < prev.process {
		return cpuUsage{}
	}
	total := c.total - prev.total
	percent := func(t uint64) float64 { return 100 * float64(min(t, total)) / float64(total) }
	return cpuUsage{decimal(100-percent(c.idle-prev.idle), 1), decimal(percent(c.process-prev.process), 1)}
}

type gpuUsage struct {
	at                        time.Time
	busy, app, decode, memory string
}
type playbackLoad struct {
	gpu      gpuUsage
	probeLag time.Duration
	cpu      cpuUsage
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
	event    string
}

type playbackLog struct {
	recording               bool
	stream                  int
	samples                 []playbackSample
	count                   int
	latest                  *ui.Signal[playbackLoad]
	peakDraw                time.Duration
	drawAt                  time.Time
	incident                []playbackSample
	remaining               int
	pending                 string
	triggered, waitingSince time.Time
	saved                   map[string]time.Time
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
	if s.event == "" {
		switch {
		case s.status == player.Loading || s.status == player.Buffering || s.diag.PausedForCache || s.diag.Seeking:
			if log.waitingSince.IsZero() {
				log.waitingSince = s.at
			}
			if s.at.Sub(log.waitingSince) >= 5*time.Second {
				s.event = "buffer"
				if s.diag.Seeking {
					s.event = "seek"
				} else if s.status == player.Loading {
					s.event = "load"
				}
			}
		default:
			log.waitingSince = time.Time{}
			if s.stalled() {
				s.event = "stall"
			}
		}
	}
	log.samples[log.count%len(log.samples)] = s
	log.count++
	if log.remaining > 0 {
		log.incident = append(log.incident, s)
		log.remaining--
		return
	}
	if s.event != "" {
		log.pending, log.triggered = s.event, s.at
		log.incident = log.recent(7)
		log.remaining = 5
		if s.status == player.Error {
			log.remaining = 0
		}
	}
}

func (s playbackSample) stalled() bool {
	d := s.diag
	if s.status != player.Playing || d.Seeking || d.VideoHidden || d.AudioOnly || d.PausedForCache {
		return false
	}
	fps := d.FPS * s.rate
	// Slow playback and low frame rates can legitimately space pictures apart.
	longGap := fps > 0 && s.gap.Seconds() >= max(.075, 2.5/fps)
	return longGap || s.load.delay >= 60*time.Millisecond || s.frame.PickupWait >= 60*time.Millisecond || s.frame.TextureSkips > 0 ||
		s.frame.MaxWork >= 40*time.Millisecond || s.load.draw >= 32*time.Millisecond || s.load.gc >= 32*time.Millisecond
}

func (a *App) watchPlaybackLog() {
	log := &a.playLog
	if log.samples == nil {
		log.samples = make([]playbackSample, 120)
	}
	log.recording = true
	player.EnableFrameTiming(true)
	ui.OnCleanup(func() {
		a.finishIncident()
		log.recording = false
		player.EnableFrameTiming(false)
	})
	c := a.ctrl
	var frame player.FrameStats
	var gap time.Duration
	ui.Watch(func() string { return c.Source.Get().ID }, func(_, _ string) {
		a.finishIncident()
		log.stream++
		frame = player.FrameStats{}
		gap = 0
		log.waitingSince = time.Time{}
	})
	a.watchPlaybackFailures()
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
			frame.FrameLock, frame.StateLock, frame.TextureWait = d.FrameLock, d.StateLock, d.TextureWait
		}
		if d.PickupWait > frame.PickupWait {
			frame.PickupWait, frame.PickupAt = d.PickupWait, d.PickupAt
		}
		frame.TextureSkips += d.TextureSkips
		frame.TextureBypasses += d.TextureBypasses
		frame.Superseded += d.Superseded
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
			a.finishIncident()
			log.waitingSince = time.Time{}
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		go monitorPlayback(ctx, a.post, func(load playbackLoad) {
			load.draw, load.drawAt = log.peakDraw, log.drawAt
			log.peakDraw, log.drawAt = 0, time.Time{}
			log.add(playbackSample{time.Now(), log.stream, c.Source.Peek().Kind, c.Status.Peek(), c.Position.Peek(), c.Rate.Peek(), load, c.Diag.Peek(), frame, gap, ""})
			if log.remaining == 0 {
				a.finishIncident()
			}
			frame, gap = player.FrameStats{}, 0
			log.latest.Set(load)
		})
	})
}

// Keep at most one UI probe outstanding, even if the window stops responding.
func monitorPlayback(ctx context.Context, post func(func()), record func(playbackLoad)) {
	var gpu atomic.Pointer[gpuUsage]
	go monitorGPU(ctx, &gpu)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{}, 1)
	prev := readCPUTimes()
	last := time.Now()
	var peak time.Duration // UI thread only
	var peakAt time.Time
	gc := newGCPauseReader()
	var lag time.Duration
	var available time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case due := <-tick.C:
			if due.After(available) {
				lag = max(lag, time.Since(due))
			}
		}
		sample := time.Since(last) >= time.Second-10*time.Millisecond
		var cpu cpuUsage
		var loadGPU gpuUsage
		var probeLag time.Duration
		var pause time.Duration
		if sample {
			now := readCPUTimes()
			cpu = now.usage(prev)
			if g := gpu.Load(); g != nil && time.Since(g.at) < 2*time.Second {
				loadGPU = *g
			}
			probeLag, lag = lag, 0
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
				record(playbackLoad{cpu: cpu, gpu: loadGPU, probeLag: probeLag, delay: peak, delayAt: peakAt, gc: pause})
				peak = 0
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-done:
			available = time.Now()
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
	name := time.Now().Format("PiliFlow-20060102-150405.000.csv")
	appVersion := version.Current().Version
	a.finish(func() {
		dir, err := downloadsDir()
		if err == nil {
			err = savePlaybackCSV(filepath.Join(dir, name), appVersion, samples, incident)
		}
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			if err != nil {
				a.toast("播放诊断保存失败 · " + err.Error())
				return
			}
			a.toast("已保存到下载目录 · " + name)
		})
	})
}

func savePlaybackCSV(path, appVersion string, samples, incident []playbackSample) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	w := csv.NewWriter(file)
	w.Write(strings.Split("time,stream,kind,state,event,pos_s,rate,cpu_pct,app_pct,gpu_at,gpu_pct,app_gpu_pct,decode_pct,vram_mib,probe_lag_ms,ui_ms,buf_s,Bps,eof,waiting,seek,fps,out_fps,submit_fps,gap_ms,gap_at,work_ms,work_at,pre_ms,frame_lock_ms,state_lock_ms,tex_wait_ms,pickup_ms,ready_at,mpv_ms,post_ms,tex_bypass,tex_skip,superseded,dm_ms,dm_at,ui_at,gc_min_ms,recent_drop,drop,dec_drop,audio_only,hidden,app_ver,size,codec,hwdec,path,engine", ","))
	// The retained incident is a contiguous slice of the same sample sequence.
	// Only prepend the part that has already left the rolling buffer.
	n := 0
	for n < len(incident) && incident[n].at.Before(samples[0].at) {
		n++
	}
	var prev [6]string
	for _, batch := range [][]playbackSample{incident[:n], samples} {
		for _, s := range batch {
			d, f, l := s.diag, s.frame, s.load
			speed := ""
			if d.CacheSpeedBps > 0 || d.CacheSpeedBps == 0 && d.CacheSpeedKnown {
				speed = strconv.FormatInt(d.CacheSpeedBps, 10)
			}
			row := []string{
				eventTime(s.at), strconv.Itoa(s.stream), s.kind.String(), s.status.String(), s.event, decimal(s.position.Seconds(), 2), decimal(s.rate, 3),
				l.cpu.system, l.cpu.app, eventTime(l.gpu.at), l.gpu.busy, l.gpu.app, l.gpu.decode, l.gpu.memory, millis(l.probeLag), millis(l.delay), decimal(d.CacheDurationSec, 2), speed,
				csvBool(d.CacheEOF), csvBool(d.PausedForCache), csvBool(d.Seeking),
				decimal(d.FPS, 2), decimal(d.ActualFPS, 2), decimal(d.RenderFPS, 2),
				millis(s.gap), eventTime(f.GapAt), millis(f.MaxWork), eventTime(f.WorkAt),
				millis(f.BeforeRender), millis(f.FrameLock), millis(f.StateLock), millis(f.TextureWait), millis(f.PickupWait), eventTime(f.PickupAt), millis(f.NativeRender), millis(f.AfterRender), strconv.Itoa(f.TextureBypasses), strconv.Itoa(f.TextureSkips), strconv.Itoa(f.Superseded),
				millis(l.draw), eventTime(l.drawAt), eventTime(l.delayAt), decimal(l.gc.Seconds()*1000, 3),
				strconv.Itoa(d.RecentDrops), strconv.Itoa(d.DroppedFrames), strconv.Itoa(d.DecoderDroppedFrames), csvBool(d.AudioOnly), csvBool(d.VideoHidden),
			}
			// Empty metadata cells inherit the previous value. A dash clears it.
			meta := [6]string{appVersion, fmt.Sprintf("%dx%d", d.Width, d.Height), d.VideoCodec, d.HWDec, d.RenderPath, strings.TrimSpace(d.BackendName + " " + d.EngineVersion)}
			for i, v := range meta {
				if prev[i] == v {
					v = ""
				} else if v == "" {
					v = "-"
				}
				row = append(row, v)
			}
			prev = meta
			w.Write(row)
		}
	}
	w.Flush()
	closeErr := file.Close()
	if err := w.Error(); err != nil {
		return err
	}
	return closeErr
}

func csvBool(v bool) string {
	if v {
		return "1"
	}
	return "0"
}
func decimal(v float64, places int) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', places, 64), "0"), ".")
}
func millis(d time.Duration) string { return decimal(d.Seconds()*1000, 2) }
func eventTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("15:04:05.000")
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
