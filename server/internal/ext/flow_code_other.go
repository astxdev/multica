//go:build !linux || race

package ext

// limitSandbox has no kernel limit to set here; the watchdog and the timeout
// still apply.
func limitSandbox() {}
