//go:build !release && !windows

package app

func readCPUTimes() cpuTimes { return cpuTimes{} }
