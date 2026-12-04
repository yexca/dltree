//go:build !unix

package mega

// processGone is unused outside Unix: the tests that call it need the fake
// shell scripts and skip there.
func processGone(pid int) bool { return true }
