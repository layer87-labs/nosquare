package radio

import (
	"slices"
	"testing"
)

// corridor is a row of rooms of 5 m along x with walls between them; the device stands in the first.
func corridor(kinds ...string) *Level {
	l := &Level{ID: "s-a", Devices: []Device{{ID: "n-a", At: Place{2500, 2500, 1000}, Radiated: map[string]float64{"wlan_24": 20}}}}
	for i := range len(kinds) + 1 {
		x := float64(i) * 5000
		l.Rooms = append(l.Rooms, Room{Ring: [][2]float64{{x, 0}, {x + 4900, 0}, {x + 4900, 5000}, {x, 5000}}})
		if i < len(kinds) {
			l.Barriers = append(l.Barriers, Barrier{ID: "w-" + string(rune('a'+i)), Group: kinds[i], Thickness: 100, Parts: []Part{box(x+4900, 0, x+5000, 5000, 0, 2500)}})
		}
	}
	return l
}

// readings are what a device would show if the walls took this much, and everything else were as computed.
func readings(t *testing.T, l *Level, truth map[string]float64, shift float64, places ...[2]float64) []Measured {
	t.Helper()
	var result []Measured
	for i, p := range places {
		ways, err := l.WaysTo(Question{Band: band(t, "wlan_24"), Losses: truth, Height: 1000}, p[0], p[1])
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, Measured{ID: string(rune('a' + i)), Device: "n-a", X: p[0], Y: p[1], Height: 1000, Signal: ways[0].Signal + shift})
	}
	return result
}

func calibrated(t *testing.T, l *Level, entered map[string]float64, m []Measured) *Calibration {
	t.Helper()
	c, err := l.Calibrate(t.Context(), Question{Band: band(t, "wlan_24"), Losses: entered, Height: 1000}, m)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAKindOfWallIsCorrected(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	places := [][2]float64{{6000, 1000}, {7500, 2500}, {11000, 2000}, {12500, 4000}}
	c := calibrated(t, l, entered, readings(t, l, map[string]float64{"wall/light": 7}, 0, places...))
	if len(c.Fits) != 1 {
		t.Fatalf("%+v", c)
	}
	f := c.Fits[0]
	near(t, "loss", f.Loss, 7, 0.1)
	if f.Values != 4 || f.Barriers != 2 || *f.Entered != 4 || f.AtLimit {
		t.Errorf("%+v", f)
	}
	if entered["wall/light"] != 4 || c.Correct(Question{Losses: entered}).Losses["wall/light"] != f.Loss {
		t.Error("what was entered has to stay beside the correction")
	}
	near(t, "difference before", *c.Before, 4.5, 0.1) // 3 dB behind one wall, 6 behind two
	near(t, "difference after", *c.After, 0, 0.11)
}

func TestFewValuesChangeNothing(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	truth := map[string]float64{"wall/light": 7}
	two := calibrated(t, l, entered, readings(t, l, truth, 0, [2]float64{6000, 1000}, [2]float64{12000, 1000}))
	same := calibrated(t, l, entered, readings(t, l, truth, 0, [2]float64{6000, 1000}, [2]float64{6100, 1000}, [2]float64{12000, 1000}, [2]float64{12100, 1100}))
	oneWall := calibrated(t, l, entered, readings(t, l, truth, 0, [2]float64{6000, 1000}, [2]float64{7500, 1000}, [2]float64{8000, 4000}))
	for name, c := range map[string]*Calibration{"two values": two, "two places": same, "one wall of two": oneWall} {
		if c.Changed() {
			t.Errorf("%s: %+v", name, c.Fits)
		}
		if c.Before == nil {
			t.Errorf("%s: the difference is not told", name)
		}
	}
}

// A wall may take much more than somebody thought, but hardly much less: that would promise too much.
func TestACorrectionUpwardsHasALimit(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	places := [][2]float64{{6000, 1000}, {7500, 2500}, {11000, 2000}, {12500, 4000}}
	c := calibrated(t, l, map[string]float64{"wall/light": 4}, readings(t, l, map[string]float64{"wall/light": 30}, 0, places...))
	if c.Fits[0].Loss != 30 || c.Fits[0].AtLimit || c.Less != 0 {
		t.Errorf("less arrives, and the map does not follow: %+v", c)
	}
	c = calibrated(t, l, map[string]float64{"wall/light": 30}, readings(t, l, map[string]float64{"wall/light": 5}, 0, places...))
	if c.Fits[0].Loss != 20 || !c.Fits[0].AtLimit {
		t.Errorf("%+v", c.Fits[0])
	}
	c = calibrated(t, l, nil, readings(t, l, map[string]float64{"wall/light": 30}, 0, places...))
	near(t, "nobody had entered one", c.Fits[0].Loss, 30, 0.1)
}

func TestClearSightMakesOnlyTheMeasuredDeviceStronger(t *testing.T) {
	places := [][2]float64{{1000, 1000}, {4000, 1000}, {4000, 4000}, {6000, 1000}, {7500, 2500}, {11000, 2000}, {12500, 4000}}
	entered := map[string]float64{"wall/light": 8}
	signal := func(l *Level, q Question) map[string]float64 {
		t.Helper()
		ways, err := l.WaysTo(q, 8000, 2500)
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]float64{}
		for _, w := range ways {
			result[l.Devices[w.Device].ID] = w.Signal
		}
		return result
	}
	for shift, others := range map[float64]float64{8: 0, 25: 0, -25: -25} {
		l := corridor("wall/light", "wall/light")
		m := readings(t, l, map[string]float64{"wall/light": 4}, shift, places...)
		l.Devices = append(l.Devices, Device{ID: "n-other", At: Place{2500, 2500, 1000}, Radiated: map[string]float64{"wlan_24": 20}},
			Device{ID: "n-plan", Planned: true, At: Place{2500, 2500, 1000}, Radiated: map[string]float64{"wlan_24": 20}})
		q := Question{Band: band(t, "wlan_24"), Losses: entered, Height: 1000}
		c := calibrated(t, l, entered, m)
		before, after := signal(l, q), signal(l, c.Correct(q))
		near(t, "the measured device", after["n-a"]-before["n-a"], min(10, shift)+4, 0.2)
		for _, id := range []string{"n-other", "n-plan"} {
			near(t, id, after[id]-before[id], others, 0.2)
		}
	}
}

// Whoever stands still and reads ten times has still measured one place.
func TestManyValuesAtOnePlaceCountAsOne(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered, truth := map[string]float64{"wall/light": 4}, map[string]float64{"wall/light": 7}
	m := readings(t, l, truth, 0, [2]float64{6000, 1000}, [2]float64{7500, 2500}, [2]float64{11000, 2000}, [2]float64{12500, 4000})
	for range 10 {
		m = append(m, readings(t, l, map[string]float64{"wall/light": 25}, 0, [2]float64{8500, 4500})...)
	}
	c := calibrated(t, l, entered, m)
	near(t, "loss", c.Fits[0].Loss, 7, 0.1)
	if c.Fits[0].Values != 5 {
		t.Errorf("%d places", c.Fits[0].Values)
	}
	near(t, "typical difference", *c.Before, 6, 0.1)
	near(t, "largest difference", *c.MostBefore, 21, 0.1)
	near(t, "typical difference after", *c.After, 0, 0.11)
	near(t, "largest difference after", *c.MostAfter, 18, 0.11)
}

func TestLessThanTheMapShowsIsSaid(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	if c := calibrated(t, l, entered, readings(t, l, entered, -9, [2]float64{6000, 1000}, [2]float64{6100, 1000})); c.Less != 9 || c.Changed() {
		t.Errorf("%+v", c)
	}
	if c := calibrated(t, l, entered, readings(t, l, entered, 9, [2]float64{6000, 1000}, [2]float64{6100, 1000})); c.Less != 0 {
		t.Errorf("%+v", c)
	}
}

// Of a kind nobody knows anything about, one wall says more than nothing.
func TestThreePlacesBehindOneWallAreEnoughWhereNobodyKnowsAnything(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	c := calibrated(t, l, nil, readings(t, l, map[string]float64{"wall/light": 7}, 0, [2]float64{6000, 1000}, [2]float64{7500, 1000}, [2]float64{8000, 4000}))
	if len(c.Fits) != 1 || c.Fits[0].Loss != 7 {
		t.Errorf("%+v", c.Fits)
	}
}

func TestClearSightCorrectsTheDevice(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	truth := map[string]float64{"wall/light": 4}
	places := [][2]float64{{1000, 1000}, {4000, 1000}, {4000, 4000}, {6000, 1000}, {7500, 2500}, {11000, 2000}, {12500, 4000}}
	c := calibrated(t, l, truth, readings(t, l, truth, -6, places...))
	near(t, "offset", c.Offsets["n-a"], -6, 0.1)
	near(t, "the walls are not blamed", c.Fits[0].Loss, 4, 0.11)
}

// Two kinds that only occur together on a way cannot be told apart, so none is changed.
func TestWhatCannotBeToldApartStays(t *testing.T) {
	l := corridor("wall/a", "wall/b")
	entered := map[string]float64{"wall/a": 3, "wall/b": 3}
	c := calibrated(t, l, entered, readings(t, l, map[string]float64{"wall/a": 3, "wall/b": 9}, 0, [2]float64{11000, 1000}, [2]float64{12500, 2500}, [2]float64{13500, 4000}))
	if len(c.Fits) != 0 {
		t.Errorf("%+v", c.Fits)
	}
}

func TestAWallThatTakesMuchMoreIsNamed(t *testing.T) {
	l := corridor("wall/light", "wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	truth := map[string]float64{"wall/light": 4, "w-b": 22}
	m := readings(t, l, truth, 0, [2]float64{6000, 1000}, [2]float64{7500, 2500}, [2]float64{8500, 4000}, [2]float64{11000, 2000}, [2]float64{12500, 4000})
	c := calibrated(t, l, entered, m)
	if len(c.Odd) != 1 || !slices.Equal(c.Odd[0].Barriers, []string{"w-b"}) || c.Odd[0].Values != 2 {
		t.Fatalf("%+v", c.Odd)
	}
	near(t, "extra", c.Odd[0].Extra, 18, 0.1)
	again := append(slices.Clone(m[:3]), m[3], m[3], m[3])
	if odd := calibrated(t, l, entered, again).Odd; len(odd) != 1 || odd[0].Values != 1 {
		t.Errorf("read three times at one place: %+v", odd)
	}
	if c.Fits[0].Loss != 4 {
		t.Errorf("one wall changed all others: %+v", c.Fits)
	}
	// with one value behind two more walls nobody can say which of them it is
	c = calibrated(t, l, entered, append(m[:3:3], readings(t, l, truth, 0, [2]float64{16000, 2000})...))
	if len(c.Odd) != 1 || !slices.Equal(c.Odd[0].Barriers, []string{"w-b", "w-c"}) {
		t.Errorf("%+v", c.Odd)
	}
}

func TestValuesThatTakeNoPartSayWhy(t *testing.T) {
	l := corridor("wall/light")
	l.Devices = append(l.Devices, Device{ID: "n-silent"})
	c := calibrated(t, l, nil, []Measured{{ID: "1", Device: "n-gone", Signal: -50}, {ID: "2", Device: "n-silent", Signal: -50}, {ID: "3", Device: "n-a", X: 8000, Y: 2500, Height: 1000, Signal: -50}})
	if c.Values[0].Problem != "device" || c.Values[1].Problem != "silent" || c.Values[2].Problem != "" || c.Values[2].Expected != nil {
		t.Errorf("%+v", c.Values)
	}
}

// A correction that is further off at places it does not know than the estimate without it makes the map worse.
func TestACorrectionThatFitsWorseIsDropped(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	m := readings(t, l, entered, 0, [2]float64{1000, 1000}, [2]float64{4000, 1000}, [2]float64{4000, 4000},
		[2]float64{6000, 1000}, [2]float64{7500, 2500}, [2]float64{8500, 4000}, [2]float64{11000, 2000})
	m[4].Signal -= 20
	m[6].Signal -= 52
	c := calibrated(t, l, entered, m)
	if !c.Dropped || c.Changed() || c.After == nil || *c.After <= *c.Before {
		t.Fatalf("%+v", c)
	}
	if got := c.Correct(Question{Losses: entered}).Losses["wall/light"]; got != 4 {
		t.Errorf("the map takes %v dB", got)
	}
	if *c.Values[4].Adjusted != *c.Values[4].Expected {
		t.Error("the values are compared with a map nobody sees")
	}
}

// Many values are examined too, in fewer steps.
func TestManyValuesAreExaminedToo(t *testing.T) {
	l := corridor("wall/light", "wall/light")
	entered := map[string]float64{"wall/light": 4}
	var places [][2]float64
	for i := range mostLeftOut + 10 {
		places = append(places, [2]float64{500 + float64(i%4)*1100, 500 + float64(i/4%4)*1100})
	}
	c := calibrated(t, l, entered, readings(t, l, entered, -6, places...))
	if c.After == nil || c.Dropped {
		t.Fatalf("%+v", c)
	}
	near(t, "after", *c.After, 0, 0.11)
}
