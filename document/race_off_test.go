//go:build !race

package document

// raceSlowdown scales wall-clock bounds in tests for the race detector.
const raceSlowdown = 1
