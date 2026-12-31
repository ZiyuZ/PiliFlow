//go:build release

package version

import "github.com/egoist/mygo"

const Development = false

func buildVersion() string {
	if v := Normalize(Override); v != "" {
		return v
	}
	if v := Normalize(mygo.App.Version()); v != "" {
		return v
	}
	return "0.0.0"
}
