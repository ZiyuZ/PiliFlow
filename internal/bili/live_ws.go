package bili

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/andybalholm/brotli"
)

const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA

	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMaxMessage = 4 << 20

	maxLiveDecompressed = 4 << 20
	maxLiveMessages     = 500
	maxLiveTextRunes    = 512
	maxLiveTextBytes    = 2 << 10

	wsWriteTimeout = 8 * time.Second
	wsReadTimeout  = 75 * time.Second
)

type wsConn struct {
	conn      net.Conn
	br        *bufio.Reader
	mu        sync.Mutex
	closed    atomic.Bool
	closeOnce sync.Once
}

func (c *wsConn) writeFrameLocked(opcode byte, payload []byte) error {
	if c.closed.Load() {
		return net.ErrClosed
	}
	var hdr [14]byte
	n := 2
	hdr[0] = 0x80 | (opcode & 0x0F)
	switch {
	case len(payload) <= 125:
		hdr[1] = 0x80 | byte(len(payload))
	case len(payload) <= 0xFFFF:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(len(payload)))
		n = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(len(payload)))
		n = 10
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	copy(hdr[n:n+4], mask[:])
	n += 4
	buf := make([]byte, n+len(payload))
	copy(buf, hdr[:n])
	for i, b := range payload {
		buf[n+i] = b ^ mask[i%4]
	}
	_, err := c.conn.Write(buf)
	return err
}

func (c *wsConn) writeFrame(opcode byte, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout)); err != nil {
		return err
	}
	return c.writeFrameLocked(opcode, payload)
}

// Close is safe to call concurrently with blocked reads or writes. It never
// waits for the write lock: if a write is already in flight it simply expires
// the connection deadline and closes the underlying socket, unblocking every
// blocked operation immediately.
func (c *wsConn) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		if c.mu.TryLock() {
			if !c.closed.Load() {
				_ = c.conn.SetWriteDeadline(time.Now().Add(150 * time.Millisecond))
				_ = c.writeFrameLocked(wsOpClose, nil)
				c.closed.Store(true)
			}
			c.mu.Unlock()
		} else {
			c.closed.Store(true)
		}
		_ = c.conn.SetDeadline(time.Now())
		closeErr = c.conn.Close()
	})
	return closeErr
}

func (c *wsConn) readFrame() (bool, byte, []byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin := hdr[0]&0x80 != 0
	opcode := hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > wsMaxMessage {
		return false, 0, nil, errors.New("bili: websocket frame too large")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

// readMessage returns the next complete text/binary message, transparently
// handling control frames and fragmented messages.
func (c *wsConn) readMessage() (byte, []byte, error) {
	var (
		msgOp   byte
		buf     []byte
		inFrag  bool
		started bool
	)
	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch opcode {
		case wsOpPing:
			_ = c.writeFrame(wsOpPong, payload)
		case wsOpPong:
		case wsOpClose:
			_ = c.writeFrame(wsOpClose, payload)
			return 0, nil, io.EOF
		case wsOpText, wsOpBinary:
			if inFrag {
				return 0, nil, errors.New("bili: unexpected websocket data frame during fragmentation")
			}
			msgOp = opcode
			started = true
			buf = append(buf[:0], payload...)
			if fin {
				return msgOp, buf, nil
			}
			inFrag = true
		case wsOpContinuation:
			if !inFrag || !started {
				return 0, nil, errors.New("bili: unexpected websocket continuation frame")
			}
			if len(buf)+len(payload) > wsMaxMessage {
				return 0, nil, errors.New("bili: websocket message too large")
			}
			buf = append(buf, payload...)
			if fin {
				return msgOp, buf, nil
			}
		default:
			return 0, nil, fmt.Errorf("bili: unsupported websocket opcode %d", opcode)
		}
	}
}

// dialWS opens a minimal RFC 6455 client connection over ws:// or wss://.
func dialWS(ctx context.Context, rawURL string, headers http.Header) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("bili: unsupported websocket scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("bili: missing websocket host")
	}
	port := u.Port()
	if port == "" {
		if scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	netDialer := &net.Dialer{Timeout: 10 * time.Second}
	addr := net.JoinHostPort(host, port)
	var conn net.Conn
	if scheme == "wss" {
		dialer := &tls.Dialer{
			NetDialer: netDialer,
			Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
		}
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = netDialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	fail := func(err error) (*wsConn, error) {
		stopCancel()
		_ = conn.Close()
		return nil, err
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		return fail(err)
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	var reqBuilder strings.Builder
	fmt.Fprintf(&reqBuilder, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&reqBuilder, "Host: %s\r\n", u.Host)
	reqBuilder.WriteString("Upgrade: websocket\r\n")
	reqBuilder.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&reqBuilder, "Sec-WebSocket-Key: %s\r\n", key)
	reqBuilder.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, values := range headers {
		for _, v := range values {
			fmt.Fprintf(&reqBuilder, "%s: %s\r\n", k, v)
		}
	}
	reqBuilder.WriteString("\r\n")
	if _, err := io.WriteString(conn, reqBuilder.String()); err != nil {
		return fail(err)
	}

	br := bufio.NewReader(conn)
	req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	res, err := http.ReadResponse(br, req)
	if err != nil {
		return fail(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		return fail(fmt.Errorf("bili: websocket handshake failed: HTTP %d", res.StatusCode))
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	if !strings.EqualFold(strings.TrimSpace(res.Header.Get("Sec-WebSocket-Accept")), wantAccept) {
		return fail(errors.New("bili: invalid websocket accept key"))
	}
	if !stopCancel() {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		return fail(context.Canceled)
	}
	_ = conn.SetDeadline(time.Time{})
	return &wsConn{conn: conn, br: br}, nil
}

// encodeLivePacket builds a Bilibili live 16-byte-header binary packet.
func encodeLivePacket(proto uint16, op uint32, body []byte) []byte {
	pkt := make([]byte, 16+len(body))
	binary.BigEndian.PutUint32(pkt[0:4], uint32(len(pkt)))
	binary.BigEndian.PutUint16(pkt[4:6], 16)
	binary.BigEndian.PutUint16(pkt[6:8], proto)
	binary.BigEndian.PutUint32(pkt[8:12], op)
	binary.BigEndian.PutUint32(pkt[12:16], 1)
	copy(pkt[16:], body)
	return pkt
}

// decodeLivePackets decodes one or more Bilibili live packets, decompressing
// zlib (ver=2) and brotli (ver=3) batches recursively under a shared size and
// message-count budget.
func decodeLivePackets(data []byte) ([]LiveMessage, error) {
	if len(data) > maxLiveDecompressed {
		return nil, errors.New("bili: live frame exceeds size limit")
	}
	return decodeLivePacketsBudget(data, 0, &liveDecodeBudget{
		remainingBytes: maxLiveDecompressed,
		remainingMsgs:  maxLiveMessages,
	})
}

// decodeLivePacketsDepth is kept for internal callers/tests; each top-level
// call gets its own fresh decode budget.
func decodeLivePacketsDepth(data []byte, depth int) ([]LiveMessage, error) {
	return decodeLivePacketsBudget(data, depth, &liveDecodeBudget{
		remainingBytes: maxLiveDecompressed,
		remainingMsgs:  maxLiveMessages,
	})
}

type liveDecodeBudget struct {
	remainingBytes int
	remainingMsgs  int
}

func readLiveDecompressed(r io.Reader, budget *liveDecodeBudget) ([]byte, error) {
	if budget.remainingBytes <= 0 {
		return nil, errors.New("bili: live payload exceeds decompression limit")
	}
	inner, err := io.ReadAll(io.LimitReader(r, int64(budget.remainingBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(inner) > budget.remainingBytes {
		return nil, errors.New("bili: live payload exceeds decompression limit")
	}
	budget.remainingBytes -= len(inner)
	return inner, nil
}

func capLiveText(s string) string {
	if len(s) <= maxLiveTextBytes && utf8.RuneCountInString(s) <= maxLiveTextRunes {
		return s
	}
	count := 0
	for i := range s {
		if count >= maxLiveTextRunes || i >= maxLiveTextBytes {
			return s[:i]
		}
		count++
	}
	if len(s) > maxLiveTextBytes {
		cut := maxLiveTextBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	return s
}

func decodeLivePacketsBudget(data []byte, depth int, budget *liveDecodeBudget) ([]LiveMessage, error) {
	if depth > 4 {
		return nil, errors.New("bili: live packet nesting too deep")
	}
	var out []LiveMessage
	for off := 0; off < len(data); {
		if budget.remainingMsgs <= 0 {
			break
		}
		if len(data)-off < 16 {
			return nil, io.ErrUnexpectedEOF
		}
		length := int(binary.BigEndian.Uint32(data[off : off+4]))
		headerLen := int(binary.BigEndian.Uint16(data[off+4 : off+6]))
		ver := binary.BigEndian.Uint16(data[off+6 : off+8])
		op := binary.BigEndian.Uint32(data[off+8 : off+12])
		if headerLen < 16 || headerLen > length || length > len(data)-off {
			return nil, errors.New("bili: malformed live packet header")
		}
		body := data[off+headerLen : off+length]
		off += length

		switch {
		case op == 3:
			if len(body) >= 4 && budget.remainingMsgs > 0 {
				budget.remainingMsgs--
				out = append(out, LiveMessage{
					Kind:       "popularity",
					Popularity: binary.BigEndian.Uint32(body[:4]),
					Timestamp:  time.Now(),
				})
			}
		case op == 5:
			switch ver {
			case 0, 1:
				if msg, ok := decodeLiveCommand(body); ok && budget.remainingMsgs > 0 {
					budget.remainingMsgs--
					out = append(out, msg)
				}
			case 2:
				zr, err := zlib.NewReader(bytes.NewReader(body))
				if err != nil {
					return nil, err
				}
				inner, err := readLiveDecompressed(zr, budget)
				closeErr := zr.Close()
				if err != nil {
					return nil, err
				}
				if closeErr != nil {
					return nil, closeErr
				}
				msgs, err := decodeLivePacketsBudget(inner, depth+1, budget)
				if err != nil {
					return nil, err
				}
				out = append(out, msgs...)
			case 3:
				br := brotli.NewReader(bytes.NewReader(body))
				inner, err := readLiveDecompressed(br, budget)
				if err != nil {
					return nil, err
				}
				msgs, err := decodeLivePacketsBudget(inner, depth+1, budget)
				if err != nil {
					return nil, err
				}
				out = append(out, msgs...)
			}
		default:
			// Heartbeats (op=2/3/8) and unknown ops carry no chat message.
		}
	}
	return out, nil
}

func rawInt64(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return int64(f), true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

func decodeLiveCommand(body []byte) (LiveMessage, bool) {
	var raw struct {
		Cmd  string            `json:"cmd"`
		Info []json.RawMessage `json:"info"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return LiveMessage{}, false
	}
	if !strings.HasPrefix(raw.Cmd, "DANMU_MSG") || len(raw.Info) < 3 {
		return LiveMessage{}, false
	}
	var text string
	if err := json.Unmarshal(raw.Info[1], &text); err != nil {
		return LiveMessage{}, false
	}
	text = capLiveText(text)
	var user []json.RawMessage
	if err := json.Unmarshal(raw.Info[2], &user); err != nil || len(user) < 2 {
		return LiveMessage{}, false
	}
	uid, _ := rawInt64(user[0])
	var author string
	_ = json.Unmarshal(user[1], &author)
	var color uint32
	var meta []json.RawMessage
	if err := json.Unmarshal(raw.Info[0], &meta); err == nil && len(meta) > 3 {
		if v, ok := rawInt64(meta[3]); ok {
			color = uint32(v)
		}
	}
	return LiveMessage{
		Kind:      "danmaku",
		Text:      text,
		Author:    author,
		AuthorUID: uid,
		Color:     color,
		Timestamp: time.Now(),
	}, true
}

type liveAuthPayload struct {
	UID      int64  `json:"uid"`
	RoomID   int64  `json:"roomid"`
	Protover int    `json:"protover"`
	Buvid    string `json:"buvid"`
	Platform string `json:"platform"`
	Type     int    `json:"type"`
	Key      string `json:"key"`
}

func normalizeWSHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if !strings.Contains(host, "://") {
		host = "wss://" + host
	}
	return host
}

func runLiveConn(ctx context.Context, rawHost string, roomID, uid int64, buvid string, info LiveDanmakuInfo, onBatch func([]LiveMessage)) error {
	headers := http.Header{}
	for k, v := range LiveHeaders() {
		headers.Set(k, v)
	}
	conn, err := dialWS(ctx, rawHost, headers)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	defer func() {
		close(done)
		_ = conn.Close()
		wg.Wait()
	}()

	auth, err := json.Marshal(liveAuthPayload{
		UID:      uid,
		RoomID:   roomID,
		Protover: 3,
		Buvid:    buvid,
		Platform: "web",
		Type:     2,
		Key:      info.Token,
	})
	if err != nil {
		return err
	}
	if err := conn.writeFrame(wsOpBinary, encodeLivePacket(1, 7, auth)); err != nil {
		return err
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := conn.writeFrame(wsOpBinary, encodeLivePacket(1, 2, nil)); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		op, payload, err := conn.readMessage()
		if err != nil {
			return err
		}
		if op != wsOpBinary && op != wsOpText {
			continue
		}
		msgs, err := decodeLivePackets(payload)
		if err != nil {
			continue
		}
		if onBatch != nil && len(msgs) > 0 {
			onBatch(msgs)
		}
	}
}

// ConnectLiveDanmakuBatch connects to the live danmaku stream, reconnecting
// with bounded backoff until ctx is cancelled. All messages decoded from one
// WebSocket frame are delivered together in a single batch callback.
func ConnectLiveDanmakuBatch(ctx context.Context, roomID, uid int64, buvid string, info LiveDanmakuInfo, onBatch func([]LiveMessage)) error {
	return connectLive(ctx, info, nil, func(host string, current LiveDanmakuInfo) {
		_ = runLiveConn(ctx, host, roomID, uid, buvid, current, onBatch)
	})
}

// StreamLiveChat refreshes the token and server list between connection rounds.
func (c *Client) StreamLiveChat(ctx context.Context, roomID, uid int64, onBatch func([]LiveMessage)) error {
	refresh := func() (LiveDanmakuInfo, error) { return c.FetchLiveDanmakuInfo(ctx, roomID) }
	info, err := refresh()
	if err != nil {
		return err
	}
	return connectLive(ctx, info, refresh, func(host string, current LiveDanmakuInfo) {
		_ = runLiveConn(ctx, host, roomID, uid, c.Cookies().Buvid3, current, onBatch)
	})
}

func liveHosts(info LiveDanmakuInfo) []string {
	hosts := make([]string, 0, len(info.Hosts))
	for _, h := range info.Hosts {
		if norm := normalizeWSHost(h); norm != "" {
			hosts = append(hosts, norm)
		}
	}
	return hosts
}

func connectLive(ctx context.Context, info LiveDanmakuInfo, refresh func() (LiveDanmakuInfo, error), connect func(string, LiveDanmakuInfo)) error {
	hosts := liveHosts(info)
	if len(hosts) == 0 {
		return errors.New("bili: no live danmaku hosts")
	}
	backoff := time.Second
	for ctx.Err() == nil {
		for _, host := range hosts {
			if ctx.Err() != nil {
				return nil
			}
			start := time.Now()
			connect(host, info)
			if time.Since(start) >= 30*time.Second {
				backoff = time.Second
				break
			}
			if ctx.Err() != nil {
				return nil
			}
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		backoff *= 2
		if backoff > 10*time.Second {
			backoff = 10 * time.Second
		}
		if refresh != nil {
			if updated, err := refresh(); err == nil && updated.Token != "" {
				if list := liveHosts(updated); len(list) > 0 {
					info, hosts = updated, list
				}
			}
		}
	}
	return nil
}

// ConnectLiveDanmaku connects to the live danmaku stream, reconnecting with
// bounded backoff until ctx is cancelled, delivering messages one at a time.
func ConnectLiveDanmaku(ctx context.Context, roomID, uid int64, buvid string, info LiveDanmakuInfo, onMessage func(LiveMessage)) error {
	var onBatch func([]LiveMessage)
	if onMessage != nil {
		onBatch = func(msgs []LiveMessage) {
			for _, msg := range msgs {
				onMessage(msg)
			}
		}
	}
	return ConnectLiveDanmakuBatch(ctx, roomID, uid, buvid, info, onBatch)
}
