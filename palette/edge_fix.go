package palette

func AlphaEdgeFix(w, h int32, d []byte) {
	alpha := func(p int32) byte {
		return d[p+3]
	}
	for y := range h {
		prev := (y - 1 + h) % h
		next := (y + 1) % h
		for x := range w {
			pp := (x - 1 + w) % w
			np := (x + 1) % w
			prow := prev * w
			crow := y * w
			nrow := next * w
			p := []int32{
				(pp + prow) * 4, (x + prow) * 4, (np + prow) * 4,
				(pp + crow) * 4 /*           */, (np + crow) * 4,
				(pp + nrow) * 4, (x + nrow) * 4, (np + nrow) * 4,
			}
			pixel := (x + crow) * 4
			if alpha(pixel) == 0 {
				r, g, b := int32(0), int32(0), int32(0)
				count := int32(0)
				for _, rp := range p {
					if alpha(rp) != 0 {
						r += int32(d[rp])
						g += int32(d[rp+1])
						b += int32(d[rp+2])
						count++
					}
				}
				if count != 0 {
					d[pixel] = byte(r / count)
					d[pixel+1] = byte(g / count)
					d[pixel+2] = byte(b / count)
				}
			}
		}
	}
}

// AlphaEdgeFixClamp fills transparent pixels with the average RGB of adjacent
// opaque neighbors without wrapping across opposite texture borders.
func AlphaEdgeFixClamp(w, h int32, d []byte) {
	for y := range h {
		y0 := max(y-1, 0)
		y1 := min(y+1, h-1)
		for x := range w {
			pixel := (x + y*w) * 4
			if d[pixel+3] != 0 {
				continue
			}
			x0 := max(x-1, 0)
			x1 := min(x+1, w-1)
			var r, g, b, count int32
			for ny := y0; ny <= y1; ny++ {
				row := ny * w
				for nx := x0; nx <= x1; nx++ {
					if nx == x && ny == y {
						continue
					}
					rp := (nx + row) * 4
					if d[rp+3] != 0 {
						r += int32(d[rp])
						g += int32(d[rp+1])
						b += int32(d[rp+2])
						count++
					}
				}
			}
			if count != 0 {
				d[pixel] = byte(r / count)
				d[pixel+1] = byte(g / count)
				d[pixel+2] = byte(b / count)
			}
		}
	}
}
