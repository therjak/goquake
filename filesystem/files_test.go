// SPDX-License-Identifier: GPL-2.0-or-later

package filesystem

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"goquake/pack"
)

func TestPackFileSystem(t *testing.T) {
	p, err := pack.NewPackReader("testdir/pak0.pak")
	if err != nil {
		t.Fatalf("Could not open pak: %v", err)
	}
	pfs := packFileSystem{p}
	defer pfs.Close()
	f, err := pfs.Open("doc1.txt")
	if err != nil {
		t.Fatalf("Could not open doc1: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("Could not read file: %v", err)
	}
	if string(b) != "this is the first doc\r\n" {
		t.Errorf("contents: %v", string(b))
	}
}

func TestFilesystemOrder(t *testing.T) {
	UseBaseDir("")
	if err := UseGameDir("testdir"); err != nil {
		t.Fatalf("UseGameDir(testdir): %v", err)
	}
	f, err := Open("doc1.txt")
	if err != nil {
		t.Fatalf("No file doc1: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("Could not read file: %v", err)
	}
	if string(b) != "this is the first doc 2. version\r\n" {
		t.Errorf("contents: %v", b)
	}
}

func TestFilesystemPak(t *testing.T) {
	UseBaseDir("")
	if err := UseGameDir("testdir"); err != nil {
		t.Fatalf("UseGameDir(testdir): %v", err)
	}
	f, err := Open("doc2.txt")
	if err != nil {
		t.Fatalf("No file doc2: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("Could not read file: %v", err)
	}
	if string(b) != "this is the second doc 2. version" {
		t.Errorf("contents: %v", string(b))
	}
}

func TestFilesystemOs(t *testing.T) {
	UseBaseDir("")
	if err := UseGameDir("testdir"); err != nil {
		t.Fatalf("UseGameDir(testdir): %v", err)
	}
	f, err := Open("doc5.txt")
	if err != nil {
		t.Fatalf("No file doc5: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("Could not read file: %v", err)
	}
	if string(b) != "good file5\n" {
		t.Errorf("contents: %v", b)
	}
}

func TestSearchPathsAndGameDir(t *testing.T) {
	tmp := t.TempDir()
	id1 := filepath.Join(tmp, "id1")
	mod := filepath.Join(tmp, "mod")
	if err := os.MkdirAll(filepath.Join(id1, "maps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(id1, "a.txt"), []byte("from id1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "a.txt"), []byte("from mod"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "outside.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	UseBaseDir(tmp)
	if got, want := SearchPaths(), []string{id1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchPaths after UseBaseDir: got %v, want %v", got, want)
	}
	b, err := ReadFile("a.txt")
	if err != nil || string(b) != "from id1" {
		t.Fatalf("ReadFile(a.txt) = %q, %v; want %q, nil", b, err, "from id1")
	}

	// UseGameDir("id1") should not duplicate id1.
	if err := UseGameDir("id1"); err != nil {
		t.Fatalf("UseGameDir(id1): %v", err)
	}
	if got, want := SearchPaths(), []string{id1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchPaths after UseGameDir(id1): got %v, want %v", got, want)
	}

	// UseGameDir("mod") should prioritize mod over id1.
	if err := UseGameDir("mod"); err != nil {
		t.Fatalf("UseGameDir(mod): %v", err)
	}
	if got, want := SearchPaths(), []string{mod, id1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchPaths after UseGameDir(mod): got %v, want %v", got, want)
	}

	// Invalid game directories must be rejected without modifying state.
	for _, invalid := range []string{"", ".", "..", "../outside", "..\\outside", "/etc", "a/b", "a\\b", "C:mod"} {
		if err := UseGameDir(invalid); err == nil {
			t.Errorf("UseGameDir(%q) succeeded, want error", invalid)
		}
	}
	if got, want := GameDir(), mod; got != want {
		t.Fatalf("GameDir after invalid UseGameDir: got %q, want %q", got, want)
	}
	if got, want := SearchPaths(), []string{mod, id1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchPaths after invalid UseGameDir: got %v, want %v", got, want)
	}
	b, err = ReadFile("a.txt")
	if err != nil || string(b) != "from mod" {
		t.Fatalf("ReadFile(a.txt) = %q, %v; want %q, nil", b, err, "from mod")
	}

	// Stat should work and return base name.
	fi, err := Stat("a.txt")
	if err != nil {
		t.Fatalf("Stat(a.txt) failed: %v", err)
	}
	if fi.Name() != "a.txt" || fi.Size() != int64(len("from mod")) {
		t.Errorf("Stat(a.txt) = (%q, %d), want (%q, %d)", fi.Name(), fi.Size(), "a.txt", len("from mod"))
	}

	// Opening a directory should fail.
	if _, err := Open("maps"); err == nil {
		t.Errorf("Open(maps) succeeded, want error for directory")
	}

	// Path traversal must not escape root (both slash and backslash).
	if _, err := Open("../outside.txt"); !os.IsNotExist(err) {
		t.Errorf("Open(../outside.txt) = %v, want not exist", err)
	}
	if _, err := Open("..\\outside.txt"); !os.IsNotExist(err) {
		t.Errorf("Open(..\\outside.txt) = %v, want not exist", err)
	}

	// Backslash path separators should be normalized on all platforms.
	if err := os.WriteFile(filepath.Join(id1, "maps", "e1m1.bsp"), []byte("mapdata"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err = ReadFile("maps\\e1m1.bsp")
	if err != nil || string(b) != "mapdata" {
		t.Fatalf("ReadFile(maps\\e1m1.bsp) = %q, %v; want %q, nil", b, err, "mapdata")
	}
	if _, err := Stat("maps\\e1m1.bsp"); err != nil {
		t.Errorf("Stat(maps\\e1m1.bsp) failed: %v", err)
	}

	// Missing file returns ErrNotExist.
	if _, err := Stat("does-not-exist.txt"); !os.IsNotExist(err) {
		t.Errorf("Stat(missing) = %v, want not exist", err)
	}
}

func TestExt(t *testing.T) {
	for _, tt := range []struct {
		in  string
		out string
	}{
		{"blub", ""},
		{"blub.txt", ".txt"},
		{"blah.c/blub", ""},
		{"blah.c/blub.h", ".h"},
		{"blah.c\\blub", ""},
		{"blah.c\\blub.h", ".h"},
	} {
		t.Run(tt.in, func(t *testing.T) {
			s := Ext(tt.in)
			if s != tt.out {
				t.Errorf("got %q, want %q", s, tt.out)
			}
		})
	}
}

func TestStripExt(t *testing.T) {
	for _, tt := range []struct {
		in  string
		out string
	}{
		{"blub", "blub"},
		{"blub.txt", "blub"},
		{"blah.c/blub", "blah.c/blub"},
		{"blah.c/blub.h", "blah.c/blub"},
		{"blah.c\\blub", "blah.c\\blub"},
		{"blah.c\\blub.h", "blah.c\\blub"},
	} {
		t.Run(tt.in, func(t *testing.T) {
			s := StripExt(tt.in)
			if s != tt.out {
				t.Errorf("got %q, want %q", s, tt.out)
			}
		})
	}

}
