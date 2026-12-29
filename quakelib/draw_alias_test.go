// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"math"
	"testing"

	"goquake/cvars"
	"goquake/math/vec"
	"goquake/mdl"
)

func TestLerpBlend(t *testing.T) {
	cases := []struct {
		name     string
		elapsed  float64
		duration float64
		want     float64
	}{
		{"midpoint", 0.05, 0.1, 0.5},
		{"clamped low", -0.05, 0.1, 0},
		{"clamped high", 0.2, 0.1, 1},
		{"zero duration zero elapsed", 0, 0, 1},
		{"zero duration positive elapsed", 0.05, 0, 1},
		{"negative duration", 0.05, -0.1, 1},
		{"NaN duration", 0.05, math.NaN(), 1},
		{"NaN elapsed", math.NaN(), 0.1, 1},
		{"Inf over Inf", math.Inf(1), math.Inf(1), 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := lerpBlend(tc.elapsed, tc.duration)
			if math.IsNaN(got) || got != tc.want {
				t.Fatalf("lerpBlend(%v, %v) = %v, want %v", tc.elapsed, tc.duration, got, tc.want)
			}
		})
	}
}

func TestSetupAliasFrameZeroLerpFinishNoNaN(t *testing.T) {
	oldTime := cl.time
	oldLerpModels := cvars.RLerpModels.Value()
	defer func() {
		cl.time = oldTime
		cvars.RLerpModels.SetValue(oldLerpModels)
	}()

	cl.time = 10.0
	cvars.RLerpModels.SetValue(1)

	m := &mdl.Model{
		Frames: []mdl.Frame{
			{FirstPose: 0, NumPoses: 1, Interval: 0.1},
			{FirstPose: 1, NumPoses: 1, Interval: 0.1},
		},
	}
	e := &Entity{
		Frame:        1,
		PreviousPose: 0,
		CurrentPose:  0,
		LerpFinish:   cl.time,
		LerpFlags:    lerpFinish,
	}

	ld := &lerpData{}
	ld.setupAliasFrame(e, m)
	if math.IsNaN(ld.blend) || ld.blend != 1 {
		t.Fatalf("ld.blend = %v, want 1", ld.blend)
	}
}

func TestSetupEntityTransformZeroLerpFinishNoNaN(t *testing.T) {
	oldTime := cl.time
	oldLerpMove := cvars.RLerpMove.Value()
	defer func() {
		cl.time = oldTime
		cvars.RLerpMove.SetValue(oldLerpMove)
	}()

	cl.time = 10.0
	cvars.RLerpMove.SetValue(1)

	e := &Entity{
		Origin:         vec.Vec3{10, 20, 30},
		CurrentOrigin:  vec.Vec3{0, 0, 0},
		PreviousOrigin: vec.Vec3{0, 0, 0},
		LerpFinish:     cl.time,
		LerpFlags:      lerpMoveStep | lerpFinish,
	}

	ld := &lerpData{}
	ld.setupEntityTransform(e)
	for i, c := range ld.origin {
		if math.IsNaN(float64(c)) {
			t.Fatalf("ld.origin[%d] is NaN: %v", i, ld.origin)
		}
	}
	if ld.origin != e.Origin {
		t.Fatalf("ld.origin = %v, want %v", ld.origin, e.Origin)
	}
}

func TestCullAliasUsesLerpedTransform(t *testing.T) {
	// Frustum keeps everything with x >= 0 (normal = (+1, 0, 0), dist = 0, signBits = 0).
	r := &qRenderer{}
	r.frustum[0] = fPlane{
		normal:   vec.Vec3{1, 0, 0},
		dist:     0,
		signBits: 0,
	}

	m := &mdl.Model{
		Radius:    10,
		YawRadius: 10,
	}

	// Lerped origin is inside frustum (x = 5), so it must not be culled.
	if r.cullAlias(&lerpData{origin: vec.Vec3{5, 0, 0}}, m) {
		t.Fatalf("expected lerped origin inside frustum not to be culled")
	}
	// Lerped origin is outside frustum (x = -5), with zero angles (mins/maxs = 0), so it must be culled.
	if !r.cullAlias(&lerpData{origin: vec.Vec3{-5, 0, 0}}, m) {
		t.Fatalf("expected lerped origin outside frustum to be culled")
	}
	// With non-zero yaw, YawRadius = 10 extends x from -5 to +5 (>= 0), so it must not be culled.
	if r.cullAlias(&lerpData{origin: vec.Vec3{-5, 0, 0}, angles: vec.Vec3{0, 45, 0}}, m) {
		t.Fatalf("expected yaw-rotated model overlapping frustum not to be culled")
	}
	// With non-zero pitch/roll, Radius = 10 extends x from -5 to +5 (>= 0), so it must not be culled.
	if r.cullAlias(&lerpData{origin: vec.Vec3{-5, 0, 0}, angles: vec.Vec3{45, 0, 0}}, m) {
		t.Fatalf("expected pitch-rotated model overlapping frustum not to be culled")
	}
}

func TestDrawAliasFrameNilBuffersNoPanic(t *testing.T) {
	m := &mdl.Model{}
	ld := &lerpData{}
	e := &Entity{}
	drawAliasFrame(m, ld, nil, nil, e, 1, nil, nil, false, 0, 0)
}
