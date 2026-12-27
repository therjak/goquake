// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"goquake/filesystem"
)

const (
	stereo = 2
	mono   = 1
)

type pcmSound struct {
	name          string
	numChans      uint16
	loopStart     uint32 // in samples, length/bitrate
	loopSamples   uint32
	sampleRate    uint32
	byteRate      uint32
	bytesPerFrame uint16
	bitsPerSample uint16
	data          []byte
	dataSize      uint32
}

func (p *pcmSound) Name() string {
	return p.name
}

type sound struct {
	*pcmSound
	pos int
	err error
}

func newSound(p *pcmSound) *sound {
	return &sound{
		pcmSound: p,
	}
}

func (p *sound) dataLen() int {
	return min(len(p.data), int(p.dataSize))
}

func (p *sound) Len() int {
	if p.bytesPerFrame == 0 {
		return 0
	}
	return p.dataLen() / int(p.bytesPerFrame)
}

func (p *sound) Seek(newPos int) error {
	if newPos < 0 || p.Len() < newPos {
		return fmt.Errorf("seek position %d is out of range [%d,%d]", newPos, 0, p.Len())
	}
	p.pos = newPos * int(p.bytesPerFrame)
	return nil
}

func (p *sound) Position() int {
	if p.bytesPerFrame == 0 {
		return 0
	}
	return p.pos / int(p.bytesPerFrame)
}

func (p *sound) Err() error {
	return p.err
}

func (p *sound) Stream(samples [][2]float64) (n int, ok bool) {
	if p.err != nil || p.bytesPerFrame == 0 {
		return 0, false
	}
	bytesPerFrame := int(p.bytesPerFrame)
	availableBytes := p.dataLen() - p.pos
	if availableBytes < bytesPerFrame {
		return 0, false
	}
	wantBytes := len(samples) * bytesPerFrame
	numFrames := min(wantBytes, availableBytes) / bytesPerFrame
	if numFrames == 0 {
		return 0, true
	}
	numBytes := numFrames * bytesPerFrame
	d := p.data[p.pos : p.pos+numBytes]
	switch {
	case p.bitsPerSample == 8 && p.numChans == 1:
		for i, j := 0, 0; i < numBytes; i, j = i+bytesPerFrame, j+1 {
			val := float64(d[i])/(1<<8)*2 - 1
			samples[j][0] = val
			samples[j][1] = val
		}
	case p.bitsPerSample == 8 && p.numChans == 2:
		for i, j := 0, 0; i < numBytes; i, j = i+bytesPerFrame, j+1 {
			samples[j][0] = float64(d[i+0])/(1<<8)*2 - 1
			samples[j][1] = float64(d[i+1])/(1<<8)*2 - 1
		}
	case p.bitsPerSample == 16 && p.numChans == 1:
		for i, j := 0, 0; i < numBytes; i, j = i+bytesPerFrame, j+1 {
			val := float64(int16(binary.LittleEndian.Uint16(d[i:]))) / (1 << 15)
			samples[j][0] = val
			samples[j][1] = val
		}
	case p.bitsPerSample == 16 && p.numChans == 2:
		for i, j := 0, 0; i < numBytes; i, j = i+bytesPerFrame, j+1 {
			samples[j][0] = float64(int16(binary.LittleEndian.Uint16(d[i:]))) / (1 << 15)
			samples[j][1] = float64(int16(binary.LittleEndian.Uint16(d[i+2:]))) / (1 << 15)
		}
	default:
		return 0, false
	}
	p.pos += numBytes
	return numFrames, true
}

type header struct {
	ID   [4]byte
	Size uint32
}

type waveHeader struct {
	ID       [4]byte // better be RIFF
	Size     uint32  // file size - 8
	RiffType [4]byte // better be WAVE
}

type chunk struct {
	header
	Data *io.SectionReader
}

// http://www.piclist.com/techref/io/serial/midi/wave.html

type wavReader interface {
	io.Reader
	io.ReaderAt
	io.Seeker
}

func loadSFX(filename string) (sound *pcmSound, err error) {
	file, err := filesystem.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("Could not load file %v: %v", filename, err)
	}
	defer file.Close()

	return parseWAV(filename, file)
}

func parseWAV(filename string, file wavReader) (*pcmSound, error) {
	wh := waveHeader{} // 12 byte
	if err := binary.Read(file, binary.LittleEndian, &wh); err != nil {
		return nil, fmt.Errorf("failed to read header: %v", err)
	}

	if wh.ID != [4]byte{'R', 'I', 'F', 'F'} ||
		wh.RiffType != [4]byte{'W', 'A', 'V', 'E'} {
		return nil, fmt.Errorf("file is not a RIFF wave file")
	}

	fileSize, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("failed to determine file size: %v", err)
	}
	riffEnd := fileSize
	if wh.Size >= 4 {
		riffEnd = min(fileSize, 8+int64(wh.Size))
	}
	nextChunkStart, err := file.Seek(12, io.SeekStart)
	if err != nil {
		return nil, fmt.Errorf("Seek error: %v", err)
	}

	chunks := []*chunk{}
	for nextChunkStart+8 <= riffEnd {
		c := &chunk{}
		if err := binary.Read(file, binary.LittleEndian, &c.header); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("failed to read chunk header: %v", err)
		}
		nextChunkStart += 8
		chunkSize := int64(c.Size)
		if chunkSize > riffEnd-nextChunkStart {
			return nil, fmt.Errorf("chunk %q size %d exceeds remaining RIFF size %d, %v", string(c.ID[:]), chunkSize, riffEnd-nextChunkStart, filename)
		}
		c.Data = io.NewSectionReader(file, nextChunkStart, chunkSize)
		chunks = append(chunks, c)

		paddedSize := chunkSize
		if paddedSize%2 != 0 {
			// spec says chunks are WORD aligned (2,4,6,8,10,...) with 0 padding
			// but 'size' does not include padding.
			paddedSize++
		}
		nextChunkStart += paddedSize
		if nextChunkStart >= riffEnd {
			break
		}
		if _, err := file.Seek(nextChunkStart, io.SeekStart); err != nil {
			return nil, fmt.Errorf("Seek error: %v", err)
		}
	}
	output := &pcmSound{
		name: filename,
	}

	gotFMT := 0
	for _, c := range chunks {
		if c.ID == [4]byte{'f', 'm', 't', ' '} {
			if c.Size < 16 {
				return nil, fmt.Errorf("Got broken fmt chunk, %v", filename)
			}
			f, err := readFMT(c)
			if err != nil {
				return nil, fmt.Errorf("failed to read fmt chunk, %v: %w", filename, err)
			}
			if f.CompressionCode != 0x0001 {
				return nil, fmt.Errorf("Invalid sound format: %v, %v", f.CompressionCode, filename)
			}
			if f.ChannelNum != mono && f.ChannelNum != stereo {
				return nil, fmt.Errorf("Invalid number of sound channels: %v, %v", f.ChannelNum, filename)
			}
			if f.BitsPerSample != 8 && f.BitsPerSample != 16 {
				return nil, fmt.Errorf("Invalid sound bitrate: %v", f.BitsPerSample)
			}
			if f.SampleRate == 0 {
				return nil, fmt.Errorf("Invalid sample rate: %v, %v", f.SampleRate, filename)
			}
			expectedBytesPerFrame := f.ChannelNum * (f.BitsPerSample / 8)
			if f.BytesPerFrame != expectedBytesPerFrame {
				return nil, fmt.Errorf("Invalid bytes per frame: %v (expected %v), %v", f.BytesPerFrame, expectedBytesPerFrame, filename)
			}
			output.numChans = f.ChannelNum
			output.sampleRate = f.SampleRate
			output.byteRate = f.ByteRate
			output.bytesPerFrame = f.BytesPerFrame
			output.bitsPerSample = f.BitsPerSample
			gotFMT += 1
		}
	}
	if gotFMT != 1 {
		return nil, fmt.Errorf("Invalid number of fmt blocks: %v", gotFMT)
	}
	output.loopStart = math.MaxUint32

	type cueEntry struct {
		id           uint32
		sampleOffset uint32
	}
	type markEntry struct {
		cuePointID   uint32
		sampleLength uint32
	}
	var cues []cueEntry
	var marks []markEntry

	gotData := false
	for _, c := range chunks {
		id := string(c.ID[:])
		switch id {
		case "fmt ":
			// already parsed
		case "data":
			data, err := io.ReadAll(c.Data)
			if err != nil {
				return nil, fmt.Errorf("Failed to read pcm: %w", err)
			}
			output.data = data
			output.dataSize = uint32(len(data))
			gotData = true

		case "cue ":
			// off 0x00: 4byte 'cue '
			// off 0x04: 4byte chunk data size
			// off 0x08: 4byte num cue points
			// off 0x0c: list of points
			// each cue points:
			// off 0x00: 4byte ID
			// off 0x04: 4byte Position
			// off 0x08: 4byte Data chunk ID
			// off 0x0c: 4byte Chunk start
			// off 0x10: 4byte Block start
			// off 0x14: 4byte Sample Offset
			var numCuePoints uint32
			if err := binary.Read(c.Data, binary.LittleEndian, &numCuePoints); err != nil {
				return nil, fmt.Errorf("Invalid CuePoints: %v", err)
			}
			const cuePointSize = 24
			maxCuePoints := uint64((c.Data.Size() - 4) / cuePointSize)
			if uint64(numCuePoints) > maxCuePoints {
				return nil, fmt.Errorf("Invalid CuePoints: %d exceeds chunk size", numCuePoints)
			}
			var cuePoint struct {
				ID           uint32
				Pos          uint32
				DataChunkID  [4]byte
				ChunkStart   uint32
				BlockStart   uint32
				SampleOffset uint32
			}
			for range numCuePoints {
				if err := binary.Read(c.Data, binary.LittleEndian, &cuePoint); err != nil {
					return nil, fmt.Errorf("Invalid CuePoint: %v", err)
				}
				cues = append(cues, cueEntry{
					id:           cuePoint.ID,
					sampleOffset: cuePoint.SampleOffset,
				})
			}
		case "LIST":
			// off 0x00: 4byte 'LIST'
			// off 0x04: 4byte chunk data size
			// off 0x08: 4byte list type id ('adtl' for associated data list)
			// off 0x0c: subchunks
			if c.Data.Size() < 4 {
				continue
			}
			var listType [4]byte
			if err := binary.Read(c.Data, binary.LittleEndian, &listType); err != nil {
				return nil, fmt.Errorf("Invalid LIST type: %v", err)
			}
			if string(listType[:]) != "adtl" {
				continue
			}
			listSize := c.Data.Size()
			subOff := int64(4)
			for subOff+8 <= listSize {
				if _, err := c.Data.Seek(subOff, io.SeekStart); err != nil {
					return nil, fmt.Errorf("Invalid adtl seek: %v", err)
				}
				var adtlHeader header
				if err := binary.Read(c.Data, binary.LittleEndian, &adtlHeader); err != nil {
					return nil, fmt.Errorf("Invalid adtlHeader: %v", err)
				}
				subOff += 8
				subSize := int64(adtlHeader.Size)
				if subSize > listSize-subOff {
					break
				}
				if string(adtlHeader.ID[:]) == "ltxt" && subSize >= 12 {
					var adtl struct {
						CuePointID   uint32
						SampleLength uint32
						PurposeID    [4]byte
						/*
							A full ltxt would also have
							County uint16
							Language uint16
							Dialect uint16
							CodePage uint16
							Text []byte
							but we do not care about this data
						*/
					}
					if err := binary.Read(c.Data, binary.LittleEndian, &adtl); err != nil {
						return nil, fmt.Errorf("Invalid adtl: %v", err)
					}
					if string(adtl.PurposeID[:]) == "mark" {
						marks = append(marks, markEntry{
							cuePointID:   adtl.CuePointID,
							sampleLength: adtl.SampleLength,
						})
					}
				}
				paddedSubSize := subSize
				if paddedSubSize%2 != 0 {
					paddedSubSize++
				}
				subOff += paddedSubSize
			}
		}
	}
	if !gotData {
		return nil, fmt.Errorf("missing data chunk: %v", filename)
	}
	if len(cues) > 0 {
		matched := false
		if len(marks) > 0 {
			cueByID := make(map[uint32]uint32, len(cues))
			for _, cue := range cues {
				if _, exists := cueByID[cue.id]; !exists {
					cueByID[cue.id] = cue.sampleOffset
				}
			}
			for _, m := range marks {
				if off, ok := cueByID[m.cuePointID]; ok {
					output.loopStart = off
					output.loopSamples = m.sampleLength
					matched = true
					break
				}
			}
		}
		if !matched {
			output.loopStart = cues[0].sampleOffset
		}
	}
	return output, nil
}

type waveFmt struct {
	/*
		   			0x00	4	Chunk ID	"fmt " (0x666D7420)
						0x04	4	Chunk Data Size	16 + extra format bytes
		   			0x08	2	Compression code	1 - 65,535
		   			0x0a	2	Number of channels	1 - 65,535
		   			0x0c	4	Sample rate	1 - 0xFFFFFFFF
		   			0x10	4	Average bytes per second	1 - 0xFFFFFFFF
		   			0x14	2	Block align	1 - 65,535
		   			0x16	2	Significant bits per sample	2 - 65,535
		   			0x18	2	Extra format bytes	0 - 65,535
		   			0x1a	  Extra format bytes *
	*/
	// The first two are already read as part of the chunk
	// ID                       [4]byte // better be fmt
	// Size                     uint32  // 16 + extra format
	CompressionCode uint16 // better be PCM (0x0001)
	ChannelNum      uint16 // expect 1 or 2
	SampleRate      uint32
	ByteRate        uint32
	BytesPerFrame   uint16
	BitsPerSample   uint16
}

func readFMT(c *chunk) (waveFmt, error) {
	f := waveFmt{}
	err := binary.Read(c.Data, binary.LittleEndian, &f)
	return f, err
}
