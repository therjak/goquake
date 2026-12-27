// SPDX-License-Identifier: GPL-2.0-or-later

package speaker

import "testing"

func TestUninitializedNoPanic(t *testing.T) {
	if context != nil || player != nil {
		t.Skip("speaker already initialized")
	}

	if v := Volume(); v != 0 {
		t.Fatalf("expected Volume() == 0 when uninitialized, got %v", v)
	}
	SetVolume(0.5)
	if err := Suspend(); err != nil {
		t.Fatalf("Suspend() returned unexpected error: %v", err)
	}
	if err := Resume(); err != nil {
		t.Fatalf("Resume() returned unexpected error: %v", err)
	}
	Clear()
	Close()
}
