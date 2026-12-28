// SPDX-License-Identifier: GPL-2.0-or-later

package net

import (
	"math"
	"testing"

	"goquake/protocol"
)

func TestReadString(t *testing.T) {
	tests := []struct {
		reader     *QReader
		shouldFail bool
		result     string
	}{
		{
			NewQReader([]byte{'h', 'e', 'l', 'l', 'o', 0, 's', 't', 'u', 'f', 'f'}),
			false,
			string([]byte{'h', 'e', 'l', 'l', 'o'}),
		},
		{
			NewQReader([]byte{'h', 'e', 'l', 'l', 'o'}),
			true,
			"",
		},
	}
	for i, tc := range tests {
		s, err := tc.reader.ReadString()
		if err != nil {
			if !tc.shouldFail {
				t.Errorf("Testcase %d should not return error: %v", i, err)
			} else {
				continue
			}
		}
		if tc.shouldFail {
			t.Errorf("Testcase %d should return error", i)
			continue
		}
		if s != tc.result {
			t.Errorf("Testcase %d. got: %v, want %v", i, s, tc.result)
		}
	}
}

func TestCoord24RoundTrip(t *testing.T) {
	values := []float32{
		0,
		1,
		-1,
		-2,
		1.5,
		-1.5,
		-1.25,
		1.999,
		-0.001,
		1234.567,
		-1234.567,
		32767.0,
		32767.999,
		-32767.5,
		-32768.0,
	}
	const maxErr = 0.5/255.0 + 1e-4

	for _, want := range values {
		var msg Message
		msg.WriteCoord(want, protocol.PRFL_24BITCOORD)
		if msg.Len() != 3 {
			t.Fatalf("WriteCoord(%v, 24bit) len = %d, want 3", want, msg.Len())
		}
		r := NewQReader(msg.Bytes())
		got, err := r.ReadCoord(protocol.COORD24BIT)
		if err != nil {
			t.Fatalf("ReadCoord(%v) failed: %v", want, err)
		}
		if diff := math.Abs(float64(got - want)); diff > maxErr {
			t.Errorf("24bit coord round-trip(%v) = %v (diff %v > %v)", want, got, diff, maxErr)
		}
	}
}
