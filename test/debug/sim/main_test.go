package sim_test

import (
	"flag"
	"os"
	"runtime"
	"strconv"
	"testing"
)

const (
	// parallelFlag is the flag of go test for how many tests run at once.
	parallelFlag = "test.parallel"
	// serversPerCPU is how many tests run at once for each CPU. A test's server mostly waits for its next
	// tick or its players, so one a CPU, as go test has it, leaves the machine idle.
	serversPerCPU = 2
)

// TestMain runs the tests, more of them at once than go test does unless its -parallel says how many.
func TestMain(m *testing.M) {
	flag.Parse()
	told := false
	flag.Visit(func(f *flag.Flag) { told = told || f.Name == parallelFlag })
	if !told {
		if err := flag.Set(parallelFlag, strconv.Itoa(serversPerCPU*runtime.GOMAXPROCS(0))); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
