//go:build race

package document

// raceSlowdown scales wall-clock bounds in tests for the race detector, which
// slows allocation-heavy layout by an order of magnitude.
const raceSlowdown = 10
