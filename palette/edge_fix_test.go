// SPDX-License-Identifier: GPL-2.0-or-later
package palette

import "testing"

func TestAlphaEdgeFixClampDoesNotWrap(t *testing.T) {
	// 3x1 image: [opaque red, transparent, transparent]
	d := []byte{
		200, 10, 20, 255,
		0, 0, 0, 0,
		0, 0, 0, 0,
	}
	AlphaEdgeFixClamp(3, 1, d)

	// Adjacent transparent pixel (x=1) should inherit red RGB while staying alpha=0.
	if d[4] != 200 || d[5] != 10 || d[6] != 20 || d[7] != 0 {
		t.Errorf("pixel 1 = %v, want [200 10 20 0]", d[4:8])
	}
	// Far edge transparent pixel (x=2) must NOT wrap around to x=0.
	if d[8] != 0 || d[9] != 0 || d[10] != 0 || d[11] != 0 {
		t.Errorf("pixel 2 = %v, want [0 0 0 0]", d[8:12])
	}
}

func TestAlphaEdgeFixClampAveragesNeighbors(t *testing.T) {
	// 3x1 image: [opaque (100,0,0), transparent, opaque (200,100,50)]
	d := []byte{
		100, 0, 0, 255,
		0, 0, 0, 0,
		200, 100, 50, 255,
	}
	AlphaEdgeFixClamp(3, 1, d)

	if d[4] != 150 || d[5] != 50 || d[6] != 25 || d[7] != 0 {
		t.Errorf("pixel 1 = %v, want [150 50 25 0]", d[4:8])
	}
}
