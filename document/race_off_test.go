//go:build !race

package document

import (
	"runtime"
	"time"
)

// raceSlowdown scales wall-clock bounds in tests for the race detector.
const raceSlowdown = 1

// timingSlowdown scales wall-clock bounds for the race detector and WASM runtimes.
func timingSlowdown() time.Duration {
	if runtime.GOARCH == "wasm" {
		return 4
	}
	return 1
}
