package app

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var systemTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")

func readCPUTimes() cpuTimes {
	var idle, kernel, user uint64
	ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	var created, exit, k, u windows.Filetime
	if ok == 0 || windows.GetProcessTimes(windows.CurrentProcess(), &created, &exit, &k, &u) != nil {
		return cpuTimes{}
	}
	ticks := func(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
	// Windows includes idle time in kernel time.
	return cpuTimes{kernel + user, idle, ticks(k) + ticks(u)}
}

func downloadsDir() (string, error) { return windows.KnownFolderPath(windows.FOLDERID_Downloads, 0) }
