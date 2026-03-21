package world

import (
	"bytes"
	"testing"
)

func TestChunk_NewChunk(t *testing.T) {
	chunk := NewChunk(1, 2)

	if chunk.X != 1 || chunk.Z != 2 {
		t.Errorf("NewChunk coordinates = (%d, %d), want (1, 2)", chunk.X, chunk.Z)
	}

	if len(chunk.Sections) != 24 {
		t.Errorf("NewChunk has %d sections, want 24", len(chunk.Sections))
	}

	for i, section := range chunk.Sections {
		if section == nil {
			t.Fatalf("Section %d is nil", i)
		}
		if section.Y != int8(i-4) {
			t.Errorf("Section %d Y = %d, want %d", i, section.Y, i-4)
		}
		if section.BlockCount != 0 {
			t.Errorf("Section %d BlockCount = %d, want 0", i, section.BlockCount)
		}
	}
}

func TestChunk_GetSetBlock(t *testing.T) {
	chunk := NewChunk(0, 0)

	tests := []struct {
		name     string
		x, y, z  int
		block    uint16
		expected uint16
	}{
		{"set stone at origin", 0, 0, 0, BlockStone, BlockStone},
		{"set grass", 15, 64, 15, BlockGrass, BlockGrass},
		{"set dirt", 8, -32, 8, BlockDirt, BlockDirt},
		{"get air (unset)", 1, 1, 1, BlockAir, BlockAir},
		{"out of bounds x", -1, 0, 0, BlockStone, BlockAir},
		{"out of bounds y (too low)", 0, -65, 0, BlockStone, BlockAir},
		{"out of bounds y (too high)", 0, 320, 0, BlockStone, BlockAir},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.block != BlockAir {
				chunk.SetBlock(tt.x, tt.y, tt.z, tt.block)
			}
			got := chunk.GetBlock(tt.x, tt.y, tt.z)
			if got != tt.expected {
				t.Errorf("GetBlock(%d, %d, %d) = %d, want %d", tt.x, tt.y, tt.z, got, tt.expected)
			}
		})
	}
}

func TestChunk_SetBlock_DirtyTracking(t *testing.T) {
	chunk := NewChunk(0, 0)

	if chunk.Dirty {
		t.Error("New chunk should not be dirty")
	}

	chunk.SetBlock(0, 0, 0, BlockStone)

	if !chunk.Dirty {
		t.Error("Chunk should be dirty after SetBlock")
	}
}

func TestChunk_BlockCountTracking(t *testing.T) {
	chunk := NewChunk(0, 0)
	section := chunk.Sections[4] // Y=0 section

	if section.BlockCount != 0 {
		t.Fatalf("Initial BlockCount = %d, want 0", section.BlockCount)
	}

	// Place a block
	chunk.SetBlock(0, 0, 0, BlockStone)
	if section.BlockCount != 1 {
		t.Errorf("BlockCount after placing = %d, want 1", section.BlockCount)
	}

	// Place another block
	chunk.SetBlock(1, 0, 0, BlockGrass)
	if section.BlockCount != 2 {
		t.Errorf("BlockCount after second place = %d, want 2", section.BlockCount)
	}

	// Remove a block
	chunk.SetBlock(0, 0, 0, BlockAir)
	if section.BlockCount != 1 {
		t.Errorf("BlockCount after removal = %d, want 1", section.BlockCount)
	}

	// Remove already air block (should not decrement)
	chunk.SetBlock(0, 0, 0, BlockAir)
	if section.BlockCount != 1 {
		t.Errorf("BlockCount after re-removal = %d, want 1", section.BlockCount)
	}
}

func TestChunk_Encode(t *testing.T) {
	chunk := NewChunk(0, 0)

	// Place some blocks
	chunk.SetBlock(0, 0, 0, BlockStone)
	chunk.SetBlock(1, 0, 0, BlockGrass)

	data, err := chunk.Encode()
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	// Verify we got data back
	if len(data) == 0 {
		t.Error("Encode returned empty data")
	}

	// Basic structure check: heightmap (37 * 8 bytes) + section count + sections
	minSize := 37*8 + 1 // Heightmap + at least 1 byte for section count
	if len(data) < minSize {
		t.Errorf("Encoded data too short: %d bytes, want at least %d", len(data), minSize)
	}
}

func TestBlockStates(t *testing.T) {
	// Verify block state definitions
	expectedBlocks := map[uint16]string{
		BlockAir:   "minecraft:air",
		BlockStone: "minecraft:stone",
		BlockGrass: "minecraft:grass_block",
		BlockDirt:  "minecraft:dirt",
	}

	for id, expectedName := range expectedBlocks {
		state, ok := BlockStates[id]
		if !ok {
			t.Errorf("BlockStates missing entry for ID %d", id)
			continue
		}
		if state.Name != expectedName {
			t.Errorf("BlockStates[%d].Name = %q, want %q", id, state.Name, expectedName)
		}
	}
}

func TestWriteVarInt(t *testing.T) {
	tests := []struct {
		value    int
		expected []byte
	}{
		{0, []byte{0x00}},
		{1, []byte{0x01}},
		{127, []byte{0x7f}},
		{128, []byte{0x80, 0x01}},
		{255, []byte{0xff, 0x01}},
		{16383, []byte{0xff, 0x7f}},
		{16384, []byte{0x80, 0x80, 0x01}},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			var buf bytes.Buffer
			writeVarInt(&buf, tt.value)
			if !bytes.Equal(buf.Bytes(), tt.expected) {
				t.Errorf("writeVarInt(%d) = %v, want %v", tt.value, buf.Bytes(), tt.expected)
			}
		})
	}
}
