package world

import (
	"math"
	"testing"
)

func TestPerlin_NoiseRange(t *testing.T) {
	p := NewPerlinNoise(1337)

	// Sample many points to verify noise stays in [-1, 1]
	for x := 0; x < 100; x++ {
		for y := 0; y < 100; y++ {
			val := p.Noise(float64(x)*0.1, float64(y)*0.1)
			if val < -1.0 || val > 1.0 {
				t.Errorf("Noise(%d, %d) = %f, outside [-1, 1]", x, y, val)
			}
		}
	}
}

func TestPerlin_Deterministic(t *testing.T) {
	p1 := NewPerlinNoise(1337)
	p2 := NewPerlinNoise(1337)

	// Same seed should produce same noise values
	for i := 0; i < 100; i++ {
		x, y := float64(i)*0.5, float64(i+1)*0.5
		v1 := p1.Noise(x, y)
		v2 := p2.Noise(x, y)
		if math.Abs(v1-v2) > 1e-10 {
			t.Errorf("Noise values differ for same seed: %f vs %f", v1, v2)
		}
	}
}

func TestPerlin_DifferentSeeds(t *testing.T) {
	p1 := NewPerlinNoise(1337)
	p2 := NewPerlinNoise(9999)

	// Different seeds should produce different noise values (with high probability)
	diffs := 0
	for i := 0; i < 100; i++ {
		x, y := float64(i)*0.5, float64(i+1)*0.5
		v1 := p1.Noise(x, y)
		v2 := p2.Noise(x, y)
		if math.Abs(v1-v2) > 1e-10 {
			diffs++
		}
	}

	if diffs < 60 {
		t.Errorf("Different seeds produced too few differences: %d/100", diffs)
	}
}

func TestPerlin_OctaveNoise(t *testing.T) {
	p := NewPerlinNoise(1337)

	// Test octave noise with different octaves
	tests := []struct {
		octaves     int
		persistence float64
	}{
		{4, 0.5},
		{6, 0.5},
		{4, 0.7},
	}

	for _, tt := range tests {
		val := p.OctaveNoise(1.0, 2.0, tt.octaves, tt.persistence)
		if math.IsNaN(val) || math.IsInf(val, 0) {
			t.Errorf("OctaveNoise returned invalid value: %f", val)
		}
	}
}

func TestPerlin_OctaveNoiseContinuity(t *testing.T) {
	p := NewPerlinNoise(1337)

	// Sample along a line and verify continuity (no huge jumps)
	prev := p.OctaveNoise(0, 0, 4, 0.5)
	for i := 1; i < 100; i++ {
		x := float64(i) * 0.01
		curr := p.OctaveNoise(x, 0, 4, 0.5)
		diff := math.Abs(curr - prev)
		if diff > 0.3 {
			t.Errorf("Large discontinuity in OctaveNoise at x=%f: %f", x, diff)
		}
		prev = curr
	}
}

func TestFade(t *testing.T) {
	// Test fade function properties: f(0)=0, f(1)=1, and smoothness
	if fade(0) != 0 {
		t.Errorf("fade(0) = %f, want 0", fade(0))
	}
	if fade(1) != 1 {
		t.Errorf("fade(1) = %f, want 1", fade(1))
	}

	// Test that fade produces smooth values in between
	for i := 0.0; i <= 1.0; i += 0.1 {
		v := fade(i)
		if v < 0 || v > 1.0001 {
			t.Errorf("fade(%f) = %f, outside [0,1]", i, v)
		}
	}
}

func TestLerp(t *testing.T) {
	tests := []struct {
		t, a, b, expected float64
	}{
		{0, 0, 10, 0},
		{1, 0, 10, 10},
		{0.5, 0, 10, 5},
		{0.25, 0, 4, 1},
	}

	for _, tt := range tests {
		got := lerp(tt.t, tt.a, tt.b)
		if math.Abs(got-tt.expected) > 1e-10 {
			t.Errorf("lerp(%f, %f, %f) = %f, want %f", tt.t, tt.a, tt.b, got, tt.expected)
		}
	}
}

func TestGrad(t *testing.T) {
	// Test grad function produces consistent values
	tests := []struct {
		hash int64
		x, y float64
	}{
		{0, 1.0, 2.0},
		{1, 1.0, 2.0},
		{2, 1.0, 2.0},
		{3, 1.0, 2.0},
	}

	for _, tt := range tests {
		v := grad(tt.hash, tt.x, tt.y)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Errorf("grad(%d, %f, %f) returned invalid value: %f", tt.hash, tt.x, tt.y, v)
		}
	}
}
