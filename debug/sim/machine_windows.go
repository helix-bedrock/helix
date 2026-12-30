package sim

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	// kernel32 is the Windows library the two calls below are in.
	kernel32 = "kernel32.dll"
	// getSystemTimes and getProcessMemoryInfo are the calls for the computer's times and a
	// process's memory.
	getSystemTimes       = "GetSystemTimes"
	getProcessMemoryInfo = "K32GetProcessMemoryInfo"
)

// processRead is what a process handle must allow: reading its times and memory.
const processRead = 0x1000 | 0x0010 // PROCESS_QUERY_LIMITED_INFORMATION | PROCESS_VM_READ

// memoryCounters is Windows' PROCESS_MEMORY_COUNTERS.
type memoryCounters struct {
	size, faults                                                        uint32
	peak, workingSet, peakPaged, paged, peakPool, pool, pageFile, peakP uintptr
}

// fileTime is a duration given as a FILETIME, 100 ns a unit.
func fileTime(t syscall.Filetime) time.Duration {
	return time.Duration(int64(t.HighDateTime)<<32|int64(t.LowDateTime)) * 100
}

// machineBusy is the CPU time every program of the computer has used, all cores together.
func machineBusy() (time.Duration, error) {
	var idle, kernel, user syscall.Filetime
	ok, _, err := syscall.NewLazyDLL(kernel32).NewProc(getSystemTimes).Call(
		uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))) //nolint:gosec // the call's own form
	if ok == 0 {
		return 0, fmt.Errorf("sim: machine times: %w", err)
	}
	// The kernel's time includes the idle time.
	return fileTime(kernel) + fileTime(user) - fileTime(idle), nil
}

// processUse is the CPU time and memory a process has used.
func processUse(pid int) (cpu time.Duration, memory uint64, err error) {
	h, err := syscall.OpenProcess(processRead, false, uint32(pid))
	if err != nil {
		return 0, 0, fmt.Errorf("sim: process %d: %w", pid, err)
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var made, ended, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &made, &ended, &kernel, &user); err != nil {
		return 0, 0, fmt.Errorf("sim: process %d: %w", pid, err)
	}
	m := memoryCounters{}
	m.size = uint32(unsafe.Sizeof(m))
	ok, _, err := syscall.NewLazyDLL(kernel32).NewProc(getProcessMemoryInfo).Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.size)) //nolint:gosec // the call's own form
	if ok == 0 {
		return 0, 0, fmt.Errorf("sim: process %d memory: %w", pid, err)
	}
	return fileTime(kernel) + fileTime(user), uint64(m.workingSet), nil
}
