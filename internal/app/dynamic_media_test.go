package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

func TestViewerClipboardPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 350, 80)), nil); err != nil {
		t.Fatal(err)
	}
	data, err := clipboardPNG(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds() != image.Rect(0, 0, 350, 80) {
		t.Fatal(err)
	}
	same, err := clipboardPNG(data)
	if err != nil || !bytes.Equal(same, data) {
		t.Fatal("PNG changed", err)
	}
	if _, err := clipboardPNG([]byte("not an image")); err == nil {
		t.Fatal("invalid image accepted")
	}
}

func TestDynamicVideoAttribution(t *testing.T) {
	for _, style := range []string{"flush", "inset"} {
		for kind, action := range map[string]string{"video": "投稿了视频", "forward": "转发了视频", "text": "引用了视频"} {
			t.Run(style+"/"+kind, func(t *testing.T) {
				cfg := store.DefaultConfig()
				cfg.Appearance.DynamicCardStyle = style
				a := New(cfg, "", tabs.NewManager(), nil)
				defer a.ctrl.Close()
				item := &bili.VideoItem{BVID: "BV1", Title: "原视频标题", CoverURL: "mock:video", DurationSec: 64}
				post := bili.DynamicPost{Type: kind, Author: "动态作者", Text: "推荐语", Video: item}
				if kind == "forward" {
					item.Author, item.AuthorMID = "原作者", 123
					post.QuoteSource, post.QuoteTitle, post.QuoteText = item.Author, item.Title, "原动态正文"
				}
				d := &feedData{posts: []bili.DynamicPost{post}}
				view := ui.NewTester(func() {
					ui.Column().Children(func() { a.dynamicPosts(theme.Light, d, 0, 1) })
				}, 360, 780)
				defer view.Close()
				view.Advance(time.Second)
				cover, ok := view.Find("视频封面")
				if !ok || cover.W < 90 || (cover.W > 170) != (kind == "video") || !view.HasExactText(action) || !view.HasExactText(post.Text) {
					t.Fatal("video hierarchy", cover, view.Texts())
				}
				titles := 0
				for _, node := range view.AccessAll() {
					if node.Role == ui.RoleText && strings.Contains(node.Name, item.Title) {
						titles++
					}
				}
				if titles != 1 {
					t.Fatal("visible video titles", titles, view.Texts())
				}
				if kind == "forward" && (!view.HasExactText("@原作者") || !view.HasExactText(post.QuoteText)) {
					t.Fatal("missing original post", view.Texts())
				}
				if err := view.Click("视频封面"); err != nil || len(a.tabs.Tabs.Peek()) != 2 {
					t.Fatal("video did not open", err)
				}
			})
		}
	}
}

const fixtureOrigin = "https://i0.hdslb.com"

type imageFixture struct{ server *httptest.Server }

func (f imageFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	u, _ := url.Parse(f.server.URL)
	r.URL.Scheme, r.URL.Host, r.Host = u.Scheme, u.Host, u.Host
	return f.server.Client().Transport.RoundTrip(r)
}
func fixtureClient(server *httptest.Server) *http.Client {
	return &http.Client{Transport: imageFixture{server}}
}

func TestDynamicLightboxContainsImageEdges(t *testing.T) {
	// Green borders disappear along the long axis when a preview is cropped.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		width, height := 100, 500
		if r.URL.Path == "/wide.png" {
			width, height = height, width
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0, 255, 0, 255}), image.Point{}, draw.Src)
		draw.Draw(img, img.Bounds().Inset(15), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, img)
	}))
	defer server.Close()
	netimage.SetClient(fixtureClient(server))
	defer netimage.SetClient(nil)
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	a.imageClient = fixtureClient(server)
	defer a.ctrl.Close()
	pics := []string{fixtureOrigin + "/tall.png@100w.jpg", fixtureOrigin + "/wide.png@100w.jpg"}
	view := ui.NewTester(func() {
		ui.Column().Children(func() {
			(dynamicCard{openLightbox: a.openLightbox}).renderGallery(post{live: &bili.DynamicPost{Images: pics}})
		})
		a.lightboxDialog(theme.Light)
	}, 920, 680)
	defer view.Close()
	for i, label := range []string{"动态配图 1", "下一张"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(time.Second)
		deadline := time.Now().Add(4 * time.Second)
		for {
			view.Frame()
			r, ok := view.Find("完整图片")
			if !ok || r.W < 300 || r.H < 300 {
				t.Fatal("bad preview viewport", r, view.Texts())
			}
			center := r.Center()
			img := view.Image()
			if img.RGBAAt(int(center.X), int(center.Y)).R > 230 && img.RGBAAt(int(center.X), int(center.Y)).G < 20 {
				w, h := r.H/5, r.H
				if i == 1 {
					w, h = r.W, r.W/5
				}
				for _, offset := range []ui.Point{{X: -w * .48}, {X: w * .48}, {Y: -h * .48}, {Y: h * .48}} {
					c := img.RGBAAt(int(center.X+offset.X), int(center.Y+offset.Y))
					if c.G < 220 || c.R > 30 {
						t.Fatalf("image %d clipped at %v, got %v in %v", i, offset, c, r)
					}
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("image did not load", i, r)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
