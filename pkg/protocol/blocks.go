package protocol

import (
	"bytes"
	"encoding/binary"
	"io"
)

// BlockUpdate represents a single block change at a position
type BlockUpdate struct {
	X, Y, Z int32
	BlockID uint16
}

// SendBlockUpdatePacket sends a block change to a client (0x09)
func SendBlockUpdatePacket(w io.Writer, x, y, z int32, blockID uint16) error {
	var buf bytes.Buffer

	// Position encoded as a long
	pos := ((int64(x) & 0x3FFFFFF) << 38) | ((int64(y) & 0xFFF) << 26) | (int64(z) & 0x3FFFFFF)
	binary.Write(&buf, binary.BigEndian, pos)

	// Block ID (VarInt)
	WriteVarInt(&buf, VarInt(blockID))

	packet := &Packet{
		ID:   0x09,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(w)
	return err
}

// PlayerDiggingData represents a player digging packet (0x1A)
type PlayerDiggingData struct {
	Status int32
	X      int32
	Y      int32
	Z      int32
	Face   int8
}

// ReadPlayerDiggingPacket parses a player digging packet
func ReadPlayerDiggingPacket(data []byte) (*PlayerDiggingData, error) {
	buf := bytes.NewReader(data)

	status, err := ReadVarInt(buf)
	if err != nil {
		return nil, err
	}

	var x, y, z int32
	if err := binary.Read(buf, binary.BigEndian, &x); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &y); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &z); err != nil {
		return nil, err
	}

	var face int8
	if err := binary.Read(buf, binary.BigEndian, &face); err != nil {
		return nil, err
	}

	return &PlayerDiggingData{
		Status: int32(status),
		X:      x,
		Y:      y,
		Z:      z,
		Face:   face,
	}, nil
}

// UseItemOnData represents a block placement packet (0x38)
type UseItemOnData struct {
	Hand                      int32
	X                         int32
	Y                         int32
	Z                         int32
	Face                      int32
	CursorX, CursorY, CursorZ float32
	InsideBlock               bool
}

// ReadUseItemOnPacket parses a block placement packet
func ReadUseItemOnPacket(data []byte) (*UseItemOnData, error) {
	buf := bytes.NewReader(data)

	hand, err := ReadVarInt(buf)
	if err != nil {
		return nil, err
	}

	var x, y, z int32
	if err := binary.Read(buf, binary.BigEndian, &x); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &y); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &z); err != nil {
		return nil, err
	}

	face, err := ReadVarInt(buf)
	if err != nil {
		return nil, err
	}

	var cursorX, cursorY, cursorZ float32
	if err := binary.Read(buf, binary.BigEndian, &cursorX); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &cursorY); err != nil {
		return nil, err
	}
	if err := binary.Read(buf, binary.BigEndian, &cursorZ); err != nil {
		return nil, err
	}

	// Read inside block flag (optional/present in newer versions)
	insideBlock := false
	if buf.Len() > 0 {
		var b byte
		if err := binary.Read(buf, binary.BigEndian, &b); err == nil {
			insideBlock = b != 0
		}
	}

	return &UseItemOnData{
		Hand:        int32(hand),
		X:           x,
		Y:           y,
		Z:           z,
		Face:        int32(face),
		CursorX:     cursorX,
		CursorY:     cursorY,
		CursorZ:     cursorZ,
		InsideBlock: insideBlock,
	}, nil
}
