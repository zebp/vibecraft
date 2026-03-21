package world

import (
	"math"
)

type PerlinNoise struct {
	seed int64
}

func NewPerlinNoise(seed int64) *PerlinNoise {
	return &PerlinNoise{seed: seed}
}

func (p *PerlinNoise) Noise(x, y float64) float64 {
	n := int64(math.Floor(x))
	m := int64(math.Floor(y))

	x -= math.Floor(x)
	y -= math.Floor(y)

	u := fade(x)
	v := fade(y)

	n = n & 255
	m = m & 255

	a := p.perm(n) + m
	b := p.perm(n+1) + m

	return lerp(v,
		lerp(u, grad(p.perm(a), x, y), grad(p.perm(b), x-1, y)),
		lerp(u, grad(p.perm(a+1), x, y-1), grad(p.perm(b+1), x-1, y-1)))
}

func (p *PerlinNoise) perm(i int64) int64 {
	// Simple LCG-based permutation based on seed
	val := (p.seed*1664525 + 1013904223) ^ (i * 1103515245)
	return (val>>16)&255 + ((val>>8)&255)*256
}

func fade(t float64) float64 {
	return t * t * t * (t*(t*6-15) + 10)
}

func lerp(t, a, b float64) float64 {
	return a + t*(b-a)
}

func grad(hash int64, x, y float64) float64 {
	h := hash & 3
	u := x
	if h >= 2 {
		u = y
	}
	if (h & 1) == 0 {
		return u
	}
	return -u
}

func (p *PerlinNoise) OctaveNoise(x, y float64, octaves int, persistence float64) float64 {
	total := 0.0
	frequency := 1.0
	amplitude := 1.0
	maxValue := 0.0

	for i := 0; i < octaves; i++ {
		total += p.Noise(x*frequency, y*frequency) * amplitude
		maxValue += amplitude
		amplitude *= persistence
		frequency *= 2
	}

	return total / maxValue
}
