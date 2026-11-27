package cli

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"

	"github.com/hoangvu12/retake-video/internal/store"
)

// Contact sheets: a `frames` run's stills tiled, each with its seconds
// printed at its top left, so many stills are read at a glance. A sheet is
// not citable; its stills are.
const (
	sheetCols  = 5   // tiles a row
	sheetRows  = 5   // rows a sheet: 25 stills
	sheetScale = 3   // a tile is a still scaled down this many times
	sheetJPEG  = 85  // JPEG quality of sheets
	sheetLabel = 255 // label grey level (white)
)

// writeSheets tiles the stills (full paths, in time order, with their
// seconds) into sheets of up to sheetCols×sheetRows at base_<n>.jpg and
// returns their paths.
func writeSheets(stills []frameItem, base string) ([]string, error) {
	var out []string
	per := sheetCols * sheetRows
	for k := 0; k*per < len(stills); k++ {
		page := stills[k*per : min(len(stills), (k+1)*per)]
		path := fmt.Sprintf("%s_%d.jpg", base, k+1)
		if err := writeSheet(page, path); err != nil {
			return nil, err
		}
		out = append(out, path)
	}
	return out, nil
}

func writeSheet(stills []frameItem, path string) error {
	var sheet *image.RGBA
	tw, th := 0, 0
	for i, st := range stills {
		img, err := readJPEG(st.Path)
		if err != nil {
			return fmt.Errorf("still at %.3f s: %w", st.Seconds, err)
		}
		if sheet == nil {
			tw, th = img.Bounds().Dx()/sheetScale, img.Bounds().Dy()/sheetScale
			cols := min(sheetCols, len(stills))
			rows := (len(stills) + sheetCols - 1) / sheetCols
			sheet = image.NewRGBA(image.Rect(0, 0, cols*tw, rows*th))
		}
		x0, y0 := i%sheetCols*tw, i/sheetCols*th
		shrink(sheet, img, x0, y0, tw, th)
		px := max(2, tw/120) // the label's font pixel
		text(sheet, x0+px, y0+px, fmt.Sprintf("%.3f", st.Seconds), px)
	}
	if sheet == nil {
		return nil
	}
	return store.WriteVia(path, func(tmp string) error {
		fh, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if err := jpeg.Encode(fh, sheet, &jpeg.Options{Quality: sheetJPEG}); err != nil {
			fh.Close()
			return err
		}
		return fh.Close()
	})
}

func readJPEG(path string) (image.Image, error) {
	fh, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	img, _, err := image.Decode(fh)
	return img, err
}

// shrink draws img into dst's w×h tile at (x0, y0), each tile pixel the
// mean of the block of img it covers.
func shrink(dst *image.RGBA, img image.Image, x0, y0, w, h int) {
	b := img.Bounds()
	for ty := range h {
		for tx := range w {
			sx0, sx1 := b.Min.X+tx*b.Dx()/w, b.Min.X+(tx+1)*b.Dx()/w
			sy0, sy1 := b.Min.Y+ty*b.Dy()/h, b.Min.Y+(ty+1)*b.Dy()/h
			var sum [3]uint32
			n := uint32(0)
			for y := sy0; y < max(sy1, sy0+1); y++ {
				for x := sx0; x < max(sx1, sx0+1); x++ {
					r, g, bl, _ := img.At(x, y).RGBA()
					sum[0], sum[1], sum[2] = sum[0]+r>>8, sum[1]+g>>8, sum[2]+bl>>8
					n++
				}
			}
			dst.SetRGBA(x0+tx, y0+ty, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), 255})
		}
	}
}

// point is the 3x5 glyph of a full stop, beside digits.
var point = [5]string{"...", "...", "...", "...", ".#."}

// text writes a time such as 12.345 at (x, y) in white on a black backing,
// each font pixel s px.
func text(img *image.RGBA, x, y int, t string, s int) {
	b := img.Rect
	bw, bh := (len(t)*4+1)*s, 7*s
	for yy := y; yy < y+bh && yy < b.Max.Y; yy++ {
		for xx := x; xx < x+bw && xx < b.Max.X; xx++ {
			img.SetRGBA(xx, yy, color.RGBA{0, 0, 0, 255})
		}
	}
	white := color.RGBA{sheetLabel, sheetLabel, sheetLabel, 255}
	for i, ch := range t {
		glyph := point
		if ch >= '0' && ch <= '9' {
			glyph = digits[ch-'0']
		}
		for row, bits := range glyph {
			for col, bit := range bits {
				if bit != '#' {
					continue
				}
				for dy := range s {
					for dx := range s {
						if px, py := x+s+(i*4+col)*s+dx, y+s+row*s+dy; px < b.Max.X && py < b.Max.Y {
							img.SetRGBA(px, py, white)
						}
					}
				}
			}
		}
	}
}
