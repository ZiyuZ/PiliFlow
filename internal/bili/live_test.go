package bili

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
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
	if _, err := c.PostDanmaku(context.Background(), 1, 2, 0, " ", 0, 0, 0); err == nil {
		t.Fatal("blank VOD danmaku should fail")
	}
	if _, err := c.PostDanmaku(context.Background(), 1, 2, 0, strings.Repeat("弹", 101), 0, 0, 0); err == nil {
		t.Fatal("101-rune VOD danmaku should fail")
	}
	if err := c.SendLiveDanmaku(context.Background(), 1, " ", 0); err == nil {
		t.Fatal("blank live danmaku should fail")
	}
	if err := c.SendLiveDanmaku(context.Background(), 1, strings.Repeat("弹", 41), 0); err == nil {
		t.Fatal("41-rune live danmaku should fail")
	}
}
