package main

import (
	"fmt"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"

	"github.com/Cys0ng/wator-go/internal/sim"
)

// game adapts a sim.World to ebiten.Game: one simulation step per frame,
// one pixel per cell.
type game struct {
	world  *sim.World
	pixels []byte // RGBA buffer, reused every frame
}

func runWindow(w *sim.World, scale int) error {
	c := w.Config()
	scale = max(scale, 1)
	ebiten.SetWindowSize(c.Width*scale, c.Height*scale)
	ebiten.SetWindowTitle("Wa-Tor")
	return ebiten.RunGame(&game{world: w, pixels: make([]byte, 4*c.Width*c.Height)})
}

func (g *game) Update() error {
	g.world.Step()
	return nil
}

func (g *game) Draw(screen *ebiten.Image) {
	c := g.world.Config()
	for y := 0; y < c.Height; y++ {
		for x := 0; x < c.Width; x++ {
			p := g.pixels[4*(y*c.Width+x):]
			p[0], p[1], p[2], p[3] = 0x0b, 0x1d, 0x3a, 0xff // water
			if cr := g.world.At(x, y); cr != nil {
				if cr.Species == sim.Fish {
					p[0], p[1], p[2] = 0x3c, 0xd6, 0x7a
				} else {
					p[0], p[1], p[2] = 0xf2, 0x4b, 0x4b
				}
			}
		}
	}
	screen.WritePixels(g.pixels)
	fish, sharks := g.world.Counts()
	ebitenutil.DebugPrint(screen, fmt.Sprintf("step %d  fish %d  sharks %d  FPS %.0f",
		g.world.Steps(), fish, sharks, ebiten.ActualFPS()))
}

func (g *game) Layout(_, _ int) (int, int) {
	c := g.world.Config()
	return c.Width, c.Height
}
