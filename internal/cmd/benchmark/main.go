// Command benchmark measures the solver on synthetic houses with known coordinates. It is a tool for development and
// not part of a release.
//
//	go run ./internal/cmd/benchmark -conditions lived-in -profiles normal,full -houses 40
//	go run ./internal/cmd/benchmark -advice -houses 12
//	go run ./internal/cmd/benchmark -repeat -houses 60 -first-seed 20000
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/synth"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	houses := flag.Int("houses", 40, "number of houses")
	first := flag.Int("first-seed", 0, "seed of the first house; develop on seeds from 10000, accept on 0 to 199")
	mistakes := flag.Int("mistakes", 5, "wrong values per house, one at a time")
	profiles := flag.String("profiles", strings.Join(synth.ProfileNames(), ","), "comma separated")
	conditions := flag.String("conditions", strings.Join(slices.Sorted(maps.Keys(synth.Conditions)), ","), "comma separated")
	advice := flag.Bool("advice", false, "compare the advised order of measurements with a random one instead")
	repeat := flag.Bool("repeat", false, "say how often the measurement to repeat first is the wrong one, in single rooms and in houses, instead")
	flag.Parse()
	if *houses < 1 {
		return fmt.Errorf("-houses has to be at least 1")
	}
	out := json.NewEncoder(os.Stdout)
	if *advice {
		return follow(ctx, out, *first, *houses)
	}
	if *repeat {
		return repeatFirst(ctx, out, *first, *houses)
	}
	for _, condition := range strings.Split(*conditions, ",") {
		for _, profile := range strings.Split(*profiles, ",") {
			start := time.Now()
			results, err := synth.Each(ctx, *first, *houses, func(ctx context.Context, seed uint64) (*synth.Result, error) {
				return synth.Run(ctx, profile, condition, seed, *mistakes)
			})
			if err != nil {
				return fmt.Errorf("%s, %s: %w", condition, profile, err)
			}
			err = out.Encode(struct {
				Condition string        `json:"condition"`
				Profile   string        `json:"profile"`
				FirstSeed int           `json:"first_seed"`
				Seconds   int           `json:"seconds"`
				Result    synth.Summary `json:"result"`
			}{condition, profile, *first, int(time.Since(start).Seconds()), synth.Summarise(results)})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// repeatFirst counts how often what somebody is asked to measure again contains the wrong value: in 30 rooms per house
// with one wrong value each, and in houses with 15 each, one at a time.
func repeatFirst(ctx context.Context, out *json.Encoder, first, houses int) error {
	write := func(where, kind string, guesses []synth.Guess) error {
		return out.Encode(struct {
			Where  string      `json:"where"`
			Kind   string      `json:"mistake"`
			Result synth.Tally `json:"result"`
		}{where, kind, synth.Count(guesses)})
	}
	for _, x := range []struct {
		name  string
		askew float64
	}{{"rooms, one in five not square", 0.2}, {"rooms, none square", 1}} {
		blames, err := synth.Each(ctx, first*30, houses*30, func(ctx context.Context, seed uint64) (*synth.Blame, error) { return synth.Room(ctx, seed, x.askew) })
		if err != nil {
			return err
		}
		var all []synth.Guess
		for _, b := range blames {
			all = append(all, b.Guess)
		}
		if err := write(x.name, "all", all); err != nil {
			return err
		}
	}
	var all []synth.Guess
	kinds := map[string][]synth.Guess{}
	for _, condition := range []string{"empty", "lived-in"} {
		for _, profile := range []string{"normal", "full"} {
			results, err := synth.Each(ctx, first, houses, func(ctx context.Context, seed uint64) (*synth.Result, error) {
				return synth.Run(ctx, profile, condition, seed, 3*len(synth.Mistakes))
			})
			if err != nil {
				return err
			}
			for _, r := range results {
				for _, m := range r.Mistakes {
					all, kinds[m.Kind] = append(all, m.Guess), append(kinds[m.Kind], m.Guess)
				}
			}
		}
	}
	for _, kind := range synth.Mistakes {
		if err := write("houses", kind, kinds[kind]); err != nil {
			return err
		}
	}
	return write("houses", "all", all)
}

func follow(ctx context.Context, out *json.Encoder, first, houses int) error {
	const most = 100
	for _, order := range []string{"advised", "random"} {
		results, err := synth.Each(ctx, first, houses, func(ctx context.Context, seed uint64) ([]float64, error) {
			return synth.Follow(ctx, seed, order == "advised", most)
		})
		if err != nil {
			return err
		}
		means := make([]float64, len(results[0]))
		for i := range means {
			errors := make([]float64, len(results))
			for k, r := range results {
				errors[k] = r[i]
			}
			means[i] = float64(int(synth.RMS(errors)*10+0.5)) / 10
		}
		err = out.Encode(struct {
			Order     string    `json:"order"`
			FirstSeed int       `json:"first_seed"`
			Houses    int       `json:"houses"`
			Storey    []float64 `json:"storey_rms_after_every_10_values"`
		}{order, first, houses, means})
		if err != nil {
			return err
		}
	}
	return nil
}
