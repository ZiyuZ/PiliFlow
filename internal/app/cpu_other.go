//go:build !windows

package app

func readCPUTimes() cpuTimes { return cpuTimes{} }
