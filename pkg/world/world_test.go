package world

import (
	"os"
	"testing"
)

func TestWorld_New(t *testing.T) {
	tmpDir := t.TempDir()

	w, err := New(tmpDir)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer w.Close()

	if w == nil {
		t.Fatal("New() returned nil world")
	}

	if w.noise == nil {
		t.Error("World noise is nil")
	}

	if w.chunks == nil {
		t.Error("World chunks map is nil")
	}
}

func TestWorld_GetChunk(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	// Test getting a chunk
	chunk := w.GetChunk(0, 0)
	if chunk == nil {
		t.Fatal("GetChunk(0, 0) returned nil")
	}

	if chunk.X != 0 || chunk.Z != 0 {
		t.Errorf("Chunk coordinates = (%d, %d), want (0, 0)", chunk.X, chunk.Z)
	}

	// Test chunk caching (should return same instance)
	chunk2 := w.GetChunk(0, 0)
	if chunk != chunk2 {
		t.Error("GetChunk did not return cached chunk")
	}

	// Test different chunk
	chunk3 := w.GetChunk(1, 1)
	if chunk3.X != 1 || chunk3.Z != 1 {
		t.Errorf("Chunk coordinates = (%d, %d), want (1, 1)", chunk3.X, chunk3.Z)
	}
}

func TestWorld_GetTerrainHeight(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	// Test terrain height is within expected bounds
	for x := 0; x < 10; x++ {
		for z := 0; z < 10; z++ {
			h := w.getTerrainHeight(float64(x), float64(z))
			if h < float64(MinY) || h >= float64(MaxY) {
				t.Errorf("Terrain height at (%d, %d) = %f, outside valid range [%d, %d)", x, z, h, MinY, MaxY)
			}
		}
	}
}

func TestWorld_GetTerrainHeight_Deterministic(t *testing.T) {
	tmpDir1 := t.TempDir()
	tmpDir2 := t.TempDir()

	w1, _ := New(tmpDir1)
	w2, _ := New(tmpDir2)
	defer w1.Close()
	defer w2.Close()

	// Same seed should produce same terrain
	for x := 0; x < 10; x++ {
		for z := 0; z < 10; z++ {
			h1 := w1.getTerrainHeight(float64(x), float64(z))
			h2 := w2.getTerrainHeight(float64(x), float64(z))
			if h1 != h2 {
				t.Errorf("Terrain height differs at (%d, %d): %f vs %f", x, z, h1, h2)
			}
		}
	}
}

func TestWorld_GetSpawnPosition(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	x, y, z := w.GetSpawnPosition()

	// Spawn should be above ground
	if y < MinY || y >= MaxY {
		t.Errorf("Spawn Y = %d, outside valid range [%d, %d)", y, MinY, MaxY)
	}

	// Spawn should be in center chunk
	if x < 0 || x >= 16 || z < 0 || z >= 16 {
		t.Errorf("Spawn position (%d, %d) outside center chunk", x, z)
	}

	// Block below spawn should be solid
	blockBelow := w.GetBlockAt(x, y-2, z)
	if blockBelow == BlockAir {
		t.Error("No solid block below spawn position")
	}
}

func TestWorld_SetGetBlockAt(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	// Set a block
	w.SetBlockAt(0, 70, 0, BlockStone)

	// Verify it was set
	block := w.GetBlockAt(0, 70, 0)
	if block != BlockStone {
		t.Errorf("GetBlockAt(0, 70, 0) = %d, want %d", block, BlockStone)
	}

	// Test out of bounds
	w.SetBlockAt(0, MinY-10, 0, BlockStone) // Too low
	w.SetBlockAt(0, MaxY, 0, BlockStone)    // Too high

	// Should return air for out of bounds
	if w.GetBlockAt(0, MinY-10, 0) != BlockAir {
		t.Error("GetBlockAt should return air for out of bounds (low)")
	}
	if w.GetBlockAt(0, MaxY, 0) != BlockAir {
		t.Error("GetBlockAt should return air for out of bounds (high)")
	}
}

func TestWorld_DirtyChunkTracking(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	// Get initial dirty chunks
	if len(w.GetDirtyChunks()) != 0 {
		t.Error("New world has dirty chunks")
	}

	// Modify a block
	w.SetBlockAt(0, 70, 0, BlockStone)

	// Should have dirty chunks now
	dirty := w.GetDirtyChunks()
	if len(dirty) == 0 {
		t.Error("No dirty chunks after modification")
	}

	// Mark clean
	w.MarkChunkClean(dirty[0])
	if dirty[0].Dirty {
		t.Error("Chunk still dirty after MarkChunkClean")
	}
}

func TestWorld_GetChunksInRadius(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	// Get chunks in radius 2 around (0, 0)
	// Should return 5x5 = 25 chunks
	chunks := w.GetChunksInRadius(0, 0, 2)

	expected := 25
	if len(chunks) != expected {
		t.Errorf("GetChunksInRadius(0, 0, 2) returned %d chunks, want %d", len(chunks), expected)
	}

	// Verify all chunks are unique
	seen := make(map[[2]int32]bool)
	for _, chunk := range chunks {
		key := [2]int32{chunk.X, chunk.Z}
		if seen[key] {
			t.Errorf("Duplicate chunk at (%d, %d)", chunk.X, chunk.Z)
		}
		seen[key] = true
	}
}

func TestWorld_SaveAndLoad(t *testing.T) {
	tmpDir := t.TempDir()

	// Create world and set some blocks
	w1, _ := New(tmpDir)
	w1.SetBlockAt(10, 70, 10, BlockStone)
	w1.SetBlockAt(11, 70, 11, BlockGrass)
	w1.Save()
	w1.Close()

	// Create new world instance with same directory
	w2, _ := New(tmpDir)
	defer w2.Close()

	// Load chunks and verify data persisted
	chunk := w2.GetChunk(0, 0)

	if chunk.GetBlock(10, 70, 10) != BlockStone {
		t.Error("Block at (10, 70, 10) not persisted correctly")
	}
	if chunk.GetBlock(11, 70, 11) != BlockGrass {
		t.Error("Block at (11, 70, 11) not persisted correctly")
	}
}

func TestWorld_GeneratedChunkHasBlocks(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)
	defer w.Close()

	chunk := w.GetChunk(0, 0)

	// Count non-air blocks
	nonAir := 0
	for x := 0; x < 16; x++ {
		for z := 0; z < 16; z++ {
			for y := MinY; y < MaxY; y++ {
				if chunk.GetBlock(x, y, z) != BlockAir {
					nonAir++
				}
			}
		}
	}

	if nonAir == 0 {
		t.Error("Generated chunk has no blocks")
	}
}

func TestWorld_Close(t *testing.T) {
	tmpDir := t.TempDir()
	w, _ := New(tmpDir)

	err := w.Close()
	if err != nil {
		t.Errorf("Close() failed: %v", err)
	}

	// Verify world directory exists
	if _, err := os.Stat(tmpDir); os.IsNotExist(err) {
		t.Error("World directory does not exist after Close()")
	}
}
