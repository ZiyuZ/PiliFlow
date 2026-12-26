package filter

import (
	"sync"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/store"
)

func defaultFilter() store.FilterConfig {
	return store.DefaultConfig().Filter
}

func TestValidateRule(t *testing.T) {
	for _, raw := range []string{"", "   ", "spoiler", " /广告/ ", "/^foo\\s+bar$/", "/a.b/"} {
		if err := ValidateRule(raw); err != nil {
			t.Errorf("ValidateRule(%q) = %v, want nil", raw, err)
		}
	}
	for _, raw := range []string{"//", "/   /", "/[/", "/(unclosed/"} {
		if err := ValidateRule(raw); err == nil {
			t.Errorf("ValidateRule(%q) = nil, want error", raw)
		}
	}
}

func TestMatchVideoRegexAndInvalidRegexSafety(t *testing.T) {
	cfg := defaultFilter()
	cfg.BlockedKeywords = []string{`/^剧透\s*\d+$/`, `/bad[/`, "//"}
	e := New(cfg)
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "剧透 123"}) {
		t.Fatal("valid regex should match")
	}
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "剧透 9"}) {
		t.Fatal("regex should match second variant")
	}
	if e.MatchVideo(ScopeHome, VideoInput{Title: "无关剧透 123 文本"}) {
		t.Fatal("anchored regex should not match unrelated prefix")
	}
	if e.MatchVideo(ScopeHome, VideoInput{Title: "bad[/"}) {
		t.Fatal("invalid regex should be skipped, not treated as substring")
	}

	cfg.BlockedKeywords = []string{`/spoiler\s+\d+/`}
	e = New(cfg)
	if !e.MatchVideo(ScopeSearch, VideoInput{Title: "A SPOILER 42 here"}) {
		t.Fatal("(?is) prefix should make regex case-insensitive and dot-all")
	}
}

func TestExplicitBlocksOverrideWhitelist(t *testing.T) {
	cfg := defaultFilter()
	cfg.WhitelistKeywords = []string{"保留", `/^安全/`}
	cfg.BlockedKeywords = []string{"广告"}
	cfg.BlockedBVIDs = []string{"BV1Blocked"}
	cfg.BlockedAuthors = []store.BlockedAuthor{{MID: 42, Name: "UP"}}
	cfg.BlockedAuthorRules = []string{"/^UP/"}
	cfg.MinDurationSec = 60
	cfg.MaxDurationMin = 1
	e := New(cfg)

	if !e.MatchVideo(ScopeHome, VideoInput{BVID: "BV1Blocked", Title: "保留 广告"}) {
		t.Fatal("explicit video block lost")
	}
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "安全视频", Author: "UP", AuthorMID: 42}) {
		t.Fatal("explicit author block lost")
	}
	if e.MatchVideo(ScopeHome, VideoInput{Title: "安全视频 广告", Author: "UP", DurationSec: 9999}) {
		t.Fatal("whitelist should override broad rules")
	}
	if !e.MatchVideo(ScopeHome, VideoInput{BVID: "BV1Blocked", Title: "普通标题", DurationSec: 30}) {
		t.Fatal("non-whitelisted video should still be blocked")
	}
}

func TestMatchVideoPerScopeDisable(t *testing.T) {
	cfg := defaultFilter()
	if cfg.Scopes != (store.FilterScopes{Home: true, Hot: true, Search: true, Related: true, Dynamic: true, Comments: true}) {
		t.Fatalf("unexpected default scopes: %+v", cfg.Scopes)
	}
	cfg.BlockedKeywords = []string{"广告"}
	cfg.BlockedBVIDs = []string{"BV1"}
	cfg.CommentMinLevel = 1
	cfg.DynamicBlockKeywords = []string{"广告"}
	for _, scope := range []struct {
		name Scope
		off  func(*store.FilterScopes)
	}{
		{ScopeHome, func(s *store.FilterScopes) { s.Home = false }},
		{ScopeHot, func(s *store.FilterScopes) { s.Hot = false }},
		{ScopeSearch, func(s *store.FilterScopes) { s.Search = false }},
		{ScopeRelated, func(s *store.FilterScopes) { s.Related = false }},
		{ScopeDynamic, func(s *store.FilterScopes) { s.Dynamic = false }},
		{ScopeComments, func(s *store.FilterScopes) { s.Comments = false }},
	} {
		t.Run(string(scope.name), func(t *testing.T) {
			c := cfg
			scope.off(&c.Scopes)
			e := New(c)
			if e.ScopeEnabled(scope.name) {
				t.Fatalf("scope %s should be disabled", scope.name)
			}
			switch scope.name {
			case ScopeHome, ScopeHot, ScopeSearch, ScopeRelated:
				if e.MatchVideo(scope.name, VideoInput{BVID: "BV1", Title: "广告"}) {
					t.Fatalf("disabled scope %s should not filter videos", scope.name)
				}
				if !e.MatchVideo(otherVideoScope(scope.name), VideoInput{BVID: "BV1", Title: "广告"}) {
					t.Fatalf("other scopes should remain enabled")
				}
			case ScopeDynamic:
				if e.MatchDynamic(DynamicInput{Text: "广告"}) {
					t.Fatal("disabled dynamic scope should not filter")
				}
				if !e.MatchVideo(ScopeHome, VideoInput{BVID: "BV1"}) {
					t.Fatal("video scopes should remain enabled")
				}
			case ScopeComments:
				if e.MatchComment(CommentInput{AuthorLevel: 0}) {
					t.Fatal("disabled comments scope should not filter")
				}
				if !e.MatchVideo(ScopeHome, VideoInput{BVID: "BV1"}) {
					t.Fatal("video scopes should remain enabled")
				}
			}
		})
	}
	if e := New(cfg); e.ScopeEnabled(Scope("unknown")) {
		t.Fatal("unknown scope should be disabled")
	}
}

func otherVideoScope(scope Scope) Scope {
	if scope == ScopeHome {
		return ScopeHot
	}
	return ScopeHome
}

func TestMatchComment(t *testing.T) {
	cfg := defaultFilter()
	cfg.CommentMinLevel = 3
	cfg.CommentHidePictures = true
	cfg.CommentBlockKeywords = []string{"剧透", `/^广告\d+$/`}
	cfg.CommentBlockUsers = []store.BlockedAuthor{{MID: 42}, {Name: "Spammer"}}
	e := New(cfg)

	for _, tc := range []struct {
		name string
		in   CommentInput
		want bool
	}{
		{"low level", CommentInput{AuthorLevel: 2}, true},
		{"level zero", CommentInput{AuthorLevel: 0}, true},
		{"min level allowed", CommentInput{AuthorLevel: 3}, false},
		{"high level allowed", CommentInput{AuthorLevel: 6}, false},
		{"pictures hidden", CommentInput{AuthorLevel: 5, HasPictures: true}, true},
		{"by mid", CommentInput{AuthorLevel: 5, AuthorMID: 42, Author: "x"}, true},
		{"by name fold", CommentInput{AuthorLevel: 5, Author: "spammer"}, true},
		{"keyword", CommentInput{AuthorLevel: 5, Content: "这里有剧透"}, true},
		{"regex", CommentInput{AuthorLevel: 5, Content: "广告123"}, true},
		{"regex no match", CommentInput{AuthorLevel: 5, Content: "广告123abc"}, false},
		{"normal", CommentInput{AuthorLevel: 5, Content: "正常评论"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.MatchComment(tc.in); got != tc.want {
				t.Fatalf("MatchComment(%+v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestEngineConcurrentReads(t *testing.T) {
	cfg := defaultFilter()
	cfg.BlockedKeywords = []string{"广告", `/spoiler\d+/`}
	cfg.BlockedAuthors = []store.BlockedAuthor{{MID: 42}}
	e := New(cfg)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = e.MatchVideo(ScopeHome, VideoInput{Title: "广告", AuthorMID: 42})
				_ = e.MatchVideo(ScopeHot, VideoInput{Title: "spoiler123"})
				_ = e.ScopeEnabled(ScopeComments)
			}
		}(i)
	}
	wg.Wait()
}
