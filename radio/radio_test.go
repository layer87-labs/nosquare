package radio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"
)

func box(x0, y0, x1, y1, low, high float64) Part {
	return Part{Ring: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, Low: low, High: high}
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if math.Abs(got-want) > within {
		t.Errorf("%s: %v, expected %v", what, got, want)
	}
}

// two rooms of 10 x 10 m with a wall of 200 mm between them, and one device in the left one
func twoRooms() *Level {
	return &Level{ID: "s-a", Rooms: []Room{
		{ID: "r-left", Ring: [][2]float64{{0, 0}, {10000, 0}, {10000, 10000}, {0, 10000}}},
		{ID: "r-right", Ring: [][2]float64{{10200, 0}, {20200, 0}, {20200, 10000}, {10200, 10000}}}},
		Barriers: []Barrier{{ID: "w-mid", Group: "wall/brick", Thickness: 200, Parts: []Part{box(10000, 0, 10200, 10000, 0, 2500)}}},
		Devices:  []Device{{ID: "n-a", At: Place{5000, 5000, 1000}, Radiated: map[string]float64{"wlan_24": 20, "wlan_5": 20}}}}
}

func band(t *testing.T, id string) Band {
	t.Helper()
	b, ok := BandOf(id)
	if !ok {
		t.Fatal(id)
	}
	return b
}

// The numbers follow from Rec. ITU-R P.525, 32.4 + 20 log f (MHz) + 20 log d (km), worked out by hand.
func TestFreeSpaceFollowsThePublishedFormula(t *testing.T) {
	near(t, "2400 MHz, 10 m", FreeSpace(10_000, 2400), 60.0, 0.06)
	near(t, "2400 MHz, 100 m", FreeSpace(100_000, 2400), 80.0, 0.06)
	near(t, "5000 MHz, 1 m", FreeSpace(1000, 5000), 46.4, 0.06)
	near(t, "twice as far", FreeSpace(20_000, 5500)-FreeSpace(10_000, 5500), 6.02, 0.01)
	if FreeSpace(10, 2400) != FreeSpace(1000, 2400) {
		t.Error("nearer than a metre nothing may get stronger")
	}
}

func TestWallsOnTheWayTakeTheirLoss(t *testing.T) {
	l := twoRooms()
	q := Question{Band: band(t, "wlan_24"), Height: 1000, Losses: map[string]float64{"wall/brick": 8}}
	ways, err := l.WaysTo(q, 15000, 5000)
	if err != nil {
		t.Fatal(err)
	}
	// 10 m at 2442 MHz: 32.45 + 67.75 - 40 = 60.2; 20 - 60.2 - 8
	near(t, "behind the wall", ways[0].Signal, -48.2, 0.051)
	if !reflect.DeepEqual(ways[0].Barriers, []int{0}) || len(ways[0].Unknown) != 0 {
		t.Errorf("%+v", ways[0])
	}
	q.Losses["w-mid"] = 20 // a loss of this very wall counts before that of its kind
	ways, _ = l.WaysTo(q, 15000, 5000)
	near(t, "with its own loss", ways[0].Signal, -60.2, 0.051)
	ways, _ = l.WaysTo(q, 9000, 5000)
	if len(ways[0].Barriers) != 0 {
		t.Error("no wall lies in front of the wall")
	}
}

func TestHeightsAndFloors(t *testing.T) {
	l := twoRooms()
	l.Barriers = append(l.Barriers, Barrier{ID: "slab/s-b", Group: "slab/s-b", Thickness: 250, Parts: []Part{box(0, 0, 20200, 10000, 2500, 2750)}})
	l.Devices = append(l.Devices, Device{ID: "n-up", At: Place{5000, 5000, 5000}, Radiated: map[string]float64{"wlan_24": 20}})
	q := Question{Band: band(t, "wlan_24"), Height: 1000, Losses: map[string]float64{"slab/s-b": 15}}
	ways, _ := l.WaysTo(q, 5000, 5000) // straight down, 4 m: 32.45 + 67.75 - 47.96 = 52.25
	i := slices.IndexFunc(ways, func(w Way) bool { return w.Device == 1 })
	near(t, "through the floor", ways[i].Signal, 20-52.25-15, 0.051)
	// from above over the wall, which ends under the floor: at x = 10.1 m the way is 3 m high
	l.Devices[1].At = Place{9000, 5000, 5000}
	l.prepared = false
	ways, _ = l.WaysTo(q, 11000, 5000)
	i = slices.IndexFunc(ways, func(w Way) bool { return w.Device == 1 })
	if !reflect.DeepEqual(ways[i].Barriers, []int{1}) {
		t.Errorf("crossed %v, expected only the floor", ways[i].Barriers)
	}
}

func TestACornerCutIsNoWall(t *testing.T) {
	l := &Level{Devices: []Device{{ID: "n-a"}}, Barriers: []Barrier{{ID: "w", Thickness: 200, Parts: []Part{box(0, 0, 200, 5000, 0, 2500)}}}}
	l.prepare()
	for _, c := range []struct {
		y    float64
		want bool
	}{{150, true}, {50, false}, {-150, false}} { // the way falls at 45 degrees and leaves through the end of the wall
		p, q := Place{0 - 1000, c.y + 1000, 1000}, Place{1000, c.y - 1000, 1000}
		l.Devices[0].At = p
		if w := l.way(&Question{}, 0, q, l.all()); (len(w.Barriers) == 1) != c.want {
			t.Errorf("entering at %v: expected %v", c.y, c.want)
		}
	}
}

func TestAnUnknownWallStaysUnknown(t *testing.T) {
	l := twoRooms()
	c, err := l.Estimate(t.Context(), Question{Band: band(t, "wlan_24"), Height: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if c.Rooms[0].Good != 1 || c.Rooms[1].Unknown != 1 || c.Shares.Unknown != 0.5 {
		t.Errorf("%+v", c.Rooms)
	}
	if !reflect.DeepEqual(c.Missing, []Missing{{"wall/brick", 0.5}}) {
		t.Errorf("%+v", c.Missing)
	}
	// too weak even if the wall took nothing: that is certain
	l.Devices[0].Radiated["wlan_24"] = -30
	c, _ = l.Estimate(t.Context(), Question{Band: band(t, "wlan_24"), Height: 1000})
	if c.Rooms[1].None != 1 {
		t.Errorf("%+v", c.Rooms)
	}
}

func TestAKnownDeviceCountsBeforeAnUnknownWay(t *testing.T) {
	l := twoRooms()
	l.Devices = append(l.Devices, Device{ID: "n-b", At: Place{15000, 5000, 1000}, Radiated: map[string]float64{"wlan_24": 20}},
		Device{ID: "n-silent", At: Place{15000, 5000, 1000}})
	c, _ := l.Estimate(t.Context(), Question{Band: band(t, "wlan_24"), Height: 1000})
	if c.Shares.Good != 1 || c.Sending != 2 {
		t.Errorf("%+v, %d sending", c.Shares, c.Sending)
	}
	silent, _ := l.Estimate(t.Context(), Question{Band: band(t, "wlan_6"), Height: 1000})
	if silent.Sending != 0 || silent.Shares.None != 1 {
		t.Errorf("no data, and still %+v", silent.Shares)
	}
}

// big is an office of 60 x 30 m on three storeys with 60 devices.
func big() (*Level, Question) {
	l := &Level{ID: "s-1", Floor: 3500}
	losses := map[string]float64{"slab": 20, "wall": 5}
	for x := range 12 {
		for y := range 6 {
			a, b := float64(x)*5000, float64(y)*5000
			l.Rooms = append(l.Rooms, Room{ID: fmt.Sprint("r", x, y), Ring: [][2]float64{{a, b}, {a + 4900, b}, {a + 4900, b + 4900}, {a, b + 4900}}})
			for z := range 3 {
				h := float64(z) * 3500
				l.Barriers = append(l.Barriers, Barrier{ID: fmt.Sprint("v", x, y, z), Group: "wall", Thickness: 100, Parts: []Part{box(a+4900, b, a+5000, b+4900, h, h+3200)}},
					Barrier{ID: fmt.Sprint("h", x, y, z), Group: "wall", Thickness: 100, Parts: []Part{box(a, b+4900, a+5000, b+5000, h, h+3200)}})
			}
		}
	}
	for z := range 2 {
		h := float64(z+1) * 3500
		l.Barriers = append(l.Barriers, Barrier{ID: fmt.Sprint("slab", z), Group: "slab", Thickness: 300, Parts: []Part{box(0, 0, 60000, 30000, h-300, h)}})
	}
	for i := range 60 {
		l.Devices = append(l.Devices, Device{ID: fmt.Sprint("n", i), At: Place{float64(i%20)*3000 + 1100, float64(i%7)*4300 + 700, float64(i%3)*3500 + 2800}, Radiated: map[string]float64{"wlan_5": 20}})
	}
	b, _ := BandOf("wlan_5")
	return l, Question{Band: b, Height: 1000, Losses: losses}
}

func TestSameInputSameAnswerAndLimits(t *testing.T) {
	l, q := big()
	start := time.Now()
	first, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("one storey:", time.Since(start), len(first.Cells), "cells", first.Shares)
	again, q := big()
	second, _ := again.Estimate(t.Context(), q)
	if !reflect.DeepEqual(first, second) {
		t.Error("two runs differ")
	}
	// the last bits decide nothing
	moved, q := big()
	for i := range moved.Devices {
		for n := range 3 {
			moved.Devices[i].At[n] += 1e-10
		}
	}
	for i := range moved.Barriers {
		for k := range moved.Barriers[i].Parts {
			for n := range moved.Barriers[i].Parts[k].Ring {
				moved.Barriers[i].Parts[k].Ring[n][0] -= 1e-10
			}
		}
	}
	if third, _ := moved.Estimate(t.Context(), q); !reflect.DeepEqual(first, third) {
		t.Error("a ten-billionth of a millimetre changes the answer")
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.Estimate(gone, q); !errors.Is(err, context.Canceled) {
		t.Errorf("not stopped: %v", err)
	}
	for range MaxDevices {
		l.Devices = append(l.Devices, l.Devices[0])
	}
	if _, err := l.Estimate(t.Context(), q); err == nil {
		t.Error("too many devices are accepted")
	}
	huge := &Level{Rooms: []Room{{Ring: [][2]float64{{0, 0}, {5e6, 0}, {5e6, 5e6}, {0, 5e6}}}}}
	if c, err := huge.Estimate(t.Context(), q); err != nil || len(c.Cells) > maxCells {
		t.Errorf("%v, %d cells", err, len(c.Cells))
	}
}

// Pruning must not lose a stronger device: every cell is compared with all ways to it.
func TestTheStrongestDeviceIsFound(t *testing.T) {
	l, q := big()
	c, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(c.Cells); i += 97 {
		if c.Cells[i].Class == Outside {
			continue
		}
		x, y := c.From[0]+(float64(i%c.Cols)+0.5)*c.Step, c.From[1]+(float64(i/c.Cols)+0.5)*c.Step
		ways, err := l.WaysTo(q, x, y)
		if err != nil {
			t.Fatal(err)
		}
		if ways[0].Signal != c.Cells[i].Signal {
			t.Fatalf("cell %d: %v, all ways give %v", i, c.Cells[i].Signal, ways[0].Signal)
		}
	}
}

// A repeater in the right room hears the left device through the wall and passes on no more than that.
func TestARepeaterPassesOnWhatItReceives(t *testing.T) {
	l := twoRooms()
	l.Devices = append(l.Devices, Device{ID: "n-r", At: Place{15000, 5000, 1000}, Repeats: true, Radiated: map[string]float64{"wlan_24": 20}})
	q := Question{Band: band(t, "wlan_24"), Height: 1000, Losses: map[string]float64{"wall/brick": 30}}
	up := l.Uplinks(q)
	if len(up) != 1 || up[0].From != 0 {
		t.Fatalf("%+v", up)
	}
	near(t, "what it receives", up[0].Signal, -70.2, 0.051) // 20 - 60.2 - 30
	c, _ := l.Estimate(t.Context(), q)
	if c.Rooms[1].Weak < 0.98 { // only close behind the wall the left device itself still counts
		t.Errorf("beside a repeater that receives little: %+v", c.Rooms[1])
	}
	delete(q.Losses, "wall/brick")
	if c, _ = l.Estimate(t.Context(), q); c.Rooms[1].Unknown != 1 || len(c.Missing) != 1 {
		t.Errorf("behind an unknown wall: %+v", c.Rooms[1])
	}
	l.Devices[0].Radiated = nil
	if c, _ = l.Estimate(t.Context(), q); c.Shares.None != 1 {
		t.Errorf("nobody sends to it: %+v", c.Shares)
	}
	l.Devices[1].Repeats = false // with a cable it does not matter
	if c, _ = l.Estimate(t.Context(), q); c.Rooms[1].Good != 1 {
		t.Errorf("%+v", c.Rooms[1])
	}
}

func TestPowerWithAndWithoutTheGainOfTheAntenna(t *testing.T) {
	props := func(meant string, gain any) map[string]any {
		return map[string]any{"net.wlan_5_power": 23.0, "net.wlan_5_gain": gain, "net.radio_power_is": meant}
	}
	for _, c := range []struct {
		name       string
		props      map[string]any
		want       float64
		cautious   bool
		incomplete int
	}{
		{"conducted", props("conducted", 5.0), 28, false, 0},
		{"with the gain in it", props("eirp", 5.0), 23, false, 0},
		{"nobody has said", props("", 5.0), 23, true, 0},
		{"nobody has said, a gain below zero", props("", -2.0), 21, true, 0},
		{"conducted, gain not known", props("conducted", nil), 0, false, 1},
	} {
		got, cautious, incomplete := Radiated(c.props)
		if got["wlan_5"] != c.want || cautious != c.cautious || len(incomplete) != c.incomplete || c.incomplete > 0 && len(got) > 0 {
			t.Errorf("%s: %v %v %v", c.name, got, cautious, incomplete)
		}
	}
}

// Beside the frame a way is partly in the wall and partly in the door, and in neither for half its thickness.
func TestAWayBesideTheFrameIsNotFree(t *testing.T) {
	l := &Level{Devices: []Device{{ID: "n-a", At: Place{0, 0, 1000}, Radiated: map[string]float64{"wlan_24": 20}}}, Barriers: []Barrier{
		{ID: "w-a", Group: "wall", Thickness: 100, Parts: []Part{box(1000, -2000, 1100, 1050, 0, 2500)}},
		{ID: "op-a", Host: "w-a", Group: "door", Thickness: 100, Parts: []Part{box(1000, 1050, 1100, 2000, 0, 2500)}}}}
	q := Question{Band: band(t, "wlan_24"), Losses: map[string]float64{"wall": 9, "door": 4}, Height: 1000}
	for y := 1900.0; y <= 2100; y += 10 {
		ways, err := l.WaysTo(q, 2000, y)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(ways[0].Barriers); n != 1 {
			t.Errorf("to %v: through %d", y, n)
		}
	}
}
