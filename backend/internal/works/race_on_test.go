//go:build race

package works_test

// raceEnabled skips timing tests, which mean nothing under the race detector.
const raceEnabled = true
