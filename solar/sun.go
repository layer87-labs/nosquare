// Package solar knows where the sun stands and what lies in its way. It asks no service and knows no weather: its
// answers are about direct sun under a clear sky.
package solar

import (
	"math"
	"time"
)

const degree = math.Pi / 180

// Sun is a place in the sky, in degrees. Azimuth counts clockwise from north.
type Sun struct{ Altitude, Azimuth float64 }

// Position is where the sun stands above a place, as its middle is seen without the air in between. It follows the
// formulas of low accuracy in J. Meeus, Astronomical Algorithms (chapter 25), good for 0.01° between 1950 and 2050.
func Position(t time.Time, latitude, longitude float64) Sun {
	days := float64(t.UTC().Unix())/86400 + 2440587.5 - 2451545
	declination, right := equatorial(days)
	sidereal := 280.46061837 + 360.98564736629*days
	return at(latitude, declination, math.Mod(sidereal+longitude-right, 360))
}

// equatorial is the declination and the right ascension of the sun, days after noon of 1 January 2000.
func equatorial(days float64) (declination, right float64) {
	century := days / 36525
	mean := 280.46646 + 36000.76983*century
	anomaly := (357.52911 + 35999.05029*century) * degree
	centre := (1.914602-0.004817*century)*math.Sin(anomaly) + 0.019993*math.Sin(2*anomaly) + 0.000289*math.Sin(3*anomaly)
	node := (125.04 - 1934.136*century) * degree
	along := (mean + centre - 0.00569 - 0.00478*math.Sin(node)) * degree
	tilt := (23.439291 - 0.0130042*century + 0.00256*math.Cos(node)) * degree
	return math.Asin(math.Sin(tilt)*math.Sin(along)) / degree, math.Atan2(math.Cos(tilt)*math.Sin(along), math.Cos(along)) / degree
}

// at is the place in the sky for an hour angle: 0 when the sun is highest, 15 an hour later.
func at(latitude, declination, hour float64) Sun {
	sinL, cosL := math.Sincos(latitude * degree)
	sinD, cosD := math.Sincos(declination * degree)
	sinH, cosH := math.Sincos(hour * degree)
	return Sun{
		Altitude: math.Asin(max(-1, min(1, sinL*sinD+cosL*cosD*cosH))) / degree,
		Azimuth:  math.Mod(math.Atan2(-sinH*cosD, cosL*sinD-sinL*cosD*cosH)/degree+360, 360),
	}
}

// AtHour is where the sun stands on a day of the year at an hour of sun time: at 12 it is highest. The longitude does
// not matter for that.
func AtHour(day int, hour, latitude float64) Sun {
	return at(latitude, declinationOf(day), (hour-12)*15)
}

// declinationOf takes noon of the day in 2026, a year in the middle between two leap years; others differ by less than 0.3°.
func declinationOf(day int) float64 {
	const start = 9496 // noon of the day before 1 January 2026, in days after noon of 1 January 2000
	declination, _ := equatorial(float64(start + day))
	return declination
}

// strength is how much of the direct sun comes through a clear sky, by its altitude: 0.7 to the power of the way through
// the air to the power of 0.678 (A. B. Meinel and M. P. Meinel, Applied Solar Energy, 1976), the way after F. Kasten and
// A. T. Young (1989).
func strength(altitude float64) float64 {
	if altitude <= 0 {
		return 0
	}
	air := 1 / (math.Sin(altitude*degree) + 0.50572*math.Pow(altitude+6.07995, -1.6364))
	return math.Pow(0.7, math.Pow(air, 0.678))
}
