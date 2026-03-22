package protocol

import (
	"bytes"
	"encoding/binary"
	"net"
)

// SendPlayerInfoPacket sends player info for tab list
func SendPlayerInfoPacket(conn net.Conn, username string, entityID int32) error {
	var buf bytes.Buffer

	// Action: 0 = add player
	WriteVarInt(&buf, 0)
	// Number of players
	WriteVarInt(&buf, 1)
	// UUID (16 bytes) - use offline mode UUID
	uuid := generateOfflineUUID(username)
	buf.Write(uuid[:])
	// Username
	WriteString(&buf, username)
	// Number of properties (VarInt) - 0
	WriteVarInt(&buf, 0)
	// Gamemode (VarInt) - 1 = Creative
	WriteVarInt(&buf, 1)
	// Ping (VarInt) - 0
	WriteVarInt(&buf, 0)
	// Has display name (boolean) - false
	buf.WriteByte(0)

	packet := &Packet{
		ID:   0x44,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendSpawnPlayerPacket spawns a player entity for a client
func SendSpawnPlayerPacket(conn net.Conn, entityID int32, x, y, z float64, yaw, pitch float32) error {
	var buf bytes.Buffer

	// Entity ID (VarInt)
	WriteVarInt(&buf, VarInt(entityID))
	// Player UUID (16 bytes)
	// We don't know the username here, so we'll use a zero UUID
	// In a real implementation, we'd track username->UUID mapping
	zeroUUID := [16]byte{}
	buf.Write(zeroUUID[:])
	// X (double)
	binary.Write(&buf, binary.BigEndian, x)
	// Y (double)
	binary.Write(&buf, binary.BigEndian, y)
	// Z (double)
	binary.Write(&buf, binary.BigEndian, z)
	// Yaw (angle - 1 byte)
	buf.WriteByte(byte(yaw))
	// Pitch (angle - 1 byte)
	buf.WriteByte(byte(pitch))

	packet := &Packet{
		ID:   0x01,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendRemoveEntityPacket removes an entity from client's view
func SendRemoveEntityPacket(conn net.Conn, entityID int32) error {
	var buf bytes.Buffer

	// Number of entities
	WriteVarInt(&buf, 1)
	// Entity ID (VarInt)
	WriteVarInt(&buf, VarInt(entityID))

	packet := &Packet{
		ID:   0x4B,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendEntityPositionPacket updates entity position for clients
func SendEntityPositionPacket(conn net.Conn, entityID int32, x, y, z float64, yaw, pitch float32, onGround bool) error {
	var buf bytes.Buffer

	// Entity ID (VarInt)
	WriteVarInt(&buf, VarInt(entityID))
	// Delta X (short - current * 32 - prev * 32)
	// For simplicity, we send absolute position
	// In a real implementation, we'd track delta encoding
	// Delta X (short)
	binary.Write(&buf, binary.BigEndian, int16(0))
	// Delta Y (short)
	binary.Write(&buf, binary.BigEndian, int16(0))
	// Delta Z (short)
	binary.Write(&buf, binary.BigEndian, int16(0))
	// Yaw (angle - 1 byte)
	buf.WriteByte(byte(yaw))
	// Pitch (angle - 1 byte)
	buf.WriteByte(byte(pitch))
	// On ground (boolean)
	if onGround {
		buf.WriteByte(1)
	} else {
		buf.WriteByte(0)
	}

	packet := &Packet{
		ID:   0x2E,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendSetCreativeModeSlotPacket sets a creative inventory slot
func SendSetCreativeModeSlotPacket(conn net.Conn, slot int16, itemID int32, count int8) error {
	var buf bytes.Buffer

	// Slot (short)
	binary.Write(&buf, binary.BigEndian, slot)
	// Item ID (VarInt) - 0 = empty, otherwise item ID
	WriteVarInt(&buf, VarInt(itemID))

	if itemID != 0 {
		// Count (byte)
		buf.WriteByte(byte(count))
		// NBT data - empty for now
		buf.WriteByte(0) // TAG_End
	}

	packet := &Packet{
		ID:   0x12,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendPlayerPositionAndLookPacket syncs player position from server
func SendPlayerPositionAndLookPacket(conn net.Conn, x, y, z float64, yaw, pitch float32, flags byte, teleportID int32) error {
	var buf bytes.Buffer

	// X (double)
	binary.Write(&buf, binary.BigEndian, x)
	// Y (double)
	binary.Write(&buf, binary.BigEndian, y)
	// Z (double)
	binary.Write(&buf, binary.BigEndian, z)
	// Yaw (float)
	binary.Write(&buf, binary.BigEndian, yaw)
	// Pitch (float)
	binary.Write(&buf, binary.BigEndian, pitch)
	// Flags (byte) - which values are relative
	buf.WriteByte(flags)
	// Teleport ID (VarInt)
	WriteVarInt(&buf, VarInt(teleportID))

	packet := &Packet{
		ID:   0x46,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}
