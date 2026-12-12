package main

import (
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"os"

	"github.com/Cys0ng/wator-go/internal/sim"
)

var gifPalette = color.Palette{
	color.RGBA{0x0b, 0x1d, 0x3a, 0xff}, // water
	color.RGBA{0x3c, 0xd6, 0x7a, 0xff}, // fish
	color.RGBA{0xf2, 0x4b, 0x4b, 0xff}, // shark
}

// writeGIF runs the simulation headless and saves an animated GIF to path:
// frames images, one every `every` steps, each cell drawn as scale×scale pixels,
// played back at fps frames per second. The first `warmup` steps are skipped.
func writeGIF(w *sim.World, path string, frames, every, warmup, scale, fps int) error {
	c := w.Config()
	frames, every, scale, fps = max(frames, 1), max(every, 1), max(scale, 1), max(fps, 1)
	delay := max(100/fps, 2) // GIF delays are in 1/100 s; browsers treat <2 as slow

	for i := 0; i < warmup; i++ {
		w.Step()
	}

	anim := &gif.GIF{LoopCount: 0}
	for f := 0; f < frames; f++ {
		img := image.NewPaletted(image.Rect(0, 0, c.Width*scale, c.Height*scale), gifPalette)
		for y := 0; y < c.Height; y++ {
			for x := 0; x < c.Width; x++ {
				var idx uint8
				if cr := w.At(x, y); cr != nil {
					idx = 1
					if cr.Species == sim.Shark {
						idx = 2
					}
				}
				if idx == 0 {
					continue // Paletted images start as index 0 (water)
				}
				for dy := 0; dy < scale; dy++ {
					row := img.Pix[(y*scale+dy)*img.Stride:]
					for dx := 0; dx < scale; dx++ {
						row[x*scale+dx] = idx
					}
				}
			}
		}
		anim.Image = append(anim.Image, img)
		anim.Delay = append(anim.Delay, delay)
		for i := 0; i < every; i++ {
			w.Step()
		}
		fmt.Printf("\rframe %d/%d", f+1, frames)
	}
	fmt.Println()

	out, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := gif.EncodeAll(out, anim); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if st, err := os.Stat(path); err == nil {
		fmt.Printf("Wrote %s (%d frames, %.1f MB)\n", path, frames, float64(st.Size())/1e6)
	}
	return nil
}
