package protocol

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"time"

	"zebp.dev/vibecraft/pkg/world"
)

// Session manages a single client connection through all protocol states
type Session struct {
	conn      net.Conn
	state     State
	handlers  SessionHandlers
	username  string
	entityID  int32
	keepAlive time.Time
}

// SessionHandlers provides callbacks for session events
type SessionHandlers interface {
	RegisterPlayer(username string, conn net.Conn) (entityID int32, err error)
	UnregisterPlayer(username string)
	UpdatePlayerPosition(username string, x, y, z float64, yaw, pitch float32, onGround bool)
	GetWorld() interface{}
	BroadcastBlockChange(x, y, z int32, blockID uint16)
	BroadcastChatMessage(senderUsername string, message string)
}

func NewSession(conn net.Conn, handlers SessionHandlers) *Session {
	return &Session{
		conn:     conn,
		state:    StateHandshake,
		handlers: handlers,
	}
}

func (s *Session) Run() error {
	for {
		switch s.state {
		case StateHandshake:
			if err := s.handleHandshake(); err != nil {
				return fmt.Errorf("handshake: %w", err)
			}
		case StateStatus:
			if err := HandleStatus(s.conn); err != nil {
				return fmt.Errorf("status: %w", err)
			}
			return nil
		case StateLogin:
			if err := s.handleLogin(); err != nil {
				return fmt.Errorf("login: %w", err)
			}
		case StateConfiguration:
			if err := s.handleConfiguration(); err != nil {
				return fmt.Errorf("configuration: %w", err)
			}
		case StatePlay:
			if err := s.handlePlay(); err != nil {
				return fmt.Errorf("play: %w", err)
			}
			return nil
		default:
			return fmt.Errorf("unknown state: %v", s.state)
		}
	}
}

func (s *Session) handleHandshake() error {
	packet, err := ReadPacket(s.conn)
	if err != nil {
		return fmt.Errorf("read handshake packet: %w", err)
	}

	if packet.ID != 0x00 {
		return fmt.Errorf("unexpected packet ID in handshake: %d", packet.ID)
	}

	handshake, err := ReadHandshakePacket(packet.Data)
	if err != nil {
		return fmt.Errorf("parse handshake: %w", err)
	}

	// Check protocol version
	if handshake.ProtocolVersion != 773 {
		return fmt.Errorf("unsupported protocol version: %d (expected 773)", handshake.ProtocolVersion)
	}

	// Transition to next state
	switch handshake.NextState {
	case 1:
		s.state = StateStatus
	case 2:
		s.state = StateLogin
	default:
		return fmt.Errorf("invalid next state: %d", handshake.NextState)
	}

	return nil
}

func (s *Session) handleLogin() error {
	// Read login start packet
	packet, err := ReadPacket(s.conn)
	if err != nil {
		return fmt.Errorf("read login start: %w", err)
	}

	if packet.ID != 0x00 {
		return fmt.Errorf("unexpected packet ID in login: %d", packet.ID)
	}

	// Parse username
	buf := bytes.NewReader(packet.Data)
	usernameLen, err := ReadVarInt(buf)
	if err != nil {
		return fmt.Errorf("read username length: %w", err)
	}

	usernameBytes := make([]byte, int(usernameLen))
	if _, err := buf.Read(usernameBytes); err != nil {
		return fmt.Errorf("read username: %w", err)
	}

	s.username = string(usernameBytes)

	// Send login success (offline mode - no encryption)
	if err := s.sendLoginSuccess(); err != nil {
		return fmt.Errorf("send login success: %w", err)
	}

	// Transition to configuration
	s.state = StateConfiguration
	return nil
}

func (s *Session) sendLoginSuccess() error {
	var buf bytes.Buffer

	// UUID (16 bytes) - use offline mode UUID
	uuid := generateOfflineUUID(s.username)
	buf.Write(uuid[:])

	// Username
	WriteString(&buf, s.username)

	// Number of properties (VarInt) - 0 for offline mode
	WriteVarInt(&buf, 0)

	// Strict error handling (boolean) - false
	buf.WriteByte(0)

	packet := &Packet{
		ID:   0x02,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) handleConfiguration() error {
	// Client sends plugin messages and known packs
	// We need to acknowledge and then send server configuration

	// Read client information
	for {
		packet, err := ReadPacket(s.conn)
		if err != nil {
			return fmt.Errorf("read configuration packet: %w", err)
		}

		switch packet.ID {
		case 0x00: // Client information
			// Acknowledge
			if err := s.sendConfigurationAck(); err != nil {
				return err
			}
		case 0x01: // Plugin message
			// Acknowledge
			if err := s.sendConfigurationAck(); err != nil {
				return err
			}
		case 0x02: // Known packs
			// Send registry data and finish configuration
			if err := s.sendRegistryData(); err != nil {
				return err
			}
			if err := s.sendFinishConfiguration(); err != nil {
				return err
			}
			// Wait for client acknowledgement
			ack, err := ReadPacket(s.conn)
			if err != nil {
				return fmt.Errorf("read configuration ack: %w", err)
			}
			if ack.ID != 0x03 {
				return fmt.Errorf("unexpected packet during finish: %d", ack.ID)
			}
			s.state = StatePlay
			return nil
		default:
			return fmt.Errorf("unexpected configuration packet: %d", packet.ID)
		}
	}
}

func (s *Session) sendConfigurationAck() error {
	packet := &Packet{
		ID:   0x03,
		Data: []byte{},
	}
	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) sendRegistryData() error {
	// Send minimal registry data required for 1.21.10
	// This is a simplified version - we need to send dimension type and biome registries

	// For now, send empty registry data as a placeholder
	// In a full implementation, this would include dimension types, biomes, etc.
	var buf bytes.Buffer

	// Registry ID
	WriteString(&buf, "minecraft:dimension_type")
	// Number of entries
	WriteVarInt(&buf, 1)
	// Entry name
	WriteString(&buf, "minecraft:overworld")
	// Has data
	buf.WriteByte(1)
	// Data (simplified)
	WriteVarInt(&buf, 0)

	packet := &Packet{
		ID:   0x07,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) sendFinishConfiguration() error {
	packet := &Packet{
		ID:   0x03,
		Data: []byte{},
	}
	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) handlePlay() error {
	// Register player and get entity ID
	entityID, err := s.handlers.RegisterPlayer(s.username, s.conn)
	if err != nil {
		s.sendDisconnect(err.Error())
		return err
	}
	s.entityID = entityID
	defer s.handlers.UnregisterPlayer(s.username)

	// Send initial play state packets
	if err := s.sendLoginPlay(); err != nil {
		return fmt.Errorf("send login play: %w", err)
	}

	s.keepAlive = time.Now()

	// Send chunks to the player
	if err := s.sendChunks(); err != nil {
		return fmt.Errorf("send chunks: %w", err)
	}

	// Set initial position and broadcast to other players
	s.handlers.UpdatePlayerPosition(s.username, 0, 100, 0, 0, 0, true)

	// Sync player position (spawn at 0, 100, 0)
	if err := SendPlayerPositionAndLookPacket(s.conn, 0, 100, 0, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("send position sync: %w", err)
	}

	// Handle play state packets
	for {
		packet, err := ReadPacket(s.conn)
		if err != nil {
			return fmt.Errorf("read play packet: %w", err)
		}

		// Handle keep alive responses
		if packet.ID == 0x18 {
			s.keepAlive = time.Now()
			continue
		}

		// Handle player position (0x18)
		if packet.ID == 0x18 {
			if err := s.handlePlayerPosition(packet.Data); err != nil {
				return fmt.Errorf("handle position: %w", err)
			}
			continue
		}

		// Handle player position and look (0x19)
		if packet.ID == 0x19 {
			if err := s.handlePlayerPositionAndLook(packet.Data); err != nil {
				return fmt.Errorf("handle position/look: %w", err)
			}
			continue
		}

		// Handle player look (0x1A)
		if packet.ID == 0x1A {
			if err := s.handlePlayerLook(packet.Data); err != nil {
				return fmt.Errorf("handle look: %w", err)
			}
			continue
		}

		// Handle player digging (0x1A) - actually 0x1A is player digging in 1.21.10
		if packet.ID == 0x1A {
			if err := s.handlePlayerDigging(packet.Data); err != nil {
				return fmt.Errorf("handle digging: %w", err)
			}
			continue
		}

		// Handle block placement (0x38 Use Item On)
		if packet.ID == 0x38 {
			if err := s.handleUseItemOn(packet.Data); err != nil {
				return fmt.Errorf("handle use item: %w", err)
			}
			continue
		}

		// Handle chat message (0x05)
		if packet.ID == 0x05 {
			if err := s.handleChatMessage(packet.Data); err != nil {
				slog.Warn("chat message rejected", "username", s.username, "error", err)
			}
			continue
		}

		// Handle other play packets
	}
}

func (s *Session) handlePlayerPosition(data []byte) error {
	buf := bytes.NewReader(data)

	var x, y, z float64
	if err := binary.Read(buf, binary.BigEndian, &x); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &y); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &z); err != nil {
		return err
	}

	var onGround byte
	if err := binary.Read(buf, binary.BigEndian, &onGround); err != nil {
		return err
	}

	s.handlers.UpdatePlayerPosition(s.username, x, y, z, 0, 0, onGround == 1)
	return nil
}

func (s *Session) handlePlayerPositionAndLook(data []byte) error {
	buf := bytes.NewReader(data)

	var x, y, z float64
	if err := binary.Read(buf, binary.BigEndian, &x); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &y); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &z); err != nil {
		return err
	}

	var yaw, pitch float32
	if err := binary.Read(buf, binary.BigEndian, &yaw); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &pitch); err != nil {
		return err
	}

	var onGround byte
	if err := binary.Read(buf, binary.BigEndian, &onGround); err != nil {
		return err
	}

	s.handlers.UpdatePlayerPosition(s.username, x, y, z, yaw, pitch, onGround == 1)
	return nil
}

func (s *Session) handlePlayerLook(data []byte) error {
	buf := bytes.NewReader(data)

	var yaw, pitch float32
	if err := binary.Read(buf, binary.BigEndian, &yaw); err != nil {
		return err
	}
	if err := binary.Read(buf, binary.BigEndian, &pitch); err != nil {
		return err
	}

	var onGround byte
	if err := binary.Read(buf, binary.BigEndian, &onGround); err != nil {
		return err
	}

	s.handlers.UpdatePlayerPosition(s.username, 0, 0, 0, yaw, pitch, onGround == 1)
	return nil
}

func (s *Session) handlePlayerDigging(data []byte) error {
	digging, err := ReadPlayerDiggingPacket(data)
	if err != nil {
		return err
	}

	// Status 0 = started digging, 1 = cancelled digging, 2 = finished digging
	if digging.Status == 0 || digging.Status == 2 {
		w, ok := s.handlers.GetWorld().(interface {
			SetBlockAt(x, y, z int32, block uint16)
		})
		if ok {
			w.SetBlockAt(digging.X, digging.Y, digging.Z, 0) // 0 = air
			s.handlers.BroadcastBlockChange(digging.X, digging.Y, digging.Z, 0)
		}
	}

	return nil
}

func (s *Session) handleUseItemOn(data []byte) error {
	itemOn, err := ReadUseItemOnPacket(data)
	if err != nil {
		return err
	}

	// Calculate the position of the new block based on face
	var newX, newY, newZ int32
	newX = itemOn.X
	newY = itemOn.Y
	newZ = itemOn.Z

	switch itemOn.Face {
	case 0: // Bottom
		newY--
	case 1: // Top
		newY++
	case 2: // North
		newZ--
	case 3: // South
		newZ++
	case 4: // West
		newX--
	case 5: // East
		newX++
	}

	w, ok := s.handlers.GetWorld().(interface {
		SetBlockAt(x, y, z int32, block uint16)
	})
	if ok {
		// Place stone block (ID 1) for now - in creative mode players can place any block
		w.SetBlockAt(newX, newY, newZ, 1) // 1 = stone
		s.handlers.BroadcastBlockChange(newX, newY, newZ, 1)
	}

	return nil
}

func (s *Session) handleChatMessage(data []byte) error {
	msg, err := ReadChatMessagePacket(data)
	if err != nil {
		return err
	}

	// Broadcast the chat message to all players
	s.handlers.BroadcastChatMessage(s.username, msg.Message)
	return nil
}

func (s *Session) sendLoginPlay() error {
	// Send login play packet with spawn information
	var buf bytes.Buffer

	// Entity ID
	binary.Write(&buf, binary.BigEndian, int32(1))
	// Is hardcore
	buf.WriteByte(0)
	// Dimension count
	WriteVarInt(&buf, 1)
	WriteString(&buf, "minecraft:overworld")
	// Max players (ignored by client)
	WriteVarInt(&buf, 8)
	// View distance
	WriteVarInt(&buf, 10)
	// Simulation distance
	WriteVarInt(&buf, 10)
	// Reduced debug info
	buf.WriteByte(0)
	// Enable respawn screen
	buf.WriteByte(1)
	// Limited crafting
	buf.WriteByte(0)
	// Dimension type
	WriteVarInt(&buf, 0)
	// Dimension name
	WriteString(&buf, "minecraft:overworld")
	// Hashed seed
	binary.Write(&buf, binary.BigEndian, int64(1337))
	// Game mode
	buf.WriteByte(1) // Creative
	// Previous game mode
	buf.WriteByte(1)
	// Is debug
	buf.WriteByte(0)
	// Is flat
	buf.WriteByte(0)
	// Has death location
	buf.WriteByte(0)
	// Portal cooldown
	WriteVarInt(&buf, 0)

	packet := &Packet{
		ID:   0x2B,
		Data: buf.Bytes(),
	}

	if _, err := packet.WriteTo(s.conn); err != nil {
		return err
	}

	// Send player abilities (creative mode flying)
	return s.sendPlayerAbilities()
}

func (s *Session) sendPlayerAbilities() error {
	var buf bytes.Buffer

	// Flags: invulnerable, flying, allow flying, creative mode
	buf.WriteByte(0x0F)
	// Flying speed
	binary.Write(&buf, binary.BigEndian, float32(0.05))
	// Field of view modifier
	binary.Write(&buf, binary.BigEndian, float32(0.1))

	packet := &Packet{
		ID:   0x36,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) sendDisconnect(reason string) {
	var buf bytes.Buffer
	WriteString(&buf, fmt.Sprintf(`{"text":"%s"}`, reason))

	packet := &Packet{
		ID:   0x1B,
		Data: buf.Bytes(),
	}

	packet.WriteTo(s.conn)
}

func (s *Session) sendChunks() error {
	// Get the world from handlers
	w, ok := s.handlers.GetWorld().(*world.World)
	if !ok {
		return nil
	}

	// Send chunks in a radius around spawn (0, 0)
	const viewDistance = 3
	for x := -viewDistance; x <= viewDistance; x++ {
		for z := -viewDistance; z <= viewDistance; z++ {
			chunk := w.GetChunk(int32(x), int32(z))
			if err := SendChunkDataPacket(s.conn, chunk); err != nil {
				return fmt.Errorf("send chunk %d,%d: %w", x, z, err)
			}
		}
	}

	// Set the center chunk
	if err := SendCenterChunkPacket(s.conn, 0, 0); err != nil {
		return fmt.Errorf("send center chunk: %w", err)
	}

	return nil
}
