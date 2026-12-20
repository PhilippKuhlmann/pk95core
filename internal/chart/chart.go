// Package chart computes the geometry of the bar charts; the pages draw them as SVG.
package chart

import (
	"math"
	"strconv"
)

// Look is the size of a chart and how its bars are spaced.
type Look struct {
	Width, Height, Left float64
	Ticks               int     // about that many grid lines
	Gap, TightGap       float64 // between two bars; tight = when there are many
	Min                 float64 // thinnest bar
	Seam                bool    // a thin line between the parts of a bar
}

// Chart is what a page draws.
type Chart struct {
	Width, Height float64
	Left, Top     float64
	PlotHeight    float64
	Grid          []GridLine
	Bars          []Bar
	Labels        []Label

	slot, plotWidth float64
}

// GridLine is a grid line with its value.
type GridLine struct{ Y, Value float64 }

// Label stands below a bar.
type Label struct {
	X    float64
	Text string
}

// Bar is a stacked bar in its slot; the slot is the area for the pointer.
type Bar struct {
	SlotX, SlotWidth float64
	X, Width         float64
	Parts            []Part
}

// Part is one value of a bar; Key is its position in the values.
type Part struct {
	Key       int
	Y, Height float64
}

// Stack computes a stacked bar for each list of values.
func Stack(values [][]float64, l Look) *Chart {
	const top, right, bottom = 8, 4, 22
	c := &Chart{Width: l.Width, Height: l.Height, Left: l.Left, Top: top, PlotHeight: l.Height - top - bottom, plotWidth: l.Width - l.Left - right}
	highest := 0.0
	for _, parts := range values {
		sum := 0.0
		for _, v := range parts {
			sum += max(0, v)
		}
		highest = max(highest, sum)
	}
	step := NiceStep(highest, l.Ticks)
	limit := max(step, math.Ceil(highest/step)*step)
	y := func(v float64) float64 { return top + c.PlotHeight - v/limit*c.PlotHeight }
	for v := 0.0; v <= limit+0.001; v += step {
		c.Grid = append(c.Grid, GridLine{round(y(v)) + 0.5, v})
	}

	c.slot = c.plotWidth / float64(max(1, len(values)))
	gap := l.TightGap
	if c.slot > 6 {
		gap = l.Gap
	}
	width := min(24, max(l.Min, c.slot-gap))
	for i, parts := range values {
		x := l.Left + c.slot*float64(i)
		b := Bar{SlotX: round(x), SlotWidth: round(c.slot), X: round(x + (c.slot-width)/2), Width: round(width)}
		base := 0.0
		for key, v := range parts {
			if v <= 0 {
				continue
			}
			low, high := y(base), y(base+v)
			height := low - high
			if l.Seam && len(b.Parts) > 0 && height > 3 {
				height -= 2
			}
			b.Parts = append(b.Parts, Part{key, round(high), round(max(1, height))})
			base += v
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}

// Every says that each n-th bar gets a label when one needs about that many pixels.
func (c *Chart) Every(pixels float64) int {
	return max(1, int(math.Ceil(float64(len(c.Bars))/max(1, math.Floor(c.plotWidth/pixels)))))
}

// Label writes a text below a bar.
func (c *Chart) Label(i int, text string) {
	c.Labels = append(c.Labels, Label{round(c.Left + c.slot*float64(i) + c.slot/2), text})
}

// NiceStep is a round distance (1, 2, 5, 10, 20, …) between the grid lines up to highest.
func NiceStep(highest float64, ticks int) float64 {
	if highest <= 0 {
		return 1
	}
	return max(1, niceStep(highest, ticks))
}

// niceStep is also good for steps below 1.
func niceStep(highest float64, ticks int) float64 {
	raw := highest / float64(ticks)
	pow := math.Pow(10, math.Floor(math.Log10(raw)))
	n := 10.0
	switch f := raw / pow; {
	case f <= 1:
		n = 1
	case f <= 2:
		n = 2
	case f <= 5:
		n = 5
	}
	return n * pow
}

// Trace is a line through values that can be negative; 0 is always on it. Its bars are the areas of the
// values, for their tooltips.
type Trace struct {
	Chart
	Path   string
	Points []Point
}

type Point struct{ X, Y float64 }

// Line draws the values one after the other.
func Line(values []float64, l Look) *Trace {
	const top, right, bottom = 8, 4, 22
	t := &Trace{Chart: Chart{Width: l.Width, Height: l.Height, Left: l.Left, Top: top, PlotHeight: l.Height - top - bottom, plotWidth: l.Width - l.Left - right}}
	low, high := 0.0, 0.0
	for _, v := range values {
		low, high = min(low, v), max(high, v)
	}
	step := niceStep(max(high-low, 0.001), l.Ticks)
	if high-low >= 1 {
		step = max(1, step)
	}
	low = math.Floor(low/step) * step
	high = max(low+step, math.Ceil(high/step)*step)
	y := func(v float64) float64 { return top + t.PlotHeight - (v-low)/(high-low)*t.PlotHeight }
	for v := low; v <= high+step/1000; v += step {
		value := v
		if math.Abs(v) < step/1000 {
			value = 0
		}
		t.Grid = append(t.Grid, GridLine{round(y(v)) + 0.5, value})
	}
	t.slot = t.plotWidth / float64(max(1, len(values)))
	for i, v := range values {
		x := l.Left + t.slot*float64(i)
		p := Point{round(x + t.slot/2), round(y(v))}
		command := "L"
		if i == 0 {
			command = "M"
		}
		t.Path += command + N(p.X) + " " + N(p.Y)
		t.Points = append(t.Points, p)
		t.Bars = append(t.Bars, Bar{SlotX: round(x), SlotWidth: round(t.slot)})
	}
	return t
}

func round(v float64) float64 { return math.Round(v*10) / 10 }

// N writes a number for an attribute of the SVG.
func N(v float64) string { return strconv.FormatFloat(round(v), 'f', -1, 64) }
