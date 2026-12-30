// Package filter implements PiliFlow's pure-Go content filter engine.
// Rules follow bilibili-cleaner conventions: plain text is matched as a
// case-insensitive substring, while rules wrapped in /.../ are compiled as
// Go regular expressions with the (?is) flags.
package filter

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
)

// Scope identifies a feed surface whose filtering can be toggled in config.
type Scope string

const (
	ScopeHome     Scope = "home"
	ScopeHot      Scope = "hot"
	ScopeSearch   Scope = "search"
	ScopeRelated  Scope = "related"
	ScopeDynamic  Scope = "dynamic"
	ScopeComments Scope = "comments"
)

// VideoInput describes a video card in any feed.
type VideoInput struct {
	Views       int64
	Region      string
	Followed    bool
	HomeLikePct *float64
	BVID        string
	Title       string
	Author      string
	AuthorMID   int64
	DurationSec float64
}

// CommentInput describes a comment to filter.
type CommentInput struct {
	Author      string
	AuthorMID   int64
	AuthorLevel int
	Content     string
	HasPictures bool
}

// DynamicInput describes a dynamic feed entry.
type DynamicInput struct {
	Author       string
	AuthorMID    int64
	Text         string
	QuoteTitle   string
	QuoteText    string
	VideoTitle   string
	IsForward    bool
	IsImagesOnly bool
}

// IsRegexRule identifies a slash-delimited pattern in a content filter list.
func IsRegexRule(rule string) bool {
	return len(rule) >= 2 && strings.HasPrefix(rule, "/") && strings.HasSuffix(rule, "/")
}

// ValidateRule reports whether a filter rule is valid. Empty rules and plain
// keywords are accepted; /.../ rules must contain a valid Go regexp.
func ValidateRule(raw string) error {
	rule := strings.TrimSpace(raw)
	if rule == "" {
		return nil
	}
	if !IsRegexRule(rule) {
		return nil
	}
	inner := rule[1 : len(rule)-1]
	if strings.TrimSpace(inner) == "" {
		return errors.New("empty regex rule")
	}
	if _, err := regexp.Compile("(?is)" + inner); err != nil {
		return fmt.Errorf("invalid regex rule %q: %w", raw, err)
	}
	return nil
}

type matcher struct {
	substrings []string
	regexps    []*regexp.Regexp
}

func compileMatcher(rules []string) matcher {
	var m matcher
	for _, raw := range rules {
		rule := strings.TrimSpace(raw)
		if rule == "" {
			continue
		}
		if IsRegexRule(rule) {
			inner := rule[1 : len(rule)-1]
			if strings.TrimSpace(inner) == "" {
				continue
			}
			re, err := regexp.Compile("(?is)" + inner)
			if err != nil {
				continue
			}
			m.regexps = append(m.regexps, re)
			continue
		}
		m.substrings = append(m.substrings, strings.ToLower(rule))
	}
	return m
}

func (m matcher) match(text string) bool {
	if len(m.substrings) > 0 {
		lower := strings.ToLower(text)
		for _, sub := range m.substrings {
			if strings.Contains(lower, sub) {
				return true
			}
		}
	}
	for _, re := range m.regexps {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

// Engine evaluates filter rules. It is immutable after New and safe for
// concurrent reads.
type Engine struct {
	homeMinLikePct      int
	homeMinViews        int64
	homeExemptFollowing bool
	homeRegions         matcher
	scopes              store.FilterScopes
	minDurationSec      int
	maxDurationMin      int
	commentMinLevel     int
	commentHidePictures bool
	dynamicHideForward  bool
	dynamicHideImages   bool

	whitelist          matcher
	blockedKeywords    matcher
	blockedAuthorRules matcher
	commentKeywords    matcher
	dynamicKeywords    matcher

	blockedBVIDs        map[string]struct{}
	blockedAuthors      []store.BlockedAuthor
	commentBlockUsers   []store.BlockedAuthor
	dynamicBlockAuthors []store.BlockedAuthor
}

// New builds an immutable Engine from cfg. Invalid regex rules are skipped.
func New(cfg store.FilterConfig) *Engine {
	e := &Engine{
		scopes:         cfg.Scopes,
		homeMinLikePct: cfg.HomeMinLikePct,
		homeMinViews:   int64(cfg.HomeMinViews), homeExemptFollowing: cfg.HomeExemptFollowing, homeRegions: compileMatcher(cfg.HomeRegions),
		minDurationSec:      cfg.MinDurationSec,
		maxDurationMin:      cfg.MaxDurationMin,
		commentMinLevel:     cfg.CommentMinLevel,
		commentHidePictures: cfg.CommentHidePictures,
		dynamicHideForward:  cfg.DynamicHideForward,
		dynamicHideImages:   cfg.DynamicHideImages,
		whitelist:           compileMatcher(cfg.WhitelistKeywords),
		blockedKeywords:     compileMatcher(cfg.BlockedKeywords),
		blockedAuthorRules:  compileMatcher(cfg.BlockedAuthorRules),
		commentKeywords:     compileMatcher(cfg.CommentBlockKeywords),
		dynamicKeywords:     compileMatcher(cfg.DynamicBlockKeywords),
		blockedAuthors:      normalizeAuthors(cfg.BlockedAuthors),
		commentBlockUsers:   normalizeAuthors(cfg.CommentBlockUsers),
		dynamicBlockAuthors: normalizeAuthors(cfg.DynamicBlockAuthors),
	}
	if len(cfg.BlockedBVIDs) > 0 {
		e.blockedBVIDs = make(map[string]struct{}, len(cfg.BlockedBVIDs))
		for _, bvid := range cfg.BlockedBVIDs {
			bvid = strings.ToLower(strings.TrimSpace(bvid))
			if bvid != "" {
				e.blockedBVIDs[bvid] = struct{}{}
			}
		}
	}
	return e
}

func normalizeAuthors(input []store.BlockedAuthor) []store.BlockedAuthor {
	var out []store.BlockedAuthor
	for _, a := range input {
		a.Name = strings.TrimSpace(a.Name)
		if a.MID <= 0 && a.Name == "" {
			continue
		}
		out = append(out, a)
	}
	return out
}

// ScopeEnabled reports whether filtering is active for scope.
func (e *Engine) ScopeEnabled(scope Scope) bool {
	if e == nil {
		return false
	}
	switch scope {
	case ScopeHome:
		return e.scopes.Home
	case ScopeHot:
		return e.scopes.Hot
	case ScopeSearch:
		return e.scopes.Search
	case ScopeRelated:
		return e.scopes.Related
	case ScopeDynamic:
		return e.scopes.Dynamic
	case ScopeComments:
		return e.scopes.Comments
	default:
		return false
	}
}

func matchesAuthors(entries []store.BlockedAuthor, mid int64, name string) bool {
	for _, a := range entries {
		if a.MID > 0 {
			if mid > 0 && a.MID == mid {
				return true
			}
			continue
		}
		if a.Name != "" && strings.EqualFold(strings.TrimSpace(name), a.Name) {
			return true
		}
	}
	return false
}

// MatchVideo reports whether a video card should be hidden in scope.
func (e *Engine) MatchVideo(scope Scope, v VideoInput) bool {
	if !e.ScopeEnabled(scope) {
		return false
	}
	if bvid := strings.ToLower(strings.TrimSpace(v.BVID)); bvid != "" {
		if _, ok := e.blockedBVIDs[bvid]; ok {
			return true
		}
	}
	if matchesAuthors(e.blockedAuthors, v.AuthorMID, v.Author) {
		return true
	}
	if e.whitelist.match(v.Title) {
		return false
	}
	if scope == ScopeHome {
		if e.homeExemptFollowing && v.Followed {
			return false
		}
		if v.Views > 0 && v.Views < e.homeMinViews || v.Region != "" && e.homeRegions.match(v.Region) {
			return true
		}
	}
	if scope == ScopeHome && v.HomeLikePct != nil && *v.HomeLikePct < float64(e.homeMinLikePct) {
		return true
	}
	if e.blockedAuthorRules.match(v.Author) {
		return true
	}
	if v.DurationSec > 0 {
		if e.minDurationSec > 0 && v.DurationSec < float64(e.minDurationSec) {
			return true
		}
		if e.maxDurationMin > 0 && v.DurationSec > float64(e.maxDurationMin*60) {
			return true
		}
	}
	if e.blockedKeywords.match(v.Title) || e.blockedKeywords.match(v.Author) {
		return true
	}
	return false
}

// MatchComment reports whether a comment should be hidden.
func (e *Engine) MatchComment(c CommentInput) bool {
	if !e.ScopeEnabled(ScopeComments) {
		return false
	}
	if e.commentMinLevel > 0 && c.AuthorLevel < e.commentMinLevel {
		return true
	}
	if e.commentHidePictures && c.HasPictures {
		return true
	}
	if matchesAuthors(e.commentBlockUsers, c.AuthorMID, c.Author) {
		return true
	}
	if e.commentKeywords.match(c.Content) {
		return true
	}
	return false
}

// MatchDynamic reports whether a dynamic feed entry should be hidden.
func (e *Engine) MatchDynamic(d DynamicInput) bool {
	if !e.ScopeEnabled(ScopeDynamic) {
		return false
	}
	if matchesAuthors(e.dynamicBlockAuthors, d.AuthorMID, d.Author) ||
		matchesAuthors(e.blockedAuthors, d.AuthorMID, d.Author) {
		return true
	}
	combined := strings.Join([]string{d.Text, d.QuoteTitle, d.QuoteText, d.VideoTitle}, "\n")
	if e.whitelist.match(combined) || e.whitelist.match(d.VideoTitle) {
		return false
	}
	if e.dynamicHideForward && d.IsForward {
		return true
	}
	if e.dynamicHideImages && d.IsImagesOnly {
		return true
	}
	if e.dynamicKeywords.match(combined) {
		return true
	}
	return false
}
