package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/egoist/mygo"
)

var geetestPage = template.Must(template.New("geetest").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>安全验证</title>
<style>body{margin:0;display:grid;place-items:center;height:100vh;font:14px system-ui;color:#586070}</style>
<body><p id="status">正在加载安全验证…</p>
<script>
function finish(status, data) {
  fetch("/result?nonce=" + {{.Nonce}}, {
    method:"POST", headers:{"Content-Type":"application/json"},
    body:JSON.stringify({status, data})
  }).catch(() => document.getElementById("status").textContent="验证连接已断开，请关闭窗口重试");
}
function failed() { finish("error"); }
window["geetest_" + {{.Timestamp}}] = function(response) {
  if (!response || response.status !== "success") return failed();
  try {
    const config = Object.assign({
      gt:{{.GT}}, challenge:{{.Challenge}}, offline:false, new_captcha:true,
      product:"bind", width:"100%", https:true, protocol:"https://"
    }, response.data);
    const t = Geetest(config);
    t.onSuccess(() => finish("success", t.getValidate()));
    t.onError(failed);
    t.onClose(() => finish("close"));
    t.onReady(() => { document.getElementById("status").hidden=true; t.verify(); });
  } catch { failed(); }
};
</script>
<script src="https://static.geetest.com/static/js/fullpage.0.0.0.js" onerror="failed()"></script>
<script src="https://api.geetest.com/gettype.php?gt={{.GT}}&amp;callback=geetest_{{.Timestamp}}" onerror="failed()"></script>
</body></html>`))

type verification struct {
	result bili.SMSChallengeResult
	err    error
}

var errVerification = errors.New("安全验证失败，请重试或使用扫码登录")
var errDismissed = errors.New("已取消安全验证")

func geetestHandler(host, nonce string, challenge bili.CaptchaChallenge, finish func(verification)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /geetest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		if err := geetestPage.Execute(w, struct {
			GT, Challenge, Nonce string
			Timestamp            int64
		}{challenge.GT, challenge.Challenge, nonce, time.Now().UnixMilli()}); err != nil {
			finish(verification{err: errVerification})
		}
	})
	mux.HandleFunc("POST /result", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var payload struct {
			Status string
			Data   struct {
				Challenge string `json:"geetest_challenge"`
				Validate  string `json:"geetest_validate"`
				Seccode   string `json:"geetest_seccode"`
			}
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		d := payload.Data
		switch {
		case payload.Status == "close":
			finish(verification{err: errDismissed})
		case payload.Status == "success" && d.Challenge != "" && d.Validate != "" && d.Seccode != "":
			finish(verification{result: bili.SMSChallengeResult{Token: challenge.Token, Challenge: d.Challenge, Validate: d.Validate, Seccode: d.Seccode}})
		default:
			finish(verification{err: errVerification})
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.Query().Get("nonce") != nonce {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Called off the UI thread. Only this attempt owns the listener and window.
func (a *App) verifySMS(parent context.Context, challenge bili.CaptchaChallenge) (bili.SMSChallengeResult, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return bili.SMSChallengeResult{}, errVerification
	}
	var secret [16]byte
	rand.Read(secret[:])
	nonce, host := hex.EncodeToString(secret[:]), ln.Addr().String()
	done := make(chan verification, 1)
	var once sync.Once
	finish := func(v verification) { once.Do(func() { done <- v }) }
	srv := &http.Server{Handler: geetestHandler(host, nonce, challenge, finish), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	defer srv.Close()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			finish(verification{err: errVerification})
		}
	}()
	var child *mygo.Window // accessed only on the main thread
	a.post(func() {
		if ctx.Err() != nil {
			return
		}
		child = mygo.NewWindow(mygo.WindowOptions{Title: "安全验证", Width: 380, Height: 460, Parent: a.win, Modal: true, DisableResize: true, URL: "http://" + host + "/geetest?nonce=" + nonce})
		child.OnClosed(func() { child = nil; finish(verification{err: errDismissed}) })
		child.Page().OnDidFailLoad(func(*mygo.LoadError) { finish(verification{err: errVerification}) })
	})
	defer a.post(func() {
		if child != nil {
			child.Destroy()
		}
	})
	select {
	case v := <-done:
		return v.result, v.err
	case <-ctx.Done():
		return bili.SMSChallengeResult{}, errors.New("安全验证已超时，请重试")
	}
}
