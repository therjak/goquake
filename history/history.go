// SPDX-License-Identifier: GPL-2.0-or-later

package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"goquake/filesystem"
	"goquake/protos"

	"google.golang.org/protobuf/proto"
)

const (
	// add a max size to prevent the file from growing indefinitely
	maxHistory = 32
)

type History struct {
	txt []string
	idx int
}

func (h *History) Current() string {
	if len(h.txt) == h.idx {
		return ""
	}
	return h.txt[h.idx]
}

func (h *History) Up() {
	if h.idx > 0 {
		h.idx--
	}
}

func (h *History) Down() {
	if h.idx < len(h.txt) {
		h.idx++
	}
}

func (h *History) Bottom() {
	h.idx = len(h.txt)
}

func (h *History) Add(s string) {
	if strings.TrimSpace(s) != "" && (len(h.txt) == 0 || h.txt[len(h.txt)-1] != s) {
		h.txt = append(h.txt, s)
		if len(h.txt) > maxHistory {
			n := len(h.txt) - maxHistory
			copy(h.txt, h.txt[n:])
			clear(h.txt[maxHistory:])
			h.txt = h.txt[:maxHistory]
		}
	}
	h.idx = len(h.txt)
}

const (
	historyFilename = "history.txt"
)

func (h *History) Load() error {
	fullname := filepath.Join(filesystem.BaseDir(), historyFilename)
	in, err := os.ReadFile(fullname)
	if err != nil {
		// assume no history file
		return nil
	}
	data := &protos.History{}
	if err := proto.Unmarshal(in, data); err != nil {
		return fmt.Errorf("failed to decode history")
	}
	h.txt = data.GetEntries()
	h.idx = len(h.txt)
	return nil
}

func (h *History) Save() error {
	dir := filesystem.BaseDir()
	fullname := filepath.Join(dir, historyFilename)
	l := min(len(h.txt), maxHistory)
	data := protos.History_builder{
		Entries: h.txt[len(h.txt)-l:],
	}.Build()
	out, err := proto.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to encode history")
	}
	tmp, err := os.CreateTemp(dir, historyFilename+".tmp.*")
	if err != nil {
		return fmt.Errorf("failed to write history file")
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("failed to write history file")
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("failed to write history file")
	}
	if err := os.Rename(tmpName, fullname); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("failed to write history file")
	}
	return nil
}
