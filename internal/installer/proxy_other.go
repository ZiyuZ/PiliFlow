//go:build !windows

package installer

import (
	"net/http"
	"net/url"
)

// ProxyFunc returns the proxy URL from the process environment on non-Windows
// platforms.
func ProxyFunc(req *http.Request) (*url.URL, error) {
	return http.ProxyFromEnvironment(req)
}
