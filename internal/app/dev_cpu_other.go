//go:build !windows

package app

import "github.com/egoist/mygo"

func readCPUTimes() cpuTimes { return cpuTimes{} }

func downloadsDir() (string, error) { return mygo.App.Path(mygo.PathDownloads) }
