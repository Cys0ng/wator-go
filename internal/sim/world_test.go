package sim

import (
	"fmt"
	"testing"
)

func cfg() Config {
	return Config{Width: 60, Height: 40, Fish: 400, Sharks: 100, FishBreed: 3, SharkBreed: 10, Starve: 4, Workers: 4, Seed: 42}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	bad := []Config{
		{Width: 0, Height: 10, FishBreed: 1, SharkBreed: 1, Starve: 1},
		{Width: 2, Height: 2, Fish: 3, Sharks: 2, FishBreed: 1, SharkBreed: 1, Starve: 1},
		{Width: 5, Height: 5, Fish: 1, FishBreed: 0, SharkBreed: 1, Starve: 1},
	}
	for _, c := range bad {
		if _, err := New(c); err == nil {
			t.Errorf("New(%+v) succeeded, want error", c)
		}
	}
}

func TestNewPlacesExactPopulation(t *testing.T) {
	w, err := New(cfg())
	if err != nil {
		t.Fatal(err)
	}
	if f, s := w.Counts(); f != 400 || s != 100 {
		t.Fatalf("Counts() = %d fish, %d sharks; want 400, 100", f, s)
	}
}

func TestFullGridIsAllowed(t *testing.T) {
	w, err := New(Config{Width: 4, Height: 4, Fish: 16, FishBreed: 2, SharkBreed: 2, Starve: 2, Workers: 2, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	w.Step() // nobody can move; everyone must stay
	if f, _ := w.Counts(); f != 16 {
		t.Fatalf("fish = %d after step on a full grid, want 16", f)
	}
}

func TestNeighboursWrapAround(t *testing.T) {
	w, _ := New(Config{Width: 5, Height: 3, FishBreed: 1, SharkBreed: 1, Starve: 1, Seed: 1})
	idx := func(x, y int) int { return y*5 + x }
	got := w.neighbours(0, 0)
	want := [4]int{idx(0, 2), idx(0, 1), idx(1, 0), idx(4, 0)}
	if got != want {
		t.Fatalf("neighbours(0,0) = %v, want %v", got, want)
	}
	got = w.neighbours(4, 2)
	want = [4]int{idx(4, 1), idx(4, 0), idx(0, 2), idx(3, 2)}
	if got != want {
		t.Fatalf("neighbours(4,2) = %v, want %v", got, want)
	}
}

// With breeding disabled, fish are neither lost nor duplicated by concurrent moves,
// whatever the number of workers. Run with -race to also check the CAS protocol.
func TestConcurrentStepsConserveFish(t *testing.T) {
	for _, workers := range []int{1, 2, 3, 8, 40} {
		t.Run(fmt.Sprintf("workers=%d", workers), func(t *testing.T) {
			c := cfg()
			c.Sharks, c.Fish, c.FishBreed, c.Workers = 0, 1500, 1<<30, workers
			w, err := New(c)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 50; i++ {
				w.Step()
				if f, _ := w.Counts(); f != 1500 {
					t.Fatalf("step %d: %d fish, want 1500", i+1, f)
				}
			}
		})
	}
}

func TestSharksStarveWithoutFish(t *testing.T) {
	c := cfg()
	c.Fish, c.Sharks, c.SharkBreed, c.Starve = 0, 200, 1<<30, 5
	w, _ := New(c)
	for i := 0; i < 4; i++ {
		w.Step()
	}
	if _, s := w.Counts(); s != 200 {
		t.Fatalf("after 4 steps: %d sharks, want 200 still alive", s)
	}
	w.Step()
	if _, s := w.Counts(); s != 0 {
		t.Fatalf("after 5 steps: %d sharks, want 0", s)
	}
}

func TestFishBreedOnSchedule(t *testing.T) {
	w, _ := New(Config{Width: 20, Height: 20, Fish: 1, FishBreed: 3, SharkBreed: 1, Starve: 1, Workers: 1, Seed: 7})
	for i := range w.cur {
		if c := w.cur[i].Load(); c != nil {
			c.Age = 0
		}
	}
	for i := 0; i < 3; i++ {
		w.Step()
	}
	if f, _ := w.Counts(); f != 2 {
		t.Fatalf("after 3 steps with FishBreed=3: %d fish, want 2", f)
	}
}

func TestSharkEatsAdjacentFish(t *testing.T) {
	w, _ := New(Config{Width: 3, Height: 1, FishBreed: 1 << 30, SharkBreed: 1 << 30, Starve: 10, Workers: 1, Seed: 3})
	// Row: [shark][fish][fish]. Every cell next to the shark holds a fish (the grid wraps),
	// so the shark must eat one of them.
	w.cur[0].Store(&Creature{Species: Shark, Energy: 10})
	w.cur[1].Store(&Creature{Species: Fish})
	w.cur[2].Store(&Creature{Species: Fish})
	w.Step()
	f, s := w.Counts()
	if s != 1 || f != 1 {
		t.Fatalf("got %d fish, %d sharks; want 1, 1", f, s)
	}
}

func BenchmarkStep(b *testing.B) {
	for _, workers := range []int{1, 2, 4, 8} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			w, err := New(Config{Width: 900, Height: 600, Fish: 3000, Sharks: 2000,
				FishBreed: 100, SharkBreed: 150, Starve: 150, Workers: workers, Seed: 1})
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.Step()
			}
		})
	}
}

// Two sharks next to the same fish: only one of them may eat it.
func TestFishFeedsOnlyOneShark(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		w, _ := New(Config{Width: 3, Height: 1, FishBreed: 1 << 30, SharkBreed: 1 << 30, Starve: 10, Workers: 1, Seed: seed})
		w.cur[0].Store(&Creature{Species: Shark, Energy: 5})
		w.cur[1].Store(&Creature{Species: Fish})
		w.cur[2].Store(&Creature{Species: Shark, Energy: 5})
		w.Step()
		var energies []int
		for i := range w.cur {
			if c := w.cur[i].Load(); c != nil {
				if c.Species == Fish {
					t.Fatalf("seed %d: fish survived next to two sharks", seed)
				}
				energies = append(energies, c.Energy)
			}
		}
		if len(energies) != 2 || energies[0]+energies[1] != 10+4 {
			t.Fatalf("seed %d: shark energies %v, want one fed (10) and one not (4)", seed, energies)
		}
	}
}
