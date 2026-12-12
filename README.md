# Wa-Tor in Go

**A parallel predator–prey simulation: fish and sharks on a toroidal world, updated by many goroutines at once with lock-free compare-and-swap instead of mutexes.**

[![CI](https://github.com/Cys0ng/wator-go/actions/workflows/ci.yml/badge.svg)](https://github.com/Cys0ng/wator-go/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
![Ebiten](https://img.shields.io/badge/rendering-Ebiten-ff6f61)

<p align="center">
  <img src="docs/demo.gif" alt="Wa-Tor simulation: one full predator-prey cycle" width="720">
</p>

Wa-Tor is A. K. Dewdney's 1984 ecosystem model: fish wander and multiply, sharks hunt fish to stay alive, and
the two populations oscillate. Every cell of a 900 × 600 world is updated every step, which makes it a good
playground for data-parallel design in Go.

## Parallel design

```mermaid
flowchart LR
    S[Step N] --> P[Split rows into<br/>one strip per worker]
    P --> W1[worker 1] & W2[worker 2] & Wn[worker n]
    W1 & W2 & Wn -->|"CAS(nil → creature)"| N[(next grid)]
    N --> J[WaitGroup join]
    J --> X[Swap buffers,<br/>clear in parallel]
    X -.->|phase 1: fish<br/>phase 2: sharks| P
    X --> S2[Step N+1]
```

- **Double buffering.** Workers only *read* the current grid and only *write* the next one, so reading needs no
  synchronisation at all.
- **Strip partitioning.** The grid is cut into horizontal strips, one goroutine each (fork–join with
  `sync.WaitGroup`). Strips are contiguous in memory, which keeps each worker cache-friendly.
- **Lock-free conflict resolution.** Creatures at a strip edge can target the same cell as a creature owned by
  another worker. Every write is an atomic `CompareAndSwap(nil, creature)` on the target cell: the first
  claimant wins and the loser tries its next direction. No mutexes, and a creature can never be lost or
  duplicated, which the tests check under the race detector with up to 40 workers.
- **Two phases per step.** Fish move first; then sharks hunt against the fish's new positions. A shark eats by
  atomically emptying the fish's cell, so one fish feeds exactly one shark.
- **Conflict-free colour classes.** Within a phase, cells are updated in five classes, `(x + 2y) mod 5`, with a
  barrier between classes. Two cells of one class are at least three steps apart, so they can never compete for
  the same target cell; conflicts only happen between classes, and all workers resolve them in the same random
  class order. A plain row-by-row sweep lets earlier rows win every conflict, which draws horizontal streaks
  (even single-threaded) and flips priority at every strip boundary. The colouring alternates with its mirror
  image `(x + 3y) mod 5` so it leaves no diagonal texture either.
- **Per-worker RNGs.** `math/rand`'s global source is locked internally, so each worker gets its own seeded
  generator.

All of this lives in [`internal/sim`](internal/sim/world.go) (no graphics dependency); the window and the
benchmark CLI are in [`cmd/wator`](cmd/wator).

## Performance

2,000 steps on a 900 × 600 world with 3,000 fish and 2,000 sharks, headless (`-benchmark`), mean of 3 runs on a
4-core Linux VM:

| Workers | Time | Speed-up |
| ---: | ---: | ---: |
| 1 | 32.7 s | 1.00× |
| 2 | 19.2 s | 1.70× |
| 4 | 15.2 s | 2.15× |

Scaling falls short of linear for two reasons: a step is mostly memory traffic (passes over 540,000 cells, many
of them empty) rather than computation, so workers compete for memory bandwidth; and each step has 13 barriers
(five colour classes per species plus copy and clear passes), which is the price of artefact-free updates. Earlier measurements of
the original version on an 8-thread machine reached 4.68× at 8 threads.

Reproduce:

```bash
go run ./cmd/wator -benchmark -threads 4 -chronons 2000
go test -run '^$' -bench . ./internal/sim     # BenchmarkStep for 1, 2, 4, 8 workers
```

## Run it

Requires Go 1.25+. On Linux, install Ebiten's [system dependencies](https://ebitengine.org/en/documents/install.html) first.

```bash
go run ./cmd/wator                    # open the window
go run ./cmd/wator -scale 2 -fish 8000 -sharks 1000
go run ./cmd/wator -gif docs/demo.gif -width 400 -height 250 -scale 2 -frames 150 -every 2   # record a GIF
```

| Flag | Meaning | Default |
| --- | --- | --- |
| `-fish`, `-sharks` | Initial populations | 3000, 2000 |
| `-fbreed`, `-sbreed` | Steps before a fish / shark can breed | 100, 150 |
| `-starve` | Steps a shark survives without eating | 150 |
| `-width`, `-height` | World size in cells | 900, 600 |
| `-threads` | Worker goroutines | number of CPUs |
| `-seed` | Random seed (0 = random) | 0 |
| `-scale` | Window pixels per cell | 1 |
| `-benchmark`, `-chronons` | Headless timing run and its length | off, 2000 |
| `-gif` | Record an animated GIF to this file instead of opening a window | off |
| `-frames`, `-every`, `-warmup`, `-fps` | GIF length, steps between frames, steps skipped before recording, playback speed | 200, 1, 100, 20 |

## Tests

```bash
go test -race ./...
```

They cover configuration validation, toroidal wrap-around, breeding and starvation rules, predation (including
one fish never feeding two sharks), and
conservation of creatures under concurrent updates for 1–40 workers.

## Project layout

```
cmd/wator/      CLI flags, benchmark mode, Ebiten window
internal/sim/   simulation engine and tests
docs/           demo recording
```

## Author

**Chengyan Song** · [GitHub](https://github.com/Cys0ng)

Released under the [GNU GPL v2](LICENSE).
