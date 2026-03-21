package world

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

const (
	ChunkWidth    = 16
	ChunkHeight   = 384
	SectionHeight = 16
	MinY          = -64
	MaxY          = 320
)

const (
	BlockAir   = 0
	BlockStone = 1
	BlockGrass = 2
	BlockDirt  = 3
)

var BlockStates = map[uint16]BlockState{
	BlockAir:   {Name: "minecraft:air", ID: 0},
	BlockStone: {Name: "minecraft:stone", ID: 1},
	BlockGrass: {Name: "minecraft:grass_block", ID: 9},
	BlockDirt:  {Name: "minecraft:dirt", ID: 10},
}

type BlockState struct {
	Name string
	ID   uint16
}

type Chunk struct {
	X, Z     int32
	Sections [24]*ChunkSection
	Dirty    bool
}

type ChunkSection struct {
	Y          int8
	BlockCount int16
	Blocks     [16 * 16 * 16]uint16
}

func NewChunk(cx, cz int32) *Chunk {
	c := &Chunk{X: cx, Z: cz}
	for i := 0; i < 24; i++ {
		c.Sections[i] = &ChunkSection{
			Y:      int8(i - 4),
			Blocks: [4096]uint16{},
		}
	}
	return c
}

func (c *Chunk) GetBlock(x, y, z int) uint16 {
	if x < 0 || x >= 16 || z < 0 || z >= 16 || y < MinY || y >= MaxY {
		return BlockAir
	}
	sectionIdx := (y + 64) / 16
	if sectionIdx < 0 || sectionIdx >= 24 {
		return BlockAir
	}
	localY := (y + 64) % 16
	idx := localY*256 + z*16 + x
	return c.Sections[sectionIdx].Blocks[idx]
}

func (c *Chunk) SetBlock(x, y, z int, block uint16) {
	if x < 0 || x >= 16 || z < 0 || z >= 16 || y < MinY || y >= MaxY {
		return
	}
	sectionIdx := (y + 64) / 16
	if sectionIdx < 0 || sectionIdx >= 24 {
		return
	}
	section := c.Sections[sectionIdx]
	localY := (y + 64) % 16
	idx := localY*256 + z*16 + x

	oldBlock := section.Blocks[idx]
	if oldBlock == BlockAir && block != BlockAir {
		section.BlockCount++
	} else if oldBlock != BlockAir && block == BlockAir {
		section.BlockCount--
	}

	section.Blocks[idx] = block
	c.Dirty = true
}

func (c *Chunk) Encode() ([]byte, error) {
	var buf bytes.Buffer

	// Heightmap (simplified - 37 longs for 16x16 heightmap)
	for i := 0; i < 37; i++ {
		binary.Write(&buf, binary.BigEndian, int64(SeaLevel+64))
	}

	// Section count (VarInt)
	writeVarInt(&buf, 24)

	// Encode each section
	for i := 0; i < 24; i++ {
		if err := c.encodeSection(&buf, c.Sections[i]); err != nil {
			return nil, fmt.Errorf("encode section %d: %w", i, err)
		}
	}

	// Block entities (empty)
	writeVarInt(&buf, 0)

	return buf.Bytes(), nil
}

func (c *Chunk) encodeSection(buf *bytes.Buffer, section *ChunkSection) error {
	// Block count (short)
	binary.Write(buf, binary.BigEndian, section.BlockCount)

	// Palette (single value palette for now - simplified)
	// Bits per block
	buf.WriteByte(4) // 4 bits per block = 16 possible values

	// Palette size (VarInt)
	writeVarInt(buf, 4)

	// Palette entries (VarInt block state IDs)
	writeVarInt(buf, 0)  // air
	writeVarInt(buf, 1)  // stone
	writeVarInt(buf, 9)  // grass_block
	writeVarInt(buf, 10) // dirt

	// Data array length (VarInt)
	dataLen := (16*16*16*4 + 63) / 64 // Round up to nearest long
	writeVarInt(buf, dataLen)

	// Encode blocks as 4-bit indices
	data := make([]uint64, dataLen)
	for i := 0; i < 4096; i++ {
		block := section.Blocks[i]
		var idx uint64
		switch block {
		case BlockAir:
			idx = 0
		case BlockStone:
			idx = 1
		case BlockGrass:
			idx = 2
		case BlockDirt:
			idx = 3
		default:
			idx = 0
		}

		// Pack 4-bit values into uint64
		wordIdx := i / 16
		bitOffset := (i % 16) * 4
		data[wordIdx] |= idx << bitOffset
	}

	for _, d := range data {
		binary.Write(buf, binary.BigEndian, d)
	}

	// Biome palette (simplified - just plains)
	buf.WriteByte(0)    // 0 bits per biome = single valued
	writeVarInt(buf, 0) // plains biome

	return nil
}

func writeVarInt(buf *bytes.Buffer, value int) {
	for {
		if (value & ^0x7F) == 0 {
			buf.WriteByte(byte(value))
			return
		}
		buf.WriteByte(byte((value & 0x7F) | 0x80))
		value >>= 7
	}
}
