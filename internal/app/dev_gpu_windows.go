package app

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pdh           = windows.NewLazySystemDLL("pdh.dll")
	openQuery     = pdh.NewProc("PdhOpenQueryW")
	closeQuery    = pdh.NewProc("PdhCloseQuery")
	addCounter    = pdh.NewProc("PdhAddEnglishCounterW")
	collectQuery  = pdh.NewProc("PdhCollectQueryData")
	counterValues = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

// PDH_FMT_COUNTERVALUE_ITEM_W. The value union is aligned to eight bytes.
type counterItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

type gpuCounter struct {
	handle uintptr
	buf    []uint64
}

func (c *gpuCounter) add(query uintptr, path string) {
	name, _ := windows.UTF16PtrFromString(path)
	var h uintptr
	if code, _, _ := addCounter.Call(query, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&h))); code == 0 {
		c.handle = h
	}
}

func (c *gpuCounter) each(visit func(string, float64)) {
	if c.handle == 0 {
		return
	}
	const fmtDouble = 0x200
	const moreData = 0x800007d2
	for range 3 {
		size, count := uint32(len(c.buf)*8), uint32(0)
		code, _, _ := counterValues.Call(c.handle, fmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(unsafe.SliceData(c.buf))))
		if uint32(code) == moreData {
			c.buf = make([]uint64, size/8+128)
			continue
		}
		if code != 0 || count == 0 {
			return
		}
		rows := unsafe.Slice((*counterItem)(unsafe.Pointer(&c.buf[0])), count)
		for _, row := range rows {
			if row.status <= 1 && row.name != nil && row.value >= 0 {
				visit(windows.UTF16PtrToString(row.name), row.value)
			}
		}
		runtime.KeepAlive(c.buf)
		return
	}
}

// One wildcard query covers all adapters and processes. Sum each physical
// engine across processes before taking the busiest engine on the player's
// adapter. Never export instance names or process IDs.
func monitorGPU(ctx context.Context, latest *atomic.Pointer[gpuUsage]) {
	if addCounter.Find() != nil {
		return
	}
	var q uintptr
	if code, _, _ := openQuery.Call(0, 0, uintptr(unsafe.Pointer(&q))); code != 0 {
		return
	}
	defer closeQuery.Call(q)
	var engines, memory gpuCounter
	engines.add(q, `\GPU Engine(*)\Utilization Percentage`)
	memory.add(q, `\GPU Adapter Memory(*)\Dedicated Usage`)
	if engines.handle == 0 && memory.handle == 0 {
		return
	}
	collectQuery.Call(q)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	pid := "pid_" + strconv.Itoa(os.Getpid())
	adapter := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if code, _, _ := collectQuery.Call(q); code != 0 {
			continue
		}
		usage := gpuUsage{at: time.Now()}
		totals := make(map[string]float64)
		best := -1.0
		engines.each(func(name string, value float64) {
			proc, engine, ok := strings.Cut(name, "_luid_")
			if !ok {
				return
			}
			totals[engine] += value
			if proc == pid && value > best {
				best = value
				if value > 0 || adapter == "" {
					adapter, _, _ = strings.Cut(engine, "_eng_")
				}
			}
		})
		var peak, decode float64
		var valid, decoder bool
		for engine, v := range totals {
			if adapter != "" && !strings.HasPrefix(engine, adapter+"_eng_") {
				continue
			}
			valid = true
			peak = max(peak, v)
			if strings.Contains(strings.ToLower(engine), "engtype_videodecode") {
				decoder = true
				decode = max(decode, v)
			}
		}
		if valid {
			usage.busy = decimal(min(100, peak), 1)
		}
		if best >= 0 {
			usage.app = decimal(min(100, best), 1)
		}
		if decoder {
			usage.decode = decimal(min(100, decode), 1)
		}
		var dedicated float64
		memory.each(func(name string, value float64) {
			if adapter == "" || name == "luid_"+adapter {
				dedicated = max(dedicated, value)
				usage.memory = decimal(dedicated/(1024*1024), 1)
			}
		})
		latest.Store(&usage)
	}
}
