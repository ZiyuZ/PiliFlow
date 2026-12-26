//go:build windows

package installer

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"
)

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// ProxyFunc returns the proxy URL for req. Explicit environment proxy
// settings (HTTP_PROXY/HTTPS_PROXY/NO_PROXY) take precedence over the Windows
// per-user Internet Settings registry values.
func ProxyFunc(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if proxy, err := http.ProxyFromEnvironment(req); proxy != nil || err != nil {
		return proxy, err
	}
	if strings.EqualFold(req.URL.Hostname(), "localhost") || net.ParseIP(req.URL.Hostname()).IsLoopback() {
		return nil, nil
	}
	server, override := systemProxy.get(time.Now(), readSystemProxy)
	return parseWindowsProxy(req.URL, server, override)
}

var systemProxy proxyCache

type proxyCache struct {
	mu               sync.Mutex
	until            time.Time
	server, override string
}

func (p *proxyCache) get(now time.Time, read func() (string, string)) (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !now.Before(p.until) {
		p.server, p.override = read()
		p.until = now.Add(5 * time.Second)
	}
	return p.server, p.override
}
func readSystemProxy() (string, string) {
	key, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer key.Close()

	enable, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enable != 1 {
		return "", ""
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return "", ""
	}
	override, _, _ := key.GetStringValue("ProxyOverride")
	return server, override
}
