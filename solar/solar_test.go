package solar

import (
	"math"
	"testing"
	"time"
)

func near2(t *testing.T, what string, got, want, tolerance float64) {
	t.Helper()
	if !(math.Abs(got-want) <= tolerance) {
		t.Errorf("%s: %.3f, want %.3f", what, got, want)
	}
}

func TestPositionAsPublished(t *testing.T) {
	// I. Reda and A. Andreas, Solar Position Algorithm for Solar Radiation Applications, NREL/TP-560-34302: Golden,
	// Colorado, 17 October 2003, 12:30:30 at UTC-7. Zenith 50.11162° with 0.02° of refraction, azimuth 194.34024°.
	golden := Position(time.Date(2003, 10, 17, 19, 30, 30, 0, time.UTC), 39.742476, -105.1786)
	near2(t, "Golden, altitude", golden.Altitude, 90-50.11162, 0.03)
	near2(t, "Golden, azimuth", golden.Azimuth, 194.34024, 0.03)
	// J. Meeus, Astronomical Algorithms, example 25.a: 13 October 1992, 0 h: declination -7.785°, right ascension 198.381°
	declination, right := equatorial(float64(time.Date(1992, 10, 13, 0, 0, 0, 0, time.UTC).Unix())/86400 + 2440587.5 - 2451545)
	near2(t, "declination", declination, -7.785, 0.005)
	near2(t, "right ascension", math.Mod(right+360, 360), 198.381, 0.005)
	// J. A. Duffie and W. A. Beckman, Solar Engineering of Thermal Processes, example 1.6.2: latitude 43° north, by sun
	// time, with their declinations of -14° and 23.1°
	morning := at(43, -14, (9.5-12)*15)
	near2(t, "13 February 9:30, zenith", 90-morning.Altitude, 66.5, 0.1)
	near2(t, "13 February 9:30, azimuth", morning.Azimuth, 180-40, 0.1)
	evening := at(43, 23.1, (18.5-12)*15)
	near2(t, "1 July 18:30, zenith", 90-evening.Altitude, 79.6, 0.1)
	near2(t, "1 July 18:30, azimuth", evening.Azimuth, 180+112, 0.1)
}

func TestNoonOnBothHalvesOfTheEarth(t *testing.T) {
	const tilt = 23.436 // of the axis of the earth
	for _, c := range []struct {
		latitude          float64
		day               int
		altitude, azimuth float64
	}{
		{51, 172, 90 - 51 + tilt, 180}, {51, 355, 90 - 51 - tilt, 180}, {51, 79, 90 - 51, 180}, {-34, 355, 90 - 34 + tilt, 0}, {-34, 172, 90 - 34 - tilt, 0},
	} {
		noon := AtHour(c.day, 12, c.latitude)
		near2(t, "altitude", noon.Altitude, c.altitude, 0.2)
		near2(t, "azimuth", math.Mod(noon.Azimuth+1, 360), math.Mod(c.azimuth+1, 360), 0.2)
	}
}

// box stands on the ground.
func box(x0, y0, x1, y1, height float64) Body {
	p := func(x, y, z float64) Vector { return Vector{x, y, z} }
	a, b, c, d := p(x0, y0, 0), p(x1, y0, 0), p(x1, y1, 0), p(x0, y1, 0)
	e, f, g, h := p(x0, y0, height), p(x1, y0, height), p(x1, y1, height), p(x0, y1, height)
	var body Body
	for _, q := range [][4]Vector{{a, b, f, e}, {b, c, g, f}, {c, d, h, g}, {d, a, e, h}, {e, f, g, h}} {
		body.Triangles = append(body.Triangles, [3]Vector{q[0], q[1], q[2]}, [3]Vector{q[0], q[2], q[3]})
	}
	return body
}

func flat(x, y float64) Panel {
	return Panel{{x, y, 0}, {x + 10, y, 0}, {x + 10, y + 10, 0}, {x, y + 10, 0}}
}

// A wall of 3 m that runs from west to east, y points north. By hand: at noon its shadow reaches 3 m / tan(altitude) to the
// north, and at 51° north that is 3 / tan(39°) = 3.70 m in March and 3 / tan(15.56°) = 10.77 m in December.
func TestShadowOfAWallByHand(t *testing.T) {
	wall := box(-100_000, -200, 100_000, 0, 3000)
	for _, c := range []struct {
		day   int
		reach float64
	}{{79, 3705}, {355, 10770}, {172, 3000 / math.Tan((39+23.436)*math.Pi/180)}} {
		s := Scene{Latitude: 51, North: 90, Panels: []Panel{flat(0, c.reach-150), flat(0, c.reach+150)}, Bodies: []Body{wall}}
		got := newTracer(s).shaded(s.towards(AtHour(c.day, 12, 51)))
		if got[0] != 1 || got[1] != 0 {
			t.Errorf("day %d: just inside %v, just outside %v", c.day, got[0], got[1])
		}
	}
	// at another hour the shadow goes to the side: 9 o'clock in March, the sun in the south-east, the shadow in the north-west
	sun := AtHour(79, 9, 51)
	reach := 3000 / math.Tan(sun.Altitude*degree)
	post := box(-100, -100, 100, 100, 3000)
	turn := (sun.Azimuth + 180) * degree
	x, y := 0.9*reach*math.Sin(turn), 0.9*reach*math.Cos(turn)
	if x > 0 || y < 0 {
		t.Fatalf("the shadow falls to %.0f, %.0f", x, y)
	}
	s := Scene{Latitude: 51, North: 90, Panels: []Panel{flat(x, y), flat(-x, y)}, Bodies: []Body{post}}
	if got := newTracer(s).shaded(s.towards(sun)); got[0] != 1 || got[1] != 0 {
		t.Errorf("the shadow of a post: %v", got)
	}
	// the same with north turned to the x axis
	s = Scene{Latitude: 51, North: 0, Panels: []Panel{flat(y, -x), flat(y, x)}, Bodies: []Body{post}}
	if got := newTracer(s).shaded(s.towards(sun)); got[0] != 1 || got[1] != 0 {
		t.Errorf("the shadow of a post with another north: %v", got)
	}
}

func TestCrownOfATree(t *testing.T) {
	crown := Body{Middle: Vector{0, -5000, 5000}, Radius: Vector{1000, 1000, 1000}}
	s := Scene{Latitude: 51, North: 90, Panels: []Panel{flat(0, 0), flat(0, 1500), flat(1200, 0)}, Bodies: []Body{crown}}
	// the sun at 45° in the south
	if got := newTracer(s).shaded(s.towards(Sun{45, 180})); got[0] != 1 || got[1] != 0 || got[2] != 0 {
		t.Errorf("%v", got)
	}
	// the crown lies behind
	if got := newTracer(s).shaded(s.towards(Sun{45, 0})); got[0] != 0 {
		t.Errorf("%v", got)
	}
}

func TestAYear(t *testing.T) {
	open := Scene{Latitude: 51, North: 90, Panels: []Panel{flat(0, 0)}}
	r, err := Shade(t.Context(), open, nil)
	if err != nil || r.Total != 0 || r.Hours[0][12-FirstHour] != 0 || !math.IsNaN(r.Hours[0][0]) || r.Hours[2][0] != 0 {
		t.Errorf("%v %+v: at five the sun is up in June and not in December", err, r)
	}
	// a wall in the south that hides the whole sky up to 39°: nothing from the end of September to March, much in June
	open.Bodies = []Body{box(-1_000_000, -200, 1_000_000, -100, 100*math.Tan(39*degree)+1)}
	if r, _ = Shade(t.Context(), open, nil); r.Hours[0][12-FirstHour] != 1 || r.Hours[2][12-FirstHour] != 0 || r.Total <= 0.2 || r.Total >= 0.6 || r.Total != r.Lost[0] {
		t.Errorf("%+v", r)
	}
	// all around: nothing is left
	open.Bodies = []Body{box(-100, -100, 100, 100, 1000)}
	if r, _ = Shade(t.Context(), open, nil); r.Total != 1 {
		t.Errorf("%+v", r)
	}
}

func TestTooMuchToFollowIsRefused(t *testing.T) {
	s := Scene{Latitude: 51, North: 90}
	for i := range 3000 {
		s.Panels = append(s.Panels, flat(float64(i%60)*1000, float64(i/60)*1000))
	}
	body := box(-1e6, -1e6, 1e6, 1e6, -1) // below the panels, but never far
	for range 8 {
		body.Triangles = append(body.Triangles, body.Triangles...)
	}
	s.Bodies = []Body{body}
	start := time.Now()
	var spent Effort
	if _, err := Shade(t.Context(), s, &spent); err == nil {
		t.Error("not refused")
	}
	if spent.tests > maxTests+2*len(body.Triangles)*9 {
		t.Errorf("went on to %d", spent.tests)
	}
	// nothing is left for another field, however small it is
	before := spent.tests
	if _, err := Shade(t.Context(), Scene{Latitude: 51, Panels: s.Panels[:1], Bodies: s.Bodies}, &spent); err == nil || spent.tests != before {
		t.Errorf("%v after %d", err, spent.tests-before)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("only after %v", took)
	}
}

// What takes far too much is given up after a small part of it, by a count that is the same on every computer. What can be
// followed is followed to the end.
func TestTooMuchIsSeenEarly(t *testing.T) {
	var panels []Panel
	for i := range 3000 {
		panels = append(panels, flat(float64(i%60)*1000, float64(i/60)*1000))
	}
	parts := func(body Body, times int) (many Body) {
		for range times {
			many.Triangles = append(many.Triangles, body.Triangles...)
		}
		return many
	}
	below := box(-1e6, -1e6, 1e6, 1e6, -1) // near for every place of the sun
	for _, c := range []struct {
		times    int
		followed bool
	}{{4, true}, {16, false}} {
		var spent Effort
		_, err := Shade(t.Context(), Scene{Latitude: 51, North: 90, Panels: panels, Bodies: []Body{parts(below, c.times)}}, &spent)
		if (err == nil) != c.followed {
			t.Errorf("%d times: %v", c.times, err)
		}
		if most := maxTests / 4; !c.followed && spent.tests > most {
			t.Errorf("%d times: given up after %d, not %d", c.times, spent.tests, most)
		}
	}
}

// A tower far away takes nearly all of its tests at a few places of the sun. The first of them must not look like all.
func TestAForecastNeverSaysFarTooMuch(t *testing.T) {
	const away = 1e5
	for around := 0.0; around < 360; around += 30 {
		for high := 3.0; high < 65; high += 12 {
			for _, size := range []float64{0.03, 0.1, 0.3, 1} {
				r, sin, cos := size*away, math.Sin(around*degree), math.Cos(around*degree)
				tower := box(-r, -r, r, r, 2*r)
				for i := range tower.Triangles {
					for k, p := range tower.Triangles[i] {
						tower.Triangles[i][k] = add(p, Vector{away * cos, away * sin, away*math.Tan(high*degree) - r})
					}
				}
				scene := Scene{Latitude: 51, North: 90, Panels: []Panel{flat(0, 0)}, Bodies: []Body{tower}}
				follow := newTracer(scene)
				var counts []int
				for _, m := range months {
					for hour := step / 2; hour < 24; hour += step {
						if sun := AtHour(m[0], hour, scene.Latitude); sun.Altitude > 0 {
							before := follow.tests
							follow.shaded(scene.towards(sun))
							counts = append(counts, follow.tests-before)
						}
					}
				}
				var f forecast
				for i := range counts {
					f.add(counts[i*scattered(len(counts))%len(counts)])
					if least := f.least(len(counts)); least > clearly*float64(follow.tests) {
						t.Fatalf("tower at %g and %g, %g wide: at least %g after %d places, and it is %d", around, high, size, least, i+1, follow.tests)
					}
				}
			}
		}
	}
}

func TestALittleShadeIsNotRoundedAway(t *testing.T) {
	for share, want := range map[float64]float64{0: 0, 0.0001: 0.001, 0.0004: 0.001, 0.0016: 0.002, 1: 1} {
		if got := round(share); got != want {
			t.Errorf("%v becomes %v, want %v", share, got, want)
		}
	}
}
