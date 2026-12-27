// SPDX-License-Identifier: GPL-2.0-or-later

package gametime

import (
	"testing"
	"time"
)

func TestGameTimeSyncPreventsInitialClamp(t *testing.T) {
	var gt GameTime
	// Simulate elapsed wall time while idle before syncing.
	gt.oldTime = time.Since(startTime).Seconds() - 1.0

	gt.Sync()
	time.Sleep(10 * time.Millisecond)
	gt.Tick()

	if got := gt.FrameTime(); got >= 0.1 {
		t.Fatalf("FrameTime() after Sync + 10ms = %v, want < 0.1", got)
	}
	if got := gt.FrameTime(); got < 0.005 {
		t.Fatalf("FrameTime() after Sync + 10ms = %v, want >= 0.005", got)
	}
}

func TestGameTimeResetSetsFrameTimeAndSyncs(t *testing.T) {
	var gt GameTime
	gt.oldTime = -10.0

	gt.Reset()
	if got := gt.FrameTime(); got != 0.1 {
		t.Fatalf("FrameTime() after Reset = %v, want 0.1", got)
	}

	time.Sleep(10 * time.Millisecond)
	gt.Tick()

	if got := gt.FrameTime(); got >= 0.1 {
		t.Fatalf("FrameTime() after Reset + 10ms = %v, want < 0.1", got)
	}
}
