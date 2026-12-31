//go:build !windows

package app

import (
	"context"
	"sync/atomic"

	"github.com/egoist/mygo"
)

func monitorGPU(context.Context, *atomic.Pointer[gpuUsage]) {}

func readCPUTimes() cpuTimes { return cpuTimes{} }

func downloadsDir() (string, error) { return mygo.App.Path(mygo.PathDownloads) }
