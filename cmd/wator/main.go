// Command wator runs the Wa-Tor simulation, either in a window or headless for benchmarking.
package main

import (
	"flag"
	"fmt"
	"log"
	"runtime"
	"time"

	"github.com/Cys0ng/wator-go/internal/sim"
)

func main() {
	var cfg sim.Config
	flag.IntVar(&cfg.Fish, "fish", 3000, "initial number of fish")
	flag.IntVar(&cfg.Sharks, "sharks", 2000, "initial number of sharks")
	flag.IntVar(&cfg.FishBreed, "fbreed", 100, "steps a fish must survive before breeding")
	flag.IntVar(&cfg.SharkBreed, "sbreed", 150, "steps a shark must survive before breeding")
	flag.IntVar(&cfg.Starve, "starve", 150, "steps a shark survives without eating")
	flag.IntVar(&cfg.Width, "width", 900, "world width in cells")
	flag.IntVar(&cfg.Height, "height", 600, "world height in cells")
	flag.IntVar(&cfg.Workers, "threads", runtime.NumCPU(), "goroutines used to update the world")
	flag.Int64Var(&cfg.Seed, "seed", 0, "random seed (0 = random)")
	benchmark := flag.Bool("benchmark", false, "run headless and report timing")
	steps := flag.Int("chronons", 2000, "number of steps to run in benchmark mode")
	scale := flag.Int("scale", 1, "window (or GIF) pixels per cell")
	gifPath := flag.String("gif", "", "record an animated GIF to this file instead of opening a window")
	gifFrames := flag.Int("frames", 200, "GIF: number of frames")
	gifEvery := flag.Int("every", 1, "GIF: simulation steps between frames")
	gifWarmup := flag.Int("warmup", 100, "GIF: steps to run before the first frame")
	gifFPS := flag.Int("fps", 20, "GIF: playback frames per second")
	flag.Parse()

	runtime.GOMAXPROCS(max(cfg.Workers, 1))

	world, err := sim.New(cfg)
	if err != nil {
		log.Fatal(err)
	}

	if *benchmark {
		runBenchmark(world, *steps)
		return
	}
	if *gifPath != "" {
		if err := writeGIF(world, *gifPath, *gifFrames, *gifEvery, *gifWarmup, *scale, *gifFPS); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := runWindow(world, *scale); err != nil {
		log.Fatal(err)
	}
}

func runBenchmark(w *sim.World, steps int) {
	c := w.Config()
	fmt.Printf("Wa-Tor benchmark: %dx%d, %d fish, %d sharks, %d workers, %d steps\n",
		c.Width, c.Height, c.Fish, c.Sharks, c.Workers, steps)
	start := time.Now()
	for i := 0; i < steps; i++ {
		w.Step()
	}
	elapsed := time.Since(start)
	fish, sharks := w.Counts()
	fmt.Printf("Elapsed: %v (%.2f ms/step). Final population: %d fish, %d sharks\n",
		elapsed, float64(elapsed.Microseconds())/1000/float64(steps), fish, sharks)
}
