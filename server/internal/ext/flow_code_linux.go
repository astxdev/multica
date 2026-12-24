//go:build linux && !race

package ext

import (
	"os"
	"syscall"
)

// limitSandbox makes the kernel enforce what the watchdog cannot: a single huge
// allocation. Not under the race detector, whose shadow memory counts as data.
func limitSandbox() {
	const data = 1 << 30
	_ = syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: data, Max: data})
	// If the machine runs out of memory anyway, the sandbox is killed first.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0o644)
}
