//go:build race

package document

import "time"

// raceSlowdown scales wall-clock bounds in tests for the race detector, which
// slows allocation-heavy layout by an order of magnitude.
const raceSlowdown = 10

func timingSlowdown() time.Duration { return raceSlowdown }
