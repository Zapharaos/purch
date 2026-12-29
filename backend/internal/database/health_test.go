package database

import (
	"sync/atomic"
	"testing"
	"time"
)

// Once recovered, a target must be left alone: recovering again closes the connections in use.
func TestRecoveryStopsOnceHealthy(t *testing.T) {
	var up atomic.Bool
	var recoveries atomic.Int32
	stop := StartHealthMonitoring("test", time.Millisecond, up.Load, func() {
		recoveries.Add(1)
		up.Store(true)
	})
	time.Sleep(100 * time.Millisecond)
	stop()
	if n := recoveries.Load(); n != 1 {
		t.Errorf("%d recoveries, want 1", n)
	}
}
