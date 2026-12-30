//go:build !windows

package sim

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// clockTick is the unit of the times in /proc.
	clockTick = 10 * time.Millisecond
	// The fields of /proc/<pid>/stat after the program's name, and of the first line of /proc/stat.
	statUser, statSystem     = 11, 12
	busyFields, busyIdle     = 8, 4
	busyWaiting, statmMemory = 5, 1
)

// machineBusy is the CPU time every program of the computer has used, all cores together.
func machineBusy() (time.Duration, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, fmt.Errorf("sim: machine times: %w", err)
	}
	line, _, _ := strings.Cut(string(data), "\n")
	var ticks int64
	for i, f := range strings.Fields(line) {
		if n, err := strconv.ParseInt(f, 10, 64); err == nil && i <= busyFields && i != busyIdle && i != busyWaiting {
			ticks += n
		}
	}
	return time.Duration(ticks) * clockTick, nil
}

// processUse is the CPU time and memory a process has used.
func processUse(pid int) (cpu time.Duration, memory uint64, err error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, fmt.Errorf("sim: process %d: %w", pid, err)
	}
	statm, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
	if err != nil {
		return 0, 0, fmt.Errorf("sim: process %d: %w", pid, err)
	}
	// The name is in brackets and may hold spaces.
	_, rest, _ := strings.Cut(string(stat), ") ")
	f, m := strings.Fields(rest), strings.Fields(string(statm))
	if len(f) <= statSystem || len(m) <= statmMemory {
		return 0, 0, fmt.Errorf("sim: process %d: short stat", pid)
	}
	user, err := strconv.ParseInt(f[statUser], 10, 64)
	if err != nil {
		return 0, 0, err
	}
	system, err := strconv.ParseInt(f[statSystem], 10, 64)
	if err != nil {
		return 0, 0, err
	}
	pages, err := strconv.ParseUint(m[statmMemory], 10, 64)
	return time.Duration(user+system) * clockTick, pages * uint64(os.Getpagesize()), err
}
