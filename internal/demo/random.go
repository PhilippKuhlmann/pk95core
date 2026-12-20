package demo

import (
	"hash/crc32"
	"math"
)

// random gives the numbers PHP's Random\Randomizer gives with Mt19937, so the demo shows the data of 1.x.
// The same key gives the same numbers: charts stay as they are between two loads.
type random struct {
	state [624]uint32
	next  int
}

func newRandom(key string) *random { return seeded(crc32.ChecksumIEEE([]byte(key))) }

func seeded(seed uint32) *random {
	r := &random{next: 624}
	r.state[0] = seed
	for i := 1; i < len(r.state); i++ {
		r.state[i] = 1812433253*(r.state[i-1]^r.state[i-1]>>30) + uint32(i)
	}
	return r
}

func (r *random) uint32() uint32 {
	if r.next == len(r.state) {
		for i := range r.state {
			y := r.state[i]&0x80000000 | r.state[(i+1)%624]&0x7fffffff
			r.state[i] = r.state[(i+397)%624] ^ y>>1 ^ -(y&1)&0x9908b0df
		}
		r.next = 0
	}
	y := r.state[r.next]
	r.next++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

// below returns a number from 0 to max.
func (r *random) below(max uint64) uint64 {
	draw, all := func() uint64 { return uint64(r.uint32()) }, uint64(math.MaxUint32)
	if max > math.MaxUint32 {
		draw, all = func() uint64 { low := uint64(r.uint32()); return low | uint64(r.uint32())<<32 }, math.MaxUint64
	}
	n := draw()
	if max == all {
		return n
	}
	max++
	if max&(max-1) == 0 {
		return n & (max - 1)
	}
	for n > all-all%max-1 {
		n = draw()
	}
	return n % max
}

// Int returns a number from min to max, both included.
func (r *random) Int(min, max int) int { return min + int(r.below(uint64(max-min))) }

// Float returns a number from min up to max (γ-section algorithm of Frédéric Goualard). The conversions
// keep the compiler from joining two steps into one with another rounding.
func (r *random) Float(min, max float64) float64 {
	g := max - math.Nextafter(max, math.Inf(-1))
	if math.Abs(min) > math.Abs(max) {
		g = math.Nextafter(min, math.Inf(1)) - min
	}
	steps := float64(max/g) - float64(min/g)
	var rest float64
	if math.Abs(min) <= math.Abs(max) {
		rest = float64(-min/g) - float64(steps-float64(max/g))
	} else {
		rest = float64(max/g) - float64(steps+float64(min/g))
	}
	high := uint64(math.Ceil(steps))
	if steps == math.Ceil(steps) && rest > 0 {
		high++
	}
	k := 1 + r.below(high-1)
	if math.Abs(min) <= math.Abs(max) {
		if k == high {
			return min
		}
		return float64(4*float64(float64(max*0.25)-float64(float64(k>>2)*g))) - float64(float64(k&3)*g)
	}
	k--
	return float64(4*float64(float64(min*0.25)+float64(float64(k>>2)*g))) + float64(float64(k&3)*g)
}

// Bytes returns n random bytes.
func (r *random) Bytes(n int) []byte {
	out := make([]byte, 0, n+3)
	for len(out) < n {
		v := r.uint32()
		out = append(out, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	return out[:n]
}

// shuffle mixes a list.
func shuffle[T any](r *random, list []T) {
	for last := len(list) - 1; last > 0; last-- {
		i := r.below(uint64(last))
		list[last], list[i] = list[i], list[last]
	}
}
