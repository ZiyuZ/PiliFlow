//go:build !release

package version

import "os"

const Development = true

// Read once before the UI starts. Restarting the same executable keeps its ID.
var localVersion = func() string {
	if path, err := os.Executable(); err == nil {
		if file, err := os.Stat(path); err == nil {
			return file.ModTime().Local().Format("dev-20060102.150405")
		}
	}
	return "dev"
}()

func buildVersion() string { return localVersion }
