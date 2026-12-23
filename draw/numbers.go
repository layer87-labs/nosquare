package draw

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// Numbers says how values are written: the decimal separator of the language, and a fixed rounding step in mm if one
// was asked for.
type Numbers struct {
	Separator string
	Precision float64 // 0: as precise as the value is known
}

func (n Numbers) step(step float64) float64 {
	if n.Precision > 0 {
		return n.Precision
	}
	return step
}

func (n Numbers) rounded(mm, step float64) int {
	step = n.step(step)
	return int(even(math.Floor(settled(mm/step)+0.5) * step))
}

var raised = []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")

func raise(digit int) string {
	if digit == 0 {
		return ""
	}
	return string(raised[digit])
}

// metres writes a dimension of a building: metres with two decimals, below one metre in cm; millimetres raised.
// 3625 is 3.62⁵, 885 is 88⁵.
func (n Numbers) metres(value, step float64) string {
	mm, sign := n.rounded(value, step), ""
	if mm < 0 {
		mm, sign = -mm, "-"
	}
	if mm >= 1000 {
		return fmt.Sprintf("%s%d%s%02d%s", sign, mm/1000, n.Separator, mm/10%100, raise(mm%10))
	}
	return fmt.Sprintf("%s%d%s", sign, mm/10, raise(mm%10))
}

// level writes a height relative to the datum, always in metres with a sign: +2.80, ±0.00, -0.25.
func (n Numbers) level(value, step float64) string {
	mm, sign := n.rounded(value, step), "+"
	if mm == 0 {
		sign = "±"
	} else if mm < 0 {
		mm, sign = -mm, "-"
	}
	return fmt.Sprintf("%s%d%s%02d%s", sign, mm/1000, n.Separator, mm/10%100, raise(mm%10))
}

func (n Numbers) decimal(value float64, digits int) string {
	return strings.Replace(strconv.FormatFloat(settled(value), 'f', digits, 64), ".", n.Separator, 1)
}

// row writes the dimensions between neighbouring places, rounded so that they add up to the rounded whole. The
// openings keep their width, which is written elsewhere too: the wall beside them takes up the rest.
func (n Numbers) row(places []float64, step float64, openings map[int]bool) []string {
	step = n.step(step)
	count := len(places) - 1
	spans, steps, order := make([]float64, count), make([]float64, count), make([]int, count)
	total, sum := 0.0, 0.0
	for i := range count {
		spans[i] = places[i+1] - places[i]
		steps[i] = math.Floor(settled(spans[i]/step) + 0.5)
		order[i] = i
		total += spans[i]
		sum += steps[i]
	}
	missing := math.Floor(settled(total/step)+0.5) - sum
	sign := -1.0
	if missing > 0 {
		sign = 1
	}
	// what lies closest to the next step gives way, of several the longest
	slices.SortStableFunc(order, func(a, b int) int {
		near := func(i int) float64 { return plane.R1(sign * (spans[i]/step - steps[i])) }
		if openings[a] != openings[b] {
			if openings[b] {
				return -1
			}
			return 1
		}
		if x, y := near(a), near(b); x != y {
			return compare(y, x)
		}
		return compare(plane.Round(spans[b], 3), plane.Round(spans[a], 3))
	})
	for _, i := range order[:int(math.Abs(missing))] {
		steps[i] += sign
	}
	result := make([]string, count)
	for i, s := range steps {
		result[i] = n.metres(s*step, 1)
	}
	return result
}

// settled is a computed number without its last bits. These differ between processors, some of which multiply and add
// in one step: 0.5 on one is 0.49999999999999994 on the next. So nothing may be compared, rounded to a coarser grid or
// put in order by them; that is done with settled numbers.
func settled(value float64) float64 { return plane.Round(value, 6) }

// even is the nearest whole number.
func even(value float64) float64 { return math.RoundToEven(settled(value)) }

func compare(a, b float64) int {
	switch a, b = settled(a), settled(b); {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// general writes a number as short as possible: 50, 12.5.
func general(value float64) string { return strconv.FormatFloat(plane.Round(value, 4), 'f', -1, 64) }
