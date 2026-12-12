// Package sim implements the Wa-Tor predator-prey simulation on a toroidal grid,
// updated in parallel by a configurable number of goroutines.
//
// Wa-Tor (A. K. Dewdney, Scientific American, 1984) has two species:
//   - Fish move to a random free neighbouring cell and breed after a fixed age.
//   - Sharks lose one unit of energy per step, eat a neighbouring fish if they can
//     (restoring their energy), otherwise move like fish, breed after a fixed age,
//     and die when their energy runs out.
//
// # Concurrency design
//
// The world is double-buffered: workers read the current grid and write the next
// one. The grid is split into horizontal strips, one per worker (fork-join with a
// sync.WaitGroup). Creatures near a strip boundary can target the same cell as a
// creature handled by another worker, so every write to the next grid is an atomic
// compare-and-swap from empty: the first creature to claim a cell wins and the loser
// tries its next direction. A shark eats by atomically emptying the fish's cell, so
// a fish can only be eaten once. No mutexes are needed, and a creature can never be
// duplicated or overwritten. See Step for the two-phase update and how it avoids
// artefacts at strip boundaries.
package sim

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"math/rand"
	"sync"
	"sync/atomic"
)

// Species identifies the kind of creature occupying a cell.
type Species uint8

const (
	Fish Species = iota
	Shark
)

// Creature is a single fish or shark.
type Creature struct {
	Species Species
	Age     int // steps survived; drives breeding
	Energy  int // sharks only: steps left before starving
}

// Config holds the simulation parameters.
type Config struct {
	Width, Height int
	Fish, Sharks  int // initial populations
	FishBreed     int // steps a fish must survive before it breeds
	SharkBreed    int // steps a shark must survive before it breeds
	Starve        int // shark energy when born or after eating
	Workers       int // goroutines used per step (clamped to [1, Height])

	// Seed makes the initial layout reproducible. With Workers == 1 the whole run is
	// reproducible; with more workers the order of CAS races varies between runs.
	// Zero picks a random seed.
	Seed int64
}

// World is the simulation state.
type World struct {
	cfg        Config
	cur, next  []atomic.Pointer[Creature] // row-major: index = y*Width + x
	step       int
	baseSeed   int64
	randomSeed bool
}

// New validates cfg and returns a world populated with randomly placed creatures.
func New(cfg Config) (*World, error) {
	switch {
	case cfg.Width <= 0 || cfg.Height <= 0:
		return nil, errors.New("sim: width and height must be positive")
	case cfg.Fish < 0 || cfg.Sharks < 0:
		return nil, errors.New("sim: populations must not be negative")
	case cfg.Fish+cfg.Sharks > cfg.Width*cfg.Height:
		return nil, errors.New("sim: not enough cells for the initial population")
	case cfg.FishBreed <= 0 || cfg.SharkBreed <= 0 || cfg.Starve <= 0:
		return nil, errors.New("sim: breed and starve values must be positive")
	}
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.Workers > cfg.Height {
		cfg.Workers = cfg.Height
	}

	w := &World{
		cfg:        cfg,
		cur:        make([]atomic.Pointer[Creature], cfg.Width*cfg.Height),
		next:       make([]atomic.Pointer[Creature], cfg.Width*cfg.Height),
		baseSeed:   cfg.Seed,
		randomSeed: cfg.Seed == 0,
	}
	if w.randomSeed {
		w.baseSeed = cryptoSeed()
	}

	r := rand.New(rand.NewSource(w.baseSeed))
	// Shuffle cell indices and take the first Fish+Sharks, so placement is uniform
	// and never needs retrying.
	cells := r.Perm(len(w.cur))
	for i := 0; i < cfg.Fish; i++ {
		w.cur[cells[i]].Store(&Creature{Species: Fish, Age: r.Intn(cfg.FishBreed)})
	}
	for i := cfg.Fish; i < cfg.Fish+cfg.Sharks; i++ {
		w.cur[cells[i]].Store(&Creature{Species: Shark, Age: r.Intn(cfg.SharkBreed), Energy: cfg.Starve})
	}
	return w, nil
}

// Config returns the (normalised) configuration of the world.
func (w *World) Config() Config { return w.cfg }

// Steps returns how many steps have been simulated.
func (w *World) Steps() int { return w.step }

// At returns the creature at (x, y), or nil for water. Do not call it while Step runs.
func (w *World) At(x, y int) *Creature { return w.cur[y*w.cfg.Width+x].Load() }

// Counts returns the current fish and shark populations.
func (w *World) Counts() (fish, sharks int) {
	for i := range w.cur {
		if c := w.cur[i].Load(); c != nil {
			if c.Species == Fish {
				fish++
			} else {
				sharks++
			}
		}
	}
	return fish, sharks
}

// Step advances the simulation by one time step (a "chronon").
//
// A step runs in two phases so that every rule sees a consistent world:
//
//  1. Fish move and breed; sharks stay where they are.
//  2. Sharks age, eat, move and breed against the fish positions from phase 1,
//     then the fish that were not eaten are copied over.
//
// Each phase is a parallel sweep over horizontal strips. Inside a strip the rows,
// and the direction of travel along each row, are shuffled every step: a fixed
// top-to-bottom sweep would always let the upper of two competing creatures win a
// cell, and that bias flips at every strip boundary, drawing visible lines.
func (w *World) Step() {
	w.phase(0, w.moveFish)
	w.swap(0)
	w.phase(1, w.moveSharks)
	w.phase(2, w.copyFish)
	w.swap(1)
	w.step++
}

// phase runs fn over every row, split into one strip per worker.
func (w *World) phase(id int, fn func(y int, reverse bool, r *rand.Rand)) {
	workers := w.cfg.Workers
	rows := w.cfg.Height / workers
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		y0, y1 := i*rows, (i+1)*rows
		if i == workers-1 {
			y1 = w.cfg.Height // last strip takes the remainder
		}
		// Each worker has its own RNG: a shared one would need a lock.
		seed := w.baseSeed + (int64(w.step)*3+int64(id))*int64(workers) + int64(i) + 1
		r := rand.New(rand.NewSource(seed))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, dy := range r.Perm(y1 - y0) {
				fn(y0+dy, r.Intn(2) == 0, r)
			}
		}()
	}
	wg.Wait()
}

// swap makes the next grid current and clears the new write buffer in parallel.
func (w *World) swap(id int) {
	w.cur, w.next = w.next, w.cur
	w.phase(10+id, func(y int, _ bool, _ *rand.Rand) {
		row := w.next[y*w.cfg.Width : (y+1)*w.cfg.Width]
		for i := range row {
			row[i].Store(nil)
		}
	})
}

// neighbours returns the indices of the four cells around (x, y), wrapping at the edges.
func (w *World) neighbours(x, y int) [4]int {
	W, H := w.cfg.Width, w.cfg.Height
	return [4]int{
		((y-1+H)%H)*W + x, // north
		((y+1)%H)*W + x,   // south
		y*W + (x+1)%W,     // east
		y*W + (x-1+W)%W,   // west
	}
}

// claim atomically places c in cell i of the next grid if the cell is still empty.
func (w *World) claim(i int, c *Creature) bool {
	return w.next[i].CompareAndSwap(nil, c)
}

// eachCell calls fn for every occupied cell of row y, in the given direction.
func (w *World) eachCell(y int, reverse bool, fn func(x, here int, c *Creature)) {
	W := w.cfg.Width
	for k := 0; k < W; k++ {
		x := k
		if reverse {
			x = W - 1 - k
		}
		here := y*W + x
		if c := w.cur[here].Load(); c != nil {
			fn(x, here, c)
		}
	}
}

// moveFish is phase 1: fish move to free cells and breed; sharks are carried over.
func (w *World) moveFish(y int, reverse bool, r *rand.Rand) {
	w.eachCell(y, reverse, func(x, here int, src *Creature) {
		if src.Species == Shark {
			w.claim(here, src) // never contested: only empty cells are targeted
			return
		}
		c := *src // the current grid is read-only, so work on a copy
		c.Age++
		if !w.moveToWater(here, w.neighbours(x, y), r.Intn(4), &c, w.cfg.FishBreed) {
			w.claim(here, &c) // nowhere to go: stay put
		}
	})
}

// moveSharks is phase 2a: sharks starve, eat, move and breed.
//
// Eating is an atomic compare-and-swap of the prey's cell in the current grid from
// the fish to empty, so each fish is eaten at most once and feeds exactly one shark.
func (w *World) moveSharks(y int, reverse bool, r *rand.Rand) {
	w.eachCell(y, reverse, func(x, here int, src *Creature) {
		if src.Species != Shark {
			return
		}
		c := *src
		c.Age++
		c.Energy--
		if c.Energy <= 0 {
			return // starved
		}
		nb := w.neighbours(x, y)
		start := r.Intn(4)
		for k := 0; k < 4; k++ {
			t := nb[(start+k)%4]
			prey := w.cur[t].Load()
			if prey == nil || prey.Species != Fish || !w.cur[t].CompareAndSwap(prey, nil) {
				continue
			}
			c.Energy = w.cfg.Starve
			if w.claim(t, &c) { // the cell is free now, unless another shark just moved in
				w.breed(here, &c, w.cfg.SharkBreed)
			} else {
				w.claim(here, &c)
			}
			return
		}
		if !w.moveToWater(here, nb, start, &c, w.cfg.SharkBreed) {
			w.claim(here, &c)
		}
	})
}

// copyFish is phase 2b: fish that survived phase 2a keep their cell.
func (w *World) copyFish(y int, reverse bool, _ *rand.Rand) {
	w.eachCell(y, reverse, func(_, here int, c *Creature) {
		if c.Species == Fish {
			w.claim(here, c)
		}
	})
}

// moveToWater moves c to the first free neighbouring cell, leaving offspring behind
// when it is old enough. It reports whether c moved.
func (w *World) moveToWater(here int, nb [4]int, start int, c *Creature, breedAge int) bool {
	for k := 0; k < 4; k++ {
		t := nb[(start+k)%4]
		if w.cur[t].Load() == nil && w.claim(t, c) {
			w.breed(here, c, breedAge)
			return true
		}
	}
	return false
}

// breed leaves a newborn in the cell c just left, if c is old enough.
// Sharks split their energy with the newborn.
func (w *World) breed(here int, c *Creature, breedAge int) {
	if c.Age == 0 || c.Age%breedAge != 0 {
		return
	}
	baby := &Creature{Species: c.Species}
	if c.Species == Shark {
		baby.Energy = c.Energy / 2
		c.Energy -= baby.Energy
	}
	w.claim(here, baby)
}

func cryptoSeed() int64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return 1
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}
