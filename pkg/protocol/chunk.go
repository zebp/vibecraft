package protocol

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"zebp.dev/vibecraft/pkg/world"
)

func SendChunkDataPacket(w io.Writer, chunk *world.Chunk) error {
	chunkData, err := chunk.Encode()
	if err != nil {
		return fmt.Errorf("encode chunk: %w", err)
	}

	var buf bytes.Buffer

	// Chunk X (Int)
	binary.Write(&buf, binary.BigEndian, chunk.X)
	// Chunk Z (Int)
	binary.Write(&buf, binary.BigEndian, chunk.Z)

	// Heightmap (NBT compound) - simplified as empty compound
	// Empty compound tag: 0x0A (compound), 0x00 (name length), then 0x00 (end tag)
	buf.WriteByte(0x0A)                            // Compound tag
	binary.Write(&buf, binary.BigEndian, int16(0)) // Empty name
	buf.WriteByte(0x00)                            // End tag

	// Chunk data (byte array with VarInt length prefix)
	WriteVarInt(&buf, VarInt(len(chunkData)))
	buf.Write(chunkData)

	// Block entities (VarInt count = 0)
	WriteVarInt(&buf, 0)

	// Sky light mask (bitset)
	WriteVarInt(&buf, 0) // Empty - no sky light updates

	// Block light mask (bitset)
	WriteVarInt(&buf, 0) // Empty - no block light updates

	// Empty sky light mask
	WriteVarInt(&buf, 0)

	// Empty block light mask
	WriteVarInt(&buf, 0)

	// Sky light arrays count
	WriteVarInt(&buf, 0)

	// Block light arrays count
	WriteVarInt(&buf, 0)

	packet := &Packet{
		ID:   0x2C,
		Data: buf.Bytes(),
	}

	_, err = packet.WriteTo(w)
	return err
}

func SendBundleDelimiter(w io.Writer) error {
	packet := &Packet{
		ID:   0x00,
		Data: []byte{},
	}
	_, err := packet.WriteTo(w)
	return err
}

func SendCenterChunkPacket(w io.Writer, x, z int32) error {
	var buf bytes.Buffer

	// Chunk X (VarInt)
	WriteVarInt(&buf, VarInt(x))
	// Chunk Z (VarInt)
	WriteVarInt(&buf, VarInt(z))

	packet := &Packet{
		ID:   0x5C,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(w)
	return err
}
