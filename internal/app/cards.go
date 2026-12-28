package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
)

func stamp(t time.Duration) string {
	sec := int(t.Seconds())
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func card(v tabs.VideoSnapshot) w.Card {
	c := w.Card{ChargingExclusive: v.ChargingExclusive, Title: v.Title, Author: v.Author, CoverURL: v.CoverURL}
	if v.DurationSec > 0 {
		c.Duration = durationLabel(v)
	}
	if v.LocalPath != "" {
		c.Caption = "本地视频"
	}
	return c
}
