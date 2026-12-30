// SPDX-License-Identifier: GPL-2.0-or-later

package pack

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	pakFile = "pak1.pak"
)

func TestPak(t *testing.T) {
	p, err := NewPackReader(pakFile)
	if err != nil {
		t.Fatalf("could not open %s: %v", pakFile, err)
	}
	defer p.Close()
	if p.String() != pakFile {
		t.Errorf("pack String error: want %v got %v", pakFile, p.String())
	}
	f1, err := p.Open("doc1.txt")
	if err != nil {
		t.Error("Got no file 'doc1.txt")
	}
	b1, err := io.ReadAll(f1)
	if err != nil {
		t.Fatalf("Could not read f1: %v", err)
	}
	if string(b1) != "this is the first doc 2. version\r\n" {
		t.Errorf("f1 contents is '%v'", b1)
	}
	_, err = p.Open("doc4.txt")
	if err != nil {
		t.Error("Got no file 'doc4.txt")
	}
	f5, err := p.Open("testdir/doc4.txt")
	if err != nil {
		t.Error("Got no file 'testdir/doc4.txt")
	}
	b5, err := io.ReadAll(f5)
	if err != nil {
		t.Fatalf("Could not read f5: %v", err)
	}
	if string(b5) != `this is the fourth doc 2. version` {
		t.Errorf("f5 contents is '%v'", string(b5))
	}

	// Case-insensitive and backslash lookups
	for _, name := range []string{"DOC1.TXT", "Doc1.Txt", "TESTDIR/DOC4.TXT", "testdir\\doc4.txt"} {
		f, err := p.Open(name)
		if err != nil {
			t.Errorf("Open(%q) failed: %v", name, err)
			continue
		}
		if _, err := io.ReadAll(f); err != nil {
			t.Errorf("ReadAll(%q) failed: %v", name, err)
		}
	}
}

func writeTestPak(t *testing.T, h header, entries []entry, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, h); err != nil {
		t.Fatal(err)
	}
	buf.Write(data)
	for _, e := range entries {
		if err := binary.Write(&buf, binary.LittleEndian, e); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "test.pak")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPakValidation(t *testing.T) {
	t.Run("full 56-byte name without NUL", func(t *testing.T) {
		var e entry
		fullName := strings.Repeat("a", 56)
		copy(e.Name[:], fullName)
		e.Offset = 12
		e.Size = 4
		h := header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 16, Size: 64}
		path := writeTestPak(t, h, []entry{e}, []byte("test"))

		p, err := NewPackReader(path)
		if err != nil {
			t.Fatalf("NewPackReader failed: %v", err)
		}
		defer p.Close()
		r, err := p.Open(fullName)
		if err != nil {
			t.Fatalf("Open(%q) failed: %v", fullName, err)
		}
		b, err := io.ReadAll(r)
		if err != nil || string(b) != "test" {
			t.Fatalf("ReadAll = %q, %v; want %q, nil", b, err, "test")
		}
	})

	t.Run("backslash entry name", func(t *testing.T) {
		var e entry
		copy(e.Name[:], "maps\\e1m1.bsp")
		e.Offset = 12
		e.Size = 4
		h := header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 16, Size: 64}
		path := writeTestPak(t, h, []entry{e}, []byte("test"))

		p, err := NewPackReader(path)
		if err != nil {
			t.Fatalf("NewPackReader failed: %v", err)
		}
		defer p.Close()
		for _, lookup := range []string{"maps/e1m1.bsp", "maps\\e1m1.bsp", "MAPS\\E1M1.BSP"} {
			r, err := p.Open(lookup)
			if err != nil {
				t.Fatalf("Open(%q) failed: %v", lookup, err)
			}
			b, err := io.ReadAll(r)
			if err != nil || string(b) != "test" {
				t.Fatalf("ReadAll(%q) = %q, %v; want %q, nil", lookup, b, err, "test")
			}
		}
	})

	for _, tc := range []struct {
		name    string
		h       header
		entries []entry
		data    []byte
	}{
		{
			name: "negative directory size",
			h:    header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 12, Size: -64},
		},
		{
			name: "unaligned directory size",
			h:    header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 12, Size: 10},
			data: make([]byte, 10),
		},
		{
			name: "directory out of bounds",
			h:    header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 12, Size: 6400},
		},
		{
			name: "negative entry offset",
			h:    header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 12, Size: 64},
			entries: []entry{
				{Name: [56]byte{'a'}, Offset: -1, Size: 4},
			},
		},
		{
			name: "entry out of bounds",
			h:    header{ID: [4]byte{'P', 'A', 'C', 'K'}, Offset: 12, Size: 64},
			entries: []entry{
				{Name: [56]byte{'a'}, Offset: 12, Size: 1000},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTestPak(t, tc.h, tc.entries, tc.data)
			p, err := NewPackReader(path)
			if err == nil {
				p.Close()
				t.Fatalf("NewPackReader succeeded for %s, want error", tc.name)
			}
		})
	}
}
