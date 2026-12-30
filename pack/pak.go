// SPDX-License-Identifier: GPL-2.0-or-later

package pack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

type header struct {
	ID     [4]byte
	Offset int32
	Size   int32
}

type entry struct {
	Name   [56]byte
	Offset int32
	Size   int32
}

type Pack struct {
	f     *os.File
	files map[string]*qfile
	name  string
}

type qfile struct {
	offset int64
	size   int64
}

func normalizeName(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "\\", "/")
}

// Open returns a io.SectionReader or nil if the pak has no entry with the
// provided name.
func (p *Pack) Open(name string) (*io.SectionReader, error) {
	q, ok := p.files[normalizeName(name)]
	if !ok {
		return nil, os.ErrNotExist
	}

	return io.NewSectionReader(p.f, q.offset, q.size), nil
}

func (p *Pack) String() string {
	return p.name
}

func (p *Pack) Close() error {
	return p.f.Close()
}

func newPack(name string) (*Pack, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	return &Pack{f: f, name: name}, nil
}

func (p *Pack) init() error {
	fi, err := p.f.Stat()
	if err != nil {
		return err
	}
	fileSize := fi.Size()

	var hbuf [12]byte
	if _, err := p.f.ReadAt(hbuf[:], 0); err != nil {
		return err
	}
	if !bytes.Equal([]byte("PACK"), hbuf[:4]) {
		return errors.New("Not a pack")
	}
	dirOffset := int32(binary.LittleEndian.Uint32(hbuf[4:8]))
	dirSize := int32(binary.LittleEndian.Uint32(hbuf[8:12]))
	const (
		entryNameSize = 56
		entrySize     = 64 // Sizeof(entry)
	)
	if dirOffset < 0 || dirSize < 0 || dirSize%entrySize != 0 {
		return errors.New("invalid pack directory")
	}
	if int64(dirOffset)+int64(dirSize) > fileSize {
		return errors.New("pack directory out of bounds")
	}
	dir := make([]byte, dirSize)
	if _, err := p.f.ReadAt(dir, int64(dirOffset)); err != nil {
		return err
	}
	filenum := int(dirSize / entrySize)
	p.files = make(map[string]*qfile, filenum)
	for i := 0; i < len(dir); i += entrySize {
		rec := dir[i : i+entrySize]
		offset := int32(binary.LittleEndian.Uint32(rec[entryNameSize : entryNameSize+4]))
		size := int32(binary.LittleEndian.Uint32(rec[entryNameSize+4 : entrySize]))
		if offset < 0 || size < 0 || int64(offset)+int64(size) > fileSize {
			return errors.New("pack entry out of bounds")
		}
		nameBytes := rec[:entryNameSize]
		if n := bytes.IndexByte(nameBytes, 0); n >= 0 {
			nameBytes = nameBytes[:n]
		}
		name := normalizeName(string(nameBytes))
		if p.files[name] != nil {
			return errors.New("files in pack are not unique")
		}
		p.files[name] = &qfile{
			offset: int64(offset),
			size:   int64(size),
		}
	}
	return nil
}

func NewPackReader(name string) (*Pack, error) {
	p, err := newPack(name)
	if err != nil {
		return nil, err
	}
	if err := p.init(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}
