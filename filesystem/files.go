// SPDX-License-Identifier: GPL-2.0-or-later

package filesystem

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"goquake/pack"
)

var (
	baseDir     string
	gameDir     string
	searchPaths []searchPath
	mutex       sync.RWMutex
)

type File interface {
	io.ReadSeekCloser
	io.ReaderAt
}

type searchPath interface {
	Open(name string) (File, error)
	Stat(name string) (os.FileInfo, error)
	Close() error
	String() string
}

type osFS string

func (root osFS) String() string {
	return string(root)
}

func (root osFS) Close() error {
	return nil
}

func (root osFS) resolve(name string) string {
	// Clean the path so that it cannot possibly begin with ../.
	return filepath.Join(string(root), cleanPath(name))
}

func (root osFS) Open(name string) (File, error) {
	f, err := os.Open(root.resolve(name))
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if fi.IsDir() {
		f.Close()
		return nil, fmt.Errorf("open %s: is a directory", name)
	}
	return f, nil
}

func (root osFS) Stat(name string) (os.FileInfo, error) {
	return os.Stat(root.resolve(name))
}

type packFileSystem struct {
	p *pack.Pack
}

type closer struct {
	*io.SectionReader
}

func (*closer) Close() error {
	return nil
}

type fileInfo struct {
	name string // base name of the file
	size int64  // length in bytes for regular files; system-dependent for others
}

func (f *fileInfo) Name() string {
	return f.name
}
func (f *fileInfo) Size() int64 {
	return f.size
}
func (f *fileInfo) Mode() fs.FileMode {
	return 0444
}
func (f *fileInfo) ModTime() time.Time {
	return time.Time{}
}
func (f *fileInfo) IsDir() bool {
	return false
}
func (f *fileInfo) Sys() any {
	return nil
}

func (p packFileSystem) Open(name string) (File, error) {
	// inside a pack file there is no 'root'. all files are relative to '.'
	name = strings.TrimPrefix(name, "/")
	f, err := p.p.Open(name)
	if err != nil {
		return nil, err
	}
	return &closer{f}, nil
}

func (p packFileSystem) Stat(name string) (os.FileInfo, error) {
	name = strings.TrimPrefix(name, "/")
	f, err := p.p.Open(name)
	if err != nil {
		return nil, err
	}
	return &fileInfo{
		name: path.Base(name),
		size: f.Size(),
	}, nil
}

func (p packFileSystem) Close() error {
	return p.p.Close()
}

func (p packFileSystem) String() string {
	return p.p.String()
}

func GameDir() string {
	mutex.RLock()
	defer mutex.RUnlock()
	return gameDir
}

func BaseDir() string {
	mutex.RLock()
	defer mutex.RUnlock()
	return baseDir
}

func SearchPaths() []string {
	mutex.RLock()
	defer mutex.RUnlock()
	res := make([]string, len(searchPaths))
	for i, sp := range searchPaths {
		res[i] = sp.String()
	}
	return res
}

func closePaths(paths []searchPath) {
	for _, sp := range paths {
		sp.Close()
	}
}

func UseBaseDir(dir string) {
	mutex.Lock()
	defer mutex.Unlock()
	closePaths(searchPaths)
	baseDir = dir
	root := filepath.Join(baseDir, "id1")
	gameDir = root
	paths := addDir(nil, root)
	slices.Reverse(paths)
	searchPaths = paths
}

func UseGameDir(dir string) error {
	if dir == "" || dir == "." || dir == ".." || strings.ContainsAny(dir, "/\\:") {
		return fmt.Errorf("invalid game directory %q", dir)
	}
	mutex.Lock()
	defer mutex.Unlock()
	closePaths(searchPaths)
	root := filepath.Join(baseDir, "id1")
	paths := addDir(nil, root)
	gameDir = filepath.Join(baseDir, dir)
	if gameDir != root {
		paths = addDir(paths, gameDir)
	}
	slices.Reverse(paths)
	searchPaths = paths
	return nil
}

func addDir(paths []searchPath, dir string) []searchPath {
	// Appended from lowest to highest priority (reversed by caller):
	// 1) OS directory
	// 2) pak[i].pak files in ascending order (so higher numbers take precedence)
	// 3) quakespasm.pak (highest priority)
	paths = append(paths, osFS(dir))
	for i := 0; ; i++ {
		pfn := fmt.Sprintf("pak%d.pak", i)
		pfp := filepath.Join(dir, pfn)
		p, err := pack.NewPackReader(pfp)
		if err != nil {
			break
		}
		paths = append(paths, packFileSystem{p})
	}
	qsm := filepath.Join(dir, "quakespasm.pak")
	qsmp, err := pack.NewPackReader(qsm)
	if err == nil {
		paths = append(paths, packFileSystem{qsmp})
	}
	return paths
}

func cleanPath(name string) string {
	return path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
}

func Stat(name string) (os.FileInfo, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	clean := cleanPath(name)
	var err error
	for _, sp := range searchPaths {
		fi, err1 := sp.Stat(clean)
		if err1 == nil {
			return fi, nil
		}
		if err == nil || os.IsNotExist(err) {
			err = err1
		}
	}
	if err == nil {
		err = &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	return nil, err
}

func Open(name string) (File, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	clean := cleanPath(name)
	var err error
	for _, sp := range searchPaths {
		f, err1 := sp.Open(clean)
		if err1 == nil {
			return f, nil
		}
		if err == nil || os.IsNotExist(err) {
			err = err1
		}
	}
	if err == nil {
		err = &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	return nil, err
}

func ReadFile(name string) ([]byte, error) {
	file, err := Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func isSep(c uint8) bool {
	return c == '/' || c == '\\'
}

func Ext(path string) string {
	for i := len(path) - 1; i >= 0 && !isSep(path[i]); i-- {
		if path[i] == '.' {
			return path[i:]
		}
	}
	return ""
}

func StripExt(path string) string {
	for i := len(path) - 1; i >= 0 && !isSep(path[i]); i-- {
		if path[i] == '.' {
			return path[:i]
		}
	}
	return path
}
