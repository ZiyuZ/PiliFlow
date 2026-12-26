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

func TestMatchVideoPlainKeywordsCaseInsensitive(t *testing.T) {
	cfg := defaultFilter()
	cfg.BlockedKeywords = []string{"广告", "SPOILER"}
	e := New(cfg)
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "【广告】最新视频"}) {
		t.Fatal("plain keyword should match title case-insensitively")
	}
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "含 spoiler 标题"}) {
		t.Fatal("blocked keyword should match title ignoring case")
	}
	if !e.MatchVideo(ScopeHome, VideoInput{Title: "正常", Author: "广告君"}) {
		t.Fatal("blocked keyword should match author")
	}
	if e.MatchVideo(ScopeHome, VideoInput{Title: "正常标题", Author: "正常UP"}) {
		t.Fatal("normal video should not match")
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

func TestMatchVideoDurationBoundsAndBVID(t *testing.T) {
	cfg := defaultFilter()
	cfg.MinDurationSec = 60
	cfg.MaxDurationMin = 10
	cfg.BlockedBVIDs = []string{" BV1Blocked ", "bv1blocked"}
	e := New(cfg)

	for _, tc := range []struct {
		name    string
		in      VideoInput
		blocked bool
	}{
		{"below min", VideoInput{DurationSec: 59}, true},
		{"at min", VideoInput{DurationSec: 60}, false},
		{"at max", VideoInput{DurationSec: 600}, false},
		{"above max", VideoInput{DurationSec: 601}, true},
		{"zero duration ignored", VideoInput{DurationSec: 0}, false},
		{"bvid case-insensitive", VideoInput{BVID: "bv1blocked", DurationSec: 300}, true},
		{"bvid trim", VideoInput{BVID: " BV1BLOCKED ", DurationSec: 300}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.MatchVideo(ScopeHome, tc.in); got != tc.blocked {
				t.Fatalf("MatchVideo(%+v) = %v, want %v", tc.in, got, tc.blocked)
			}
		})
	}
}

func TestMatchVideoAuthorsAndRules(t *testing.T) {
	cfg := defaultFilter()
	cfg.BlockedAuthors = []store.BlockedAuthor{{MID: 42}, {Name: "BadUP"}}
	cfg.BlockedAuthorRules = []string{`/^spam_/`}
	e := New(cfg)
	for _, tc := range []struct {
		name string
		in   VideoInput
		want bool
	}{
		{"by mid", VideoInput{AuthorMID: 42, Author: "renamed"}, true},
		{"by name exact fold", VideoInput{Author: "badup"}, true},
		{"name is not substring", VideoInput{Author: "BadUP2"}, false},
		{"author rule", VideoInput{Author: "SPAM_account"}, true},
		{"normal", VideoInput{Author: "good", AuthorMID: 7}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.MatchVideo(ScopeHome, tc.in); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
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

func TestMatchDynamic(t *testing.T) {
	cfg := defaultFilter()
	cfg.WhitelistKeywords = []string{"保留"}
	cfg.DynamicHideForward = true
	cfg.DynamicHideImages = true
	cfg.DynamicBlockKeywords = []string{"广告"}
	cfg.DynamicBlockAuthors = []store.BlockedAuthor{{MID: 77}, {Name: "SpamUP"}}
	cfg.BlockedAuthors = []store.BlockedAuthor{{MID: 88}}
	e := New(cfg)

	for _, tc := range []struct {
		name string
		in   DynamicInput
		want bool
	}{
		{"forward hidden", DynamicInput{IsForward: true}, true},
		{"images only hidden", DynamicInput{IsImagesOnly: true}, true},
		{"dynamic author mid", DynamicInput{AuthorMID: 77}, true},
		{"dynamic author name", DynamicInput{Author: "spamup"}, true},
		{"global author mid", DynamicInput{AuthorMID: 88}, true},
		{"keyword in text", DynamicInput{Text: "这里有广告"}, true},
		{"keyword in quote title", DynamicInput{QuoteTitle: "广告位"}, true},
		{"keyword in quote text", DynamicInput{QuoteText: "广告语"}, true},
		{"keyword in video title", DynamicInput{VideoTitle: "广告视频"}, true},
		{"normal", DynamicInput{Text: "日常动态", VideoTitle: "正常视频"}, false},
		{"blocked author overrides whitelist", DynamicInput{Text: "保留 广告", AuthorMID: 77}, true},
		{"whitelist overrides keyword", DynamicInput{Text: "保留 广告", IsForward: true, IsImagesOnly: true}, false},
		{"whitelist video title", DynamicInput{VideoTitle: "保留", Text: "广告", IsForward: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.MatchDynamic(tc.in); got != tc.want {
				t.Fatalf("MatchDynamic(%+v) = %v, want %v", tc.in, got, tc.want)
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
