package world

import (
	"math"
)

const (
	TerrainSeed = 1337
	SeaLevel    = 63
	MaxHeight   = 128
)

type World struct {
	chunks map[[2]int32]*Chunk
	noise  *PerlinNoise
	spawnX int32
	spawnZ int32
}

func New() *World {
	return &World{
		chunks: make(map[[2]int32]*Chunk),
		noise:  NewPerlinNoise(TerrainSeed),
		spawnX: 0,
		spawnZ: 0,
	}
}

func (w *World) GetChunk(cx, cz int32) *Chunk {
	key := [2]int32{cx, cz}
	if chunk, ok := w.chunks[key]; ok {
		return chunk
	}

	// Generate new chunk
	chunk := w.generateChunk(cx, cz)
	w.chunks[key] = chunk
	return chunk
}

func (w *World) generateChunk(cx, cz int32) *Chunk {
	chunk := NewChunk(cx, cz)

	for x := 0; x < 16; x++ {
		for z := 0; z < 16; z++ {
			worldX := float64(cx*16 + int32(x))
			worldZ := float64(cz*16 + int32(z))

			// Generate terrain height using Perlin noise
			height := w.getTerrainHeight(worldX, worldZ)

			// Fill blocks from bottom up to height
			for y := MinY; y < int(height); y++ {
				var block uint16
				if y == int(height)-1 && y >= SeaLevel {
					// Grass on top at or above sea level
					block = BlockGrass
				} else if y >= int(height)-4 && y >= SeaLevel {
					// Dirt layer below grass
					block = BlockDirt
				} else {
					// Stone below
					block = BlockStone
				}
				chunk.SetBlock(x, y, z, block)
			}

			// Fill with dirt/stone from sea level down to surface
			for y := SeaLevel; y < int(height)-1 && y >= SeaLevel; y++ {
				chunk.SetBlock(x, y, z, BlockDirt)
			}
		}
	}

	return chunk
}

func (w *World) getTerrainHeight(x, z float64) float64 {
	// Use 4 octaves of Perlin noise for varied terrain
	noise := w.noise.OctaveNoise(x*0.01, z*0.01, 4, 0.5)

	// Map noise to height range (SeaLevel to MaxHeight)
	heightRange := float64(MaxHeight - SeaLevel)
	height := float64(SeaLevel) + (noise+1)/2*heightRange

	// Clamp to valid range
	if height < float64(MinY) {
		height = float64(MinY)
	}
	if height > float64(MaxY-1) {
		height = float64(MaxY - 1)
	}

	return math.Floor(height)
}

func (w *World) GetSpawnPosition() (x, y, z int32) {
	// Find safe spawn position at (0, ~, 0)
	cx := int32(0)
	cz := int32(0)
	chunk := w.GetChunk(cx, cz)

	// Find highest non-air block at center of chunk
	sx := 8
	sz := 8

	for y := MaxY - 1; y >= MinY; y-- {
		if chunk.GetBlock(sx, y, sz) != BlockAir {
			// Spawn 1 block above solid ground
			return 8, int32(y + 2), 8
		}
	}

	return 8, 100, 8
}

func (w *World) GetDirtyChunks() []*Chunk {
	var dirty []*Chunk
	for _, chunk := range w.chunks {
		if chunk.Dirty {
			dirty = append(dirty, chunk)
		}
	}
	return dirty
}

func (w *World) MarkChunkClean(chunk *Chunk) {
	chunk.Dirty = false
}

func (w *World) GetChunksInRadius(centerX, centerZ int32, radius int) []*Chunk {
	var chunks []*Chunk

	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			cx := centerX + int32(x)
			cz := centerZ + int32(z)
			chunks = append(chunks, w.GetChunk(cx, cz))
		}
	}

	return chunks
}
