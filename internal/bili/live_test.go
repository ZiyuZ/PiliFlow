package bili

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
)

func liveDanmuJSON(text, author string, uid int64, color int) string {
	return fmt.Sprintf(`{"cmd":"DANMU_MSG:4:0:2:2:2:0","info":[[0,1,25,%d,1700000000,0,0,""],%q,[%d,%q,0,0,0,10000,1,""]]}`, color, text, uid, author)
}

func zlibCompress(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func brotliCompress(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	bw := brotli.NewWriter(&buf)
	if _, err := bw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := bw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodeLivePacketsRawJSON(t *testing.T) {
	body := []byte(liveDanmuJSON("早上好", "小明", 10086, 0x123456))
	msgs, err := decodeLivePackets(encodeLivePacket(0, 5, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	m := msgs[0]
	if m.Kind != "danmaku" || m.Text != "早上好" || m.Author != "小明" || m.AuthorUID != 10086 || m.Color != 0x123456 || m.Timestamp.IsZero() {
		t.Fatalf("unexpected message: %+v", m)
	}
}

func TestDecodeLivePacketsZlibBatch(t *testing.T) {
	inner := append(
		encodeLivePacket(0, 5, []byte(liveDanmuJSON("第一条", "甲", 1, 0xFFFFFF))),
		encodeLivePacket(0, 5, []byte(liveDanmuJSON("第二条", "乙", 2, 0xFF0000)))...,
	)
	outer := encodeLivePacket(2, 5, zlibCompress(t, inner))
	msgs, err := decodeLivePackets(outer)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	if msgs[0].Text != "第一条" || msgs[0].Author != "甲" || msgs[0].AuthorUID != 1 || msgs[0].Color != 0xFFFFFF {
		t.Fatalf("first message: %+v", msgs[0])
	}
	if msgs[1].Text != "第二条" || msgs[1].Author != "乙" || msgs[1].AuthorUID != 2 || msgs[1].Color != 0xFF0000 {
		t.Fatalf("second message: %+v", msgs[1])
	}
}

func TestDecodeLivePacketsBrotliBatch(t *testing.T) {
	inner := append(
		encodeLivePacket(0, 5, []byte(liveDanmuJSON("布罗特利一", "丙", 3, 0x00FF00))),
		encodeLivePacket(0, 5, []byte(liveDanmuJSON("布罗特利二", "丁", 4, 0x0000FF)))...,
	)
	outer := encodeLivePacket(3, 5, brotliCompress(t, inner))
	msgs, err := decodeLivePackets(outer)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Text != "布罗特利一" || msgs[1].Text != "布罗特利二" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}

func TestDecodeLivePacketsPopularity(t *testing.T) {
	body := make([]byte, 4)
	binary.BigEndian.PutUint32(body, 987654)
	msgs, err := decodeLivePackets(encodeLivePacket(1, 3, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Kind != "popularity" || msgs[0].Popularity != 987654 {
		t.Fatalf("unexpected popularity messages: %+v", msgs)
	}
}

func TestDecodeLivePacketsMalformed(t *testing.T) {
	if _, err := decodeLivePackets([]byte{1, 2, 3}); err == nil {
		t.Fatal("short packet should fail")
	}
	bad := encodeLivePacket(0, 5, nil)
	binary.BigEndian.PutUint32(bad[0:4], 999)
	if _, err := decodeLivePackets(bad); err == nil {
		t.Fatal("truncated packet should fail")
	}
}

// --- minimal mock RFC 6455 server used by ConnectLiveDanmaku test ---

func testWSAccept(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func readClientFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return op, payload, nil
}

func writeServerFrame(w io.Writer, op byte, payload []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x80|(op&0x0F))
	switch {
	case len(payload) <= 125:
		hdr = append(hdr, byte(len(payload)))
	case len(payload) <= 0xFFFF:
		hdr = append(hdr, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		hdr = append(hdr, 127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(len(payload)))
		hdr = append(hdr, ext[:]...)
	}
	if _, err := w.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

func TestWSUsesHTTPProxy(t *testing.T) {
	got := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	if _, err := dialWS(t.Context(), "wss://example.invalid/sub", nil, http.ProxyURL(u)); err == nil {
		t.Fatal("ignored proxy failure")
	}
	select {
	case req := <-got:
		if req != "CONNECT example.invalid:443" {
			t.Fatal(req)
		}
	default:
		t.Fatal("proxy bypassed")
	}
}

func TestConnectLiveDanmakuMockWS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srvErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			srvErr <- err
			return
		}
		defer req.Body.Close()
		if req.URL.Path != "/sub" {
			srvErr <- fmt.Errorf("unexpected handshake path %q", req.URL.Path)
			return
		}
		if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || req.Header.Get("Sec-WebSocket-Version") != "13" {
			srvErr <- fmt.Errorf("bad handshake headers: %v", req.Header)
			return
		}
		key := req.Header.Get("Sec-WebSocket-Key")
		if key == "" {
			srvErr <- fmt.Errorf("missing websocket key")
			return
		}
		resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + testWSAccept(key) + "\r\n\r\n"
		if _, err := io.WriteString(conn, resp); err != nil {
			srvErr <- err
			return
		}

		// Verify the op=7 auth packet.
		op, payload, err := readClientFrame(br)
		if err != nil {
			srvErr <- err
			return
		}
		if op != wsOpBinary || len(payload) < 16 {
			srvErr <- fmt.Errorf("expected binary auth frame, got op=%d len=%d", op, len(payload))
			return
		}
		if gotLen := int(binary.BigEndian.Uint32(payload[0:4])); gotLen != len(payload) {
			srvErr <- fmt.Errorf("auth packet length %d, frame %d", gotLen, len(payload))
			return
		}
		if ver := binary.BigEndian.Uint16(payload[6:8]); ver != 1 {
			srvErr <- fmt.Errorf("auth protover = %d, want 1", ver)
			return
		}
		if authOp := binary.BigEndian.Uint32(payload[8:12]); authOp != 7 {
			srvErr <- fmt.Errorf("auth op = %d, want 7", authOp)
			return
		}
		var auth map[string]any
		if err := json.Unmarshal(payload[16:], &auth); err != nil {
			srvErr <- fmt.Errorf("bad auth json: %w", err)
			return
		}
		if auth["uid"] != float64(42) || auth["roomid"] != float64(12345) || auth["key"] != "test-token" ||
			auth["protover"] != float64(3) || auth["platform"] != "web" || auth["type"] != float64(2) || auth["buvid"] != "buvid3-test" {
			srvErr <- fmt.Errorf("unexpected auth payload: %v", auth)
			return
		}

		inner := append(
			encodeLivePacket(0, 5, []byte(liveDanmuJSON("WS弹幕一", "主播甲", 11, 0xFFFFFF))),
			encodeLivePacket(0, 5, []byte(liveDanmuJSON("WS弹幕二", "主播乙", 22, 0x00CCFF)))...,
		)
		// Send brotli packed batch.
		packed := encodeLivePacket(3, 5, brotliCompress(t, inner))
		if err := writeServerFrame(conn, wsOpBinary, packed); err != nil {
			srvErr <- err
			return
		}
		// Also send an op=3 popularity packet.
		pop := make([]byte, 4)
		binary.BigEndian.PutUint32(pop, 4567)
		if err := writeServerFrame(conn, wsOpBinary, encodeLivePacket(1, 3, pop)); err != nil {
			srvErr <- err
			return
		}

		// Wait for the client to close.
		for {
			op, _, err := readClientFrame(br)
			if err != nil {
				srvErr <- nil
				return
			}
			if op == wsOpClose {
				srvErr <- nil
				return
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	msgs := make(chan LiveMessage, 8)
	done := make(chan error, 1)
	wsURL := "ws://" + ln.Addr().String() + "/sub"
	go func() {
		done <- ConnectLiveDanmaku(ctx, 12345, 42, "buvid3-test", LiveDanmakuInfo{Token: "test-token", Hosts: []string{wsURL}}, func(m LiveMessage) {
			msgs <- m
		})
	}()

	collect := func() LiveMessage {
		t.Helper()
		select {
		case m := <-msgs:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for live message")
			return LiveMessage{}
		}
	}
	first, second := collect(), collect()
	if first.Kind != "danmaku" || first.Text != "WS弹幕一" || first.Author != "主播甲" || first.AuthorUID != 11 {
		t.Fatalf("first message: %+v", first)
	}
	if second.Kind != "danmaku" || second.Text != "WS弹幕二" || second.Color != 0x00CCFF {
		t.Fatalf("second message: %+v", second)
	}
	pop := collect()
	if pop.Kind != "popularity" || pop.Popularity != 4567 {
		t.Fatalf("popularity: %+v", pop)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ConnectLiveDanmaku returned error on cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ConnectLiveDanmaku did not exit after cancel")
	}
	select {
	case err := <-srvErr:
		if err != nil {
			t.Fatalf("mock server: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("mock server did not finish")
	}
}

func TestFetchLivePlayStream(t *testing.T) {
	var lastQuery url.Values
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xlive/web-room/v2/index/getRoomPlayInfo" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Referer") != "https://live.bilibili.com/" || r.Header.Get("Origin") != "https://live.bilibili.com" {
			t.Errorf("live headers = %v", r.Header)
		}
		lastQuery = r.URL.Query()
		fmt.Fprint(w, `{"code":0,"message":"0","data":{
			"live_status":1,
			"playurl_info":{"playurl":{
				"g_qn_desc":[{"qn":400,"desc":"蓝光"},{"qn":10000,"desc":"原画"}],
				"stream":[
					{"protocol_name":"http_hls","format":[{"format_name":"fmp4","codec":[
						{"codec_name":"avc","current_qn":400,"accept_qn":[400],"base_url":"/hls.m4s","url_info":[{"host":"https://hls.example.com","extra":"?h=1"}]}
					]}]},
					{"protocol_name":"http_stream","format":[{"format_name":"flv","codec":[
						{"codec_name":"hevc","current_qn":10000,"accept_qn":[10000,400],"base_url":"/hevc.flv","url_info":[{"host":"https://hevc.example.com","extra":"?x=1"}]},
						{"codec_name":"avc","current_qn":10000,"accept_qn":[10000,400],"base_url":"/avc.flv","url_info":[
							{"host":"https://cdn1.example.com","extra":"?a=1"},
							{"host":"https://cdn1.example.com","extra":"?a=1"}
						]}
					]}]}
				]
			}}
		}}`)
	})
	s, err := c.FetchLivePlayStream(t.Context(), 12345, 0)
	if err != nil {
		t.Fatal(err)
	}
	if lastQuery.Get("room_id") != "12345" || lastQuery.Get("qn") != "10000" || lastQuery.Get("protocol") != "0,1" ||
		lastQuery.Get("format") != "0,1,2" || lastQuery.Get("codec") != "0,1" || lastQuery.Get("platform") != "web" ||
		lastQuery.Get("ptype") != "8" || lastQuery.Get("dolby") != "5" || lastQuery.Get("panorama") != "1" {
		t.Fatalf("play stream query = %v", lastQuery)
	}
	wantURLs := []string{"https://cdn1.example.com/avc.flv?a=1"}
	if !reflect.DeepEqual(s.URLs, wantURLs) || s.QN != 10000 || s.QNLabel != "原画" {
		t.Fatalf("stream = %+v", s)
	}
	wantQ := []QualityOption{{10000, "原画"}, {400, "蓝光"}}
	if !reflect.DeepEqual(s.Qualities, wantQ) {
		t.Fatalf("qualities = %+v, want %+v", s.Qualities, wantQ)
	}
	if s.Headers["Referer"] != "https://live.bilibili.com/" || s.Headers["Origin"] != "https://live.bilibili.com" || s.Headers["User-Agent"] == "" {
		t.Fatalf("stream headers = %+v", s.Headers)
	}

	if _, err := c.FetchLivePlayStream(t.Context(), 12345, 400); err != nil {
		t.Fatal(err)
	}
	if lastQuery.Get("qn") != "400" {
		t.Fatalf("preferQN query = %v", lastQuery)
	}

	offline := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"message":"0","data":{"live_status":0,"playurl_info":null}}`)
	})
	if _, err := offline.FetchLivePlayStream(t.Context(), 12345, 0); err == nil || err.Error() != "主播当前未开播" {
		t.Fatalf("offline error = %v", err)
	}
}

func TestFetchLivePopular(t *testing.T) {
	var lastQuery url.Values
	lolCalls := 0
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lol":
			lolCalls++
			fmt.Fprint(w, `<html>"access_id":"abc\/def+1"</html>`)
		case "/xlive/web-interface/v1/second/getList":
			if r.Header.Get("Referer") != "https://live.bilibili.com/" || r.Header.Get("Origin") != "https://live.bilibili.com" {
				t.Errorf("live headers = %v", r.Header)
			}
			if cookie, err := r.Cookie("buvid3"); err != nil || cookie.Value != "3" {
				t.Errorf("buvid3 cookie = %v %v", cookie, err)
			}
			lastQuery = r.URL.Query()
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"has_more":1,"list":[
				{"roomid":101,"uid":7,"uname":"主播A","title":"直播标题","face":"https://i0.hdslb.com/face.jpg","cover":"https://i0.hdslb.com/cover.jpg","area_name_v2":"网游","parent_area_name":"网游","online":1234,"live_status":1},
				{"roomid":102,"uid":8,"uname":"主播B","title":"另一个","cover":"//i0.hdslb.com/c2.jpg","area_name":"单机","parent_area_name":"单机","online":55,"live_status":1}
			]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	rooms, hasMore, err := c.FetchLivePopular(t.Context(), 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if lastQuery.Get("platform") != "web" || lastQuery.Get("parent_area_id") != "2" || lastQuery.Get("area_id") != "0" ||
		!lastQuery.Has("sort_type") || lastQuery.Get("sort_type") != "" || lastQuery.Get("page") != "1" ||
		lastQuery.Get("w_webid") != "abc/def+1" || len(lastQuery.Get("w_rid")) != 32 || lastQuery.Get("wts") == "" {
		t.Fatalf("popular query = %v", lastQuery)
	}
	if lolCalls != 1 || !hasMore || len(rooms) != 2 {
		t.Fatalf("popular = %+v hasMore=%v lolCalls=%d", rooms, hasMore, lolCalls)
	}
	if rooms[0].RoomID != 101 || rooms[0].UID != 7 || rooms[0].Uname != "主播A" || rooms[0].Title != "直播标题" ||
		rooms[0].AreaName != "网游" || rooms[0].ParentAreaName != "网游" || rooms[0].Online != 1234 || rooms[0].LiveStatus != 1 ||
		rooms[0].Cover != "https://i0.hdslb.com/cover.jpg" {
		t.Fatalf("room[0] = %+v", rooms[0])
	}
	if rooms[1].RoomID != 102 || rooms[1].AreaName != "单机" || rooms[1].Cover != "https://i0.hdslb.com/c2.jpg" {
		t.Fatalf("room[1] = %+v", rooms[1])
	}
}

func TestFetchLivePopularHot(t *testing.T) {
	var gotQuery url.Values
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xlive/web-interface/v1/second/getListByArea" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		items := make([]string, 24)
		for i := range items {
			items[i] = fmt.Sprintf(`{"roomid":%d,"uid":1,"uname":"U","title":"T","online":10,"live_status":1}`, i+1)
		}
		fmt.Fprintf(w, `{"code":0,"message":"0","data":{"list":[%s]}}`, strings.Join(items, ","))
	})
	rooms, hasMore, err := c.FetchLivePopular(t.Context(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery.Get("platform") != "web" || gotQuery.Get("sort") != "online" || gotQuery.Get("page_size") != "30" ||
		gotQuery.Get("page") != "1" || len(gotQuery.Get("w_rid")) != 32 || gotQuery.Get("wts") == "" {
		t.Fatalf("hot query = %v", gotQuery)
	}
	if len(rooms) != 24 || !hasMore {
		t.Fatalf("hot rooms=%d hasMore=%v", len(rooms), hasMore)
	}
}

func TestFetchLiveWebIDCacheAndExtraction(t *testing.T) {
	calls := 0
	fail := false
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lol" {
			t.Errorf("path = %q", r.URL.Path)
		}
		calls++
		if fail {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if r.Header.Get("Referer") != "https://live.bilibili.com/" || r.Header.Get("Origin") != "https://live.bilibili.com" {
			t.Errorf("live headers = %v", r.Header)
		}
		fmt.Fprint(w, `<html>..."access_id":"a\/b\\c"...</html>`)
	})
	if got := c.fetchLiveWebID(t.Context(), false); got != `a/b\c` {
		t.Fatalf("web id = %q", got)
	}
	if got := c.fetchLiveWebID(t.Context(), false); got != `a/b\c` || calls != 1 {
		t.Fatalf("cached web id = %q calls=%d", got, calls)
	}
	if got := c.fetchLiveWebID(t.Context(), true); got != `a/b\c` || calls != 2 {
		t.Fatalf("refreshed web id = %q calls=%d", got, calls)
	}
	fail = true
	if got := c.fetchLiveWebID(t.Context(), true); got != "" {
		t.Fatalf("failed refresh should return empty, got %q", got)
	}
}

func TestFetchLivePopularHotRiskRetry(t *testing.T) {
	const navBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`
	attempts, navCalls := 0, 0
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case navPath:
			navCalls++
			fmt.Fprint(w, navBody)
		case "/xlive/web-interface/v1/second/getListByArea":
			attempts++
			q := r.URL.Query()
			if len(q.Get("w_rid")) != 32 || q.Get("page_size") != "30" || q.Get("sort") != "online" {
				t.Errorf("hot query = %v", q)
			}
			if attempts == 1 {
				fmt.Fprint(w, `{"code":-352,"message":"风控校验失败"}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"list":[{"roomid":1,"uid":2,"uname":"U","title":"T","online":5,"live_status":1}]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	rooms, hasMore, err := c.FetchLivePopular(t.Context(), 0, 1)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != 1 || hasMore {
		t.Fatalf("rooms=%+v hasMore=%v err=%v", rooms, hasMore, err)
	}
	if attempts != 2 || navCalls != 1 {
		t.Fatalf("attempts=%d navCalls=%d", attempts, navCalls)
	}
}

func TestFetchLivePopularHotFallback(t *testing.T) {
	const navBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`
	attempts, recommendCalls, lolCalls := 0, 0, 0
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case navPath:
			fmt.Fprint(w, navBody)
		case "/lol":
			lolCalls++
			fmt.Fprint(w, `"access_id":"webid"`)
		case "/xlive/web-interface/v1/second/getListByArea":
			attempts++
			fmt.Fprint(w, `{"code":-352,"message":"风控校验失败"}`)
		case "/room/v1/room/get_user_recommend":
			recommendCalls++
			q := r.URL.Query()
			if q.Get("page") != "1" || q.Get("page_size") != "30" {
				t.Errorf("recommend query = %v", q)
			}
			// Fail so the second fallback path is exercised as well.
			fmt.Fprint(w, `{"code":-400,"message":"bad request"}`)
		case "/xlive/web-interface/v1/second/getList":
			q := r.URL.Query()
			if q.Get("parent_area_id") != "0" || q.Get("area_id") != "0" || q.Get("platform") != "web" ||
				q.Get("page") != "1" || q.Get("w_webid") != "webid" || len(q.Get("w_rid")) != 32 {
				t.Errorf("fallback list query = %v", q)
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"has_more":1,"list":[{"roomid":77,"uid":8,"uname":"U","title":"T","online":9,"live_status":1}]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	rooms, hasMore, err := c.FetchLivePopular(t.Context(), 0, 1)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != 77 || !hasMore {
		t.Fatalf("rooms=%+v hasMore=%v err=%v", rooms, hasMore, err)
	}
	if attempts != 2 || recommendCalls != 1 || lolCalls != 1 {
		t.Fatalf("attempts=%d recommend=%d lol=%d", attempts, recommendCalls, lolCalls)
	}

	// Direct recommend fallback also recovers the popular list.
	recClient := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case navPath:
			fmt.Fprint(w, navBody)
		case "/xlive/web-interface/v1/second/getListByArea":
			fmt.Fprint(w, `{"code":-352,"message":"风控校验失败"}`)
		case "/room/v1/room/get_user_recommend":
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("page_size") != "30" {
				t.Errorf("recommend query = %v", r.URL.Query())
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"list":[{"roomid":88,"uid":9,"uname":"U2","title":"T2","online":3,"live_status":1}]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	rooms, hasMore, err = recClient.FetchLivePopular(t.Context(), 0, 2)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != 88 || hasMore {
		t.Fatalf("recommend rooms=%+v hasMore=%v err=%v", rooms, hasMore, err)
	}
}

func TestFetchLivePopularAreaRiskRefreshAndFallback(t *testing.T) {
	const navBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`
	lolCalls, attempts, fallbackCalls := 0, 0, 0
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case navPath:
			fmt.Fprint(w, navBody)
		case "/lol":
			lolCalls++
			if lolCalls == 1 {
				fmt.Fprint(w, `"access_id":"oldid"`)
				return
			}
			fmt.Fprint(w, `"access_id":"newid"`)
		case "/xlive/web-interface/v1/second/getList":
			attempts++
			q := r.URL.Query()
			if len(q.Get("w_rid")) != 32 || q.Get("parent_area_id") != "2" || q.Get("area_id") != "0" || q.Get("page") != "1" {
				t.Errorf("area query = %v", q)
			}
			if attempts == 1 && q.Get("w_webid") != "oldid" {
				t.Errorf("first w_webid = %q", q.Get("w_webid"))
			}
			if attempts > 1 && q.Get("w_webid") != "newid" {
				t.Errorf("retry w_webid = %q", q.Get("w_webid"))
			}
			fmt.Fprint(w, `{"code":-352,"message":"风控校验失败"}`)
		case "/room/v1/Area/getRoomList":
			fallbackCalls++
			q := r.URL.Query()
			if q.Get("platform") != "web" || q.Get("parent_area_id") != "2" || q.Get("area_id") != "0" ||
				q.Get("sort_type") != "online" || q.Get("page") != "1" || q.Get("page_size") != "30" {
				t.Errorf("area fallback query = %v", q)
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":[{"roomid":55,"uid":6,"uname":"U","title":"T","online":8,"area_v2_name":"网游","area_v2_parent_name":"网游"}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	rooms, hasMore, err := c.FetchLivePopular(t.Context(), 2, 1)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != 55 || rooms[0].AreaName != "网游" || rooms[0].ParentAreaName != "网游" || hasMore {
		t.Fatalf("rooms=%+v hasMore=%v err=%v", rooms, hasMore, err)
	}
	if lolCalls != 2 || attempts != 2 || fallbackCalls != 1 {
		t.Fatalf("lol=%d attempts=%d fallback=%d", lolCalls, attempts, fallbackCalls)
	}
}

func TestLiveListsEnsureBuvid(t *testing.T) {
	c := NewClient()
	spiCalls := 0
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			spiCalls++
			return response(`{"code":0,"data":{"b_3":"guest3","b_4":"guest4"}}`)
		case navPath:
			return response(`{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`)
		case "/xlive/web-interface/v1/second/getListByArea":
			if ck, err := r.Cookie("buvid3"); err != nil || ck.Value != "guest3" {
				t.Errorf("live buvid3 = %v %v", ck, err)
			}
			return response(`{"code":0,"message":"0","data":{"list":[{"roomid":1,"uid":2,"uname":"U","title":"T","online":5,"live_status":1}]}}`)
		case "/xlive/web-ucenter/user/following":
			if ck, err := r.Cookie("buvid3"); err != nil || ck.Value != "guest3" {
				t.Errorf("followed buvid3 = %v %v", ck, err)
			}
			return response(`{"code":0,"message":"0","data":{"total":0,"list":[]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			return response(`{"code":-404}`)
		}
	})
	if rooms, _, err := c.FetchLivePopular(t.Context(), 0, 1); err != nil || len(rooms) != 1 {
		t.Fatalf("popular rooms=%+v err=%v", rooms, err)
	}
	if _, _, err := c.FetchLiveFollowed(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if spiCalls != 1 {
		t.Fatalf("spi calls = %d, want 1", spiCalls)
	}
}

func TestFetchLiveFollowed(t *testing.T) {
	var lastQuery url.Values
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xlive/web-ucenter/user/following" {
			t.Errorf("path = %q", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		if lastQuery.Get("page") == "2" {
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"total":30,"list":[]}}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"message":"0","data":{"total":45,"list":[
			{"roomid":201,"uid":8,"uname":"Up1","title":"开播中","face":"//i0.hdslb.com/face.jpg","room_cover":"//i0.hdslb.com/cover.jpg","area_name_v2":"单机","parent_area_name":"单机","live_status":1,"text_small":"直播中"},
			{"roomid":202,"uid":9,"uname":"Up2","title":"未开播","live_status":0,"text_small":""}
		]}}`)
	})
	rooms, hasMore, err := c.FetchLiveFollowed(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if lastQuery.Get("page") != "1" || lastQuery.Get("page_size") != "20" || lastQuery.Get("ignoreRecord") != "1" || lastQuery.Get("hit_ab") != "true" {
		t.Fatalf("following query = %v", lastQuery)
	}
	if !hasMore || len(rooms) != 1 {
		t.Fatalf("following = %+v hasMore=%v", rooms, hasMore)
	}
	room := rooms[0]
	if room.RoomID != 201 || room.UID != 8 || room.Uname != "Up1" || room.AreaName != "单机" || room.ParentAreaName != "单机" ||
		room.Cover != "https://i0.hdslb.com/cover.jpg" || room.Face != "https://i0.hdslb.com/face.jpg" || room.LiveStatus != 1 {
		t.Fatalf("followed room = %+v", room)
	}
	_, hasMore, err = c.FetchLiveFollowed(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if hasMore {
		t.Fatal("page 2 should not have more")
	}
}

func TestFetchLiveRoomInfo(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/room/v1/Room/get_info":
			if r.URL.Query().Get("room_id") != "123" {
				t.Errorf("room query = %v", r.URL.Query())
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"room_id":123,"short_id":456,"uid":9,"title":"房间标题","online":888,"live_status":1,"user_cover":"//i0.hdslb.com/cover.jpg","keyframe":"https://i0.hdslb.com/k.jpg","area_name":"知识","parent_area_name":"知识"}}`)
		case "/live_user/v1/Master/info":
			if r.URL.Query().Get("uid") != "9" {
				t.Errorf("master query = %v", r.URL.Query())
			}
			fmt.Fprint(w, `{"code":0,"message":"0","data":{"info":{"uid":9,"uname":"主播甲","face":"https://i0.hdslb.com/face.jpg"}}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	room, err := c.FetchLiveRoomInfo(t.Context(), 123)
	if err != nil {
		t.Fatal(err)
	}
	if room.RoomID != 123 || room.ShortID != 456 || room.UID != 9 || room.Title != "房间标题" || room.Online != 888 ||
		room.LiveStatus != 1 || room.Cover != "https://i0.hdslb.com/cover.jpg" || room.Uname != "主播甲" ||
		room.Face != "https://i0.hdslb.com/face.jpg" || room.AreaName != "知识" || room.ParentAreaName != "知识" {
		t.Fatalf("room info = %+v", room)
	}
}

func TestReconnectRefreshesLiveCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var tokens []string
	err := connectLive(ctx, LiveDanmakuInfo{Token: "first", Hosts: []string{"wss://first.example/sub"}}, func() (LiveDanmakuInfo, error) {
		return LiveDanmakuInfo{Token: "second", Hosts: []string{"wss://second.example/sub"}}, nil
	}, func(host string, info LiveDanmakuInfo) {
		if !strings.Contains(host, info.Token) {
			t.Fatal("stale host", host)
		}
		tokens = append(tokens, info.Token)
		if len(tokens) == 2 {
			cancel()
		}
	})
	if err != nil || len(tokens) != 2 || tokens[1] != "second" {
		t.Fatal(err, tokens)
	}
}
func TestFetchLiveDanmakuInfo(t *testing.T) {
	var gotQuery url.Values
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x/frontend/finger/spi" {
			fmt.Fprint(w, `{"code":0,"data":{"b_3":"3","b_4":"4"}}`)
			return
		}
		if r.URL.Path != "/xlive/web-room/v1/index/getDanmuInfo" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		fmt.Fprint(w, `{"code":0,"message":"0","data":{"token":"dm-token","host_list":[
			{"host":"broadcastlv.chat.bilibili.com","port":2243,"wss_port":443},
			{"host":"broadcastlv.chat.bilibili.com","port":2243,"wss_port":443},
			{"host":"broadcastlv2.chat.bilibili.com","port":2243,"wss_port":8443}
		]}}`)
	})
	c.SetCookies(AuthCookies{})
	info, err := c.FetchLiveDanmakuInfo(t.Context(), 12345)
	if c.Cookies().Buvid3 != "3" {
		t.Fatal("missing buvid")
	}
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery.Get("id") != "12345" || gotQuery.Get("type") != "0" || gotQuery.Get("w_rid") == "" || gotQuery.Get("wts") == "" {
		t.Fatalf("danmaku info query = %v", gotQuery)
	}
	if info.Token != "dm-token" {
		t.Fatalf("token = %q", info.Token)
	}
	wantHosts := []string{"wss://broadcastlv.chat.bilibili.com:443/sub", "wss://broadcastlv2.chat.bilibili.com:8443/sub"}
	if !reflect.DeepEqual(info.Hosts, wantHosts) {
		t.Fatalf("hosts = %v, want %v", info.Hosts, wantHosts)
	}
}

func TestSendLiveDanmaku(t *testing.T) {
	var forms []url.Values
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/msg/send" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		forms = append(forms, r.PostForm)
		fmt.Fprint(w, `{"code":0,"message":"0","data":{}}`)
	})
	if err := c.SendLiveDanmaku(t.Context(), 555, "你好", 0); err != nil {
		t.Fatal(err)
	}
	if err := c.SendLiveDanmaku(t.Context(), 555, "红色", 0xFF0000); err != nil {
		t.Fatal(err)
	}
	if len(forms) != 2 {
		t.Fatalf("got %d requests, want 2", len(forms))
	}
	f := forms[0]
	if f.Get("bubble") != "0" || f.Get("msg") != "你好" || f.Get("color") != "16777215" || f.Get("mode") != "1" ||
		f.Get("fontsize") != "25" || f.Get("rnd") == "" || f.Get("roomid") != "555" || f.Get("csrf") != "token" || f.Get("csrf_token") != "token" {
		t.Fatalf("default csrf form = %v", f)
	}
	if forms[1].Get("color") != "16711680" || forms[1].Get("msg") != "红色" {
		t.Fatalf("custom color form = %v", forms[1])
	}

	if err := c.SendLiveDanmaku(t.Context(), 555, "   ", 0); err == nil {
		t.Fatal("blank danmaku should fail")
	}
	if len(forms) != 2 {
		t.Fatal("blank danmaku must not reach the API")
	}
	if err := NewClient().SendLiveDanmaku(context.Background(), 555, "hi", 0); err == nil || err.Error() != "bili: missing CSRF cookie" {
		t.Fatalf("missing csrf error = %v", err)
	}
}

func TestParseLiveTarget(t *testing.T) {
	valid := map[string]int64{
		"https://live.bilibili.com/12345":          12345,
		"https://live.bilibili.com/12345/":         12345,
		"live.bilibili.com/12345?visit_id=abc":     12345,
		"http://live.bilibili.com/67890":           67890,
		"  https://www.live.bilibili.com/42?x=1  ": 42,
		"https://live.bilibili.com/blanc/8888?x=1": 8888,
		"https://m.live.bilibili.com/h5/9999?x=1":  9999,
	}
	for input, want := range valid {
		got, ok := ParseLiveTarget(input)
		if !ok || got != want {
			t.Errorf("ParseLiveTarget(%q) = (%d, %v), want (%d, true)", input, got, ok, want)
		}
	}
	invalid := []string{
		"",
		"https://www.bilibili.com/video/BV1xx411c7mD",
		"https://live.bilibili.com/",
		"https://live.bilibili.com/abc",
		"https://live.bilibili.com/0",
		"https://evil.com/12345",
		"https://live.bilibili.com:8443/12345",
		"ftp://live.bilibili.com/12345",
	}
	for _, input := range invalid {
		if got, ok := ParseLiveTarget(input); ok {
			t.Errorf("ParseLiveTarget(%q) = (%d, true), want false", input, got)
		}
	}
}

func TestWSConnCloseUnblocksBlockedWrite(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	ws := &wsConn{conn: client, br: bufio.NewReader(client)}

	started := make(chan struct{})
	writeErr := make(chan error, 1)
	go func() {
		close(started)
		writeErr <- ws.writeFrame(wsOpBinary, bytes.Repeat([]byte("x"), 128))
	}()
	<-started
	time.Sleep(50 * time.Millisecond) // let the write block on the stalled peer

	closed := make(chan error, 1)
	go func() { closed <- ws.Close() }()
	select {
	case <-closed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("wsConn.Close blocked while a write was stalled")
	}
	select {
	case err := <-writeErr:
		if err == nil {
			t.Fatal("blocked write unexpectedly succeeded after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked write did not unblock after Close")
	}
}

func TestWSConnCloseUnblocksBlockedRead(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	ws := &wsConn{conn: client, br: bufio.NewReader(client)}
	readErr := make(chan error, 1)
	go func() {
		_, _, _, err := ws.readFrame()
		readErr <- err
	}()
	time.Sleep(30 * time.Millisecond)

	closed := make(chan error, 1)
	go func() { closed <- ws.Close() }()
	select {
	case <-closed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("wsConn.Close blocked while a read was stalled")
	}
	select {
	case err := <-readErr:
		if err == nil {
			t.Fatal("blocked read unexpectedly succeeded after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked read did not unblock after Close")
	}
}

func TestDecodeLivePacketsDecompressionBomb(t *testing.T) {
	bomb := bytes.Repeat([]byte("A"), maxLiveDecompressed+4096)
	if msgs, err := decodeLivePackets(encodeLivePacket(2, 5, zlibCompress(t, bomb))); err == nil {
		t.Fatalf("zlib bomb decoded into %d messages without error", len(msgs))
	}
	if msgs, err := decodeLivePackets(encodeLivePacket(3, 5, brotliCompress(t, bomb))); err == nil {
		t.Fatalf("brotli bomb decoded into %d messages without error", len(msgs))
	}
}

func TestDecodeLivePacketsMessageAndTextCaps(t *testing.T) {
	long := strings.Repeat("弹", 800) // 2400 bytes and 800 runes
	var packets []byte
	for i := 0; i < maxLiveMessages+50; i++ {
		packets = append(packets, encodeLivePacket(0, 5, []byte(liveDanmuJSON(long, "甲", int64(i), 0xFFFFFF)))...)
	}
	msgs, err := decodeLivePackets(packets)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != maxLiveMessages {
		t.Fatalf("got %d messages, want cap %d", len(msgs), maxLiveMessages)
	}
	if n := len(msgs[0].Text); n > maxLiveTextBytes {
		t.Fatalf("text length = %d bytes, want <= %d", n, maxLiveTextBytes)
	}
	if r := len([]rune(msgs[0].Text)); r > maxLiveTextRunes {
		t.Fatalf("text length = %d runes, want <= %d", r, maxLiveTextRunes)
	}
}

func TestConnectLiveDanmakuBatchSingleCallback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()

	srvErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			srvErr <- err
			return
		}
		defer req.Body.Close()
		key := req.Header.Get("Sec-WebSocket-Key")
		resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + testWSAccept(key) + "\r\n\r\n"
		if _, err := io.WriteString(conn, resp); err != nil {
			srvErr <- err
			return
		}
		if _, _, err := readClientFrame(br); err != nil { // auth packet
			srvErr <- err
			return
		}
		inner := append(
			encodeLivePacket(0, 5, []byte(liveDanmuJSON("批量一", "甲", 1, 0xFFFFFF))),
			encodeLivePacket(0, 5, []byte(liveDanmuJSON("批量二", "乙", 2, 0xFF0000)))...,
		)
		inner = append(inner, encodeLivePacket(0, 5, []byte(liveDanmuJSON("批量三", "丙", 3, 0x00FF00)))...)
		if err := writeServerFrame(conn, wsOpBinary, encodeLivePacket(3, 5, brotliCompress(t, inner))); err != nil {
			srvErr <- err
			return
		}
		for {
			op, _, err := readClientFrame(br)
			if err != nil {
				srvErr <- nil
				return
			}
			if op == wsOpClose {
				srvErr <- nil
				return
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	batches := make(chan []LiveMessage, 4)
	done := make(chan error, 1)
	wsURL := "ws://" + ln.Addr().String() + "/sub"
	go func() {
		done <- ConnectLiveDanmakuBatch(ctx, 12345, 42, "buvid3-test", LiveDanmakuInfo{Token: "test-token", Hosts: []string{wsURL}}, func(msgs []LiveMessage) {
			batches <- append([]LiveMessage(nil), msgs...)
		})
	}()

	var got []LiveMessage
	select {
	case got = <-batches:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for danmaku batch")
	}
	if len(got) != 3 || got[0].Text != "批量一" || got[1].Text != "批量二" || got[2].Text != "批量三" {
		t.Fatalf("unexpected batch: %+v", got)
	}
	select {
	case extra := <-batches:
		t.Fatalf("expected one batch callback, got extra %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ConnectLiveDanmakuBatch returned error on cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ConnectLiveDanmakuBatch did not exit after cancel")
	}
	select {
	case err := <-srvErr:
		if err != nil {
			t.Fatalf("mock server: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("mock server did not finish")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseGoroutines {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseGoroutines {
		t.Fatalf("goroutine leak: before=%d after=%d", baseGoroutines, n)
	}
}

func TestCooldownDoesNotRefreshWBI(t *testing.T) {
	for _, retry := range []func(error) bool{retryableSpaceError, isLiveRiskError} {
		if retry(fmt.Errorf("wrapped: %w", ErrRateLimited)) || !retry(&APIError{Code: -352}) {
			t.Fatal("cooldown and server response confused")
		}
	}
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response { t.Fatalf("unexpected request %v", r.URL); return nil })
	const path = "/x/space/wbi/arc/search"
	c.markCooldown(path)
	if err := c.signedRequestWithHeaders(t.Context(), path, nil, nil, true, nil); err != ErrRateLimited || !c.inCooldown(path) {
		t.Fatal(err)
	}
}

func TestIsAllowedMediaHost(t *testing.T) {
	allowed := []string{
		"https://i0.hdslb.com/sub.json",
		"//i0.hdslb.com/sub.json",
		"https://api.bilibili.com/x/player",
		"https://www.bilibili.com/sub",
		"https://upos.bilivideo.com/sub",
		"https://hdslb.com/sub",
		"https://sub.biliapi.net/sub",
	}
	for _, u := range allowed {
		if !IsAllowedMediaHost(u) {
			t.Errorf("IsAllowedMediaHost(%q) = false, want true", u)
		}
	}
	rejected := []string{
		"",
		"http://i0.hdslb.com/sub.json",
		"https://evil.com/sub.json",
		"https://hdslb.com.evil.com/sub.json",
		"https://evil-hdslb.com/sub.json",
		"https://127.0.0.1/sub.json",
		"https://localhost/sub.json",
		"https://user:pass@i0.hdslb.com/sub.json",
		"ftp://i0.hdslb.com/sub.json",
		"/relative/path",
	}
	for _, u := range rejected {
		if IsAllowedMediaHost(u) {
			t.Errorf("IsAllowedMediaHost(%q) = true, want false", u)
		}
	}
	c := NewClient()
	if _, err := c.FetchSubtitleCues(context.Background(), "https://evil.example.com/sub.json"); err == nil {
		t.Fatal("untrusted subtitle host should be rejected")
	}
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.URL.String() != "https://i0.hdslb.com/sub.json" {
			t.Fatal(r.URL)
		}
		return response(`{"body":[]}`)
	})
	if _, err := c.FetchSubtitleCues(t.Context(), "http://i0.hdslb.com/sub.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.FetchSubtitleCues(t.Context(), "https://evil.example.com"); err == nil {
		t.Fatal("transport bypassed allowlist")
	}
}

func TestDanmakuLengthLimits(t *testing.T) {
	c := NewClient()
	if err := c.PostDanmaku(context.Background(), 1, 2, 0, " ", 0, 0, 0); err == nil {
		t.Fatal("blank VOD danmaku should fail")
	}
	if err := c.PostDanmaku(context.Background(), 1, 2, 0, strings.Repeat("弹", 101), 0, 0, 0); err == nil {
		t.Fatal("101-rune VOD danmaku should fail")
	}
	if err := c.SendLiveDanmaku(context.Background(), 1, " ", 0); err == nil {
		t.Fatal("blank live danmaku should fail")
	}
	if err := c.SendLiveDanmaku(context.Background(), 1, strings.Repeat("弹", 41), 0); err == nil {
		t.Fatal("41-rune live danmaku should fail")
	}
}
