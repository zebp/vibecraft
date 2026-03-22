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

	// Wait for Login Acknowledged (0x03) from client
	ackPacket, err := ReadPacket(s.conn)
	if err != nil {
		return fmt.Errorf("read login acknowledged: %w", err)
	}
	if ackPacket.ID != 0x03 {
		return fmt.Errorf("expected login acknowledged (0x03), got: 0x%02X", ackPacket.ID)
	}
	slog.Debug("received Login Acknowledged", "username", s.username)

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

	packet := &Packet{
		ID:   0x02,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) handleConfiguration() error {
	slog.Debug("configuration started", "username", s.username)
	packetCount := 0

	// Read client information and plugin messages first
	for {
		packet, err := ReadPacket(s.conn)
		if err != nil {
			return fmt.Errorf("read configuration packet: %w", err)
		}
		packetCount++

		DumpPacket("serverbound", packet)
		slog.Debug("configuration packet received",
			"count", packetCount,
			"id", fmt.Sprintf("0x%02X", packet.ID),
			"dataLen", len(packet.Data),
			"username", s.username)

		switch packet.ID {
		case 0x00: // Client information
			slog.Debug("client information received", "username", s.username)
			// After receiving client info and plugin messages, send our configuration
			if err := s.sendClientboundKnownPacks(); err != nil {
				return fmt.Errorf("send clientbound known packs: %w", err)
			}
			continue
		case 0x02: // Plugin message (configuration)
			slog.Debug("plugin message received", "username", s.username)
			continue
		case 0x07: // Serverbound Known Packs
			slog.Debug("serverbound known packs received", "username", s.username)
			// Send registry data and finish configuration
			if err := s.sendRegistryData(); err != nil {
				return fmt.Errorf("send registry data: %w", err)
			}
			if err := s.sendFinishConfiguration(); err != nil {
				return fmt.Errorf("send finish configuration: %w", err)
			}
			// Wait for client acknowledgement (Acknowledge Finish Configuration = 0x03)
			slog.Debug("waiting for finish configuration ack", "username", s.username)
			ack, err := ReadPacket(s.conn)
			if err != nil {
				return fmt.Errorf("read configuration ack: %w", err)
			}
			packetCount++
			DumpPacket("serverbound", ack)
			slog.Debug("received configuration ack", "id", fmt.Sprintf("0x%02X", ack.ID), "username", s.username)
			if ack.ID != 0x03 {
				return fmt.Errorf("expected ack finish config (0x03), got: 0x%02X (dec:%d)", ack.ID, ack.ID)
			}
			s.state = StatePlay
			slog.Debug("configuration complete, entering play state", "username", s.username)
			return nil
		default:
			return fmt.Errorf("unexpected configuration packet 0x%02X at packet #%d", packet.ID, packetCount)
		}
	}
}

func (s *Session) sendClientboundKnownPacks() error {
	// Clientbound Known Packs (0x0E) - tell client what packs we support
	var buf bytes.Buffer

	// Number of known packs
	WriteVarInt(&buf, 0)

	packet := &Packet{
		ID:   0x0E,
		Data: buf.Bytes(),
	}
	DumpPacket("clientbound", packet)
	slog.Debug("sending Clientbound Known Packs", "id", "0x0E", "username", s.username)
	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) sendRegistryData() error {
	// Send minimal registry data required for 1.21.10
	var buf bytes.Buffer

	// Registry ID
	WriteString(&buf, "minecraft:dimension_type")
	// Number of entries
	WriteVarInt(&buf, 1)
	// Entry name
	WriteString(&buf, "minecraft:overworld")
	// Has data - true, we need to provide actual registry data
	buf.WriteByte(1)

	// Write the dimension type data as NBT
	// This needs to be a proper NBT compound with all required fields
	dimensionNBT := s.encodeDimensionTypeNBT()
	WriteVarInt(&buf, VarInt(len(dimensionNBT)))
	buf.Write(dimensionNBT)

	packet := &Packet{
		ID:   0x07,
		Data: buf.Bytes(),
	}
	DumpPacket("clientbound", packet)
	slog.Debug("sending Registry Data", "id", "0x07", "username", s.username)

	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) sendFinishConfiguration() error {
	packet := &Packet{
		ID:   0x03,
		Data: []byte{},
	}
	DumpPacket("clientbound", packet)
	slog.Debug("sending Finish Configuration", "id", "0x03", "username", s.username)
	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) handlePlay() error {
	slog.Debug("entering play state", "username", s.username)

	// Register player and get entity ID
	entityID, err := s.handlers.RegisterPlayer(s.username, s.conn)
	if err != nil {
		s.sendDisconnect(err.Error())
		return err
	}
	s.entityID = entityID
	slog.Debug("player registered", "username", s.username, "entityID", entityID)
	defer s.handlers.UnregisterPlayer(s.username)

	// Send initial play state packets
	slog.Debug("sending login play packet", "username", s.username)
	if err := s.sendLoginPlay(); err != nil {
		return fmt.Errorf("send login play: %w", err)
	}

	// Send Player Info Update to add player to tab list (REQUIRED!)
	slog.Debug("sending player info update", "username", s.username)
	if err := s.sendPlayerInfoUpdate(); err != nil {
		return fmt.Errorf("send player info update: %w", err)
	}

	s.keepAlive = time.Now()

	// Send chunks to the player
	slog.Debug("sending chunks", "username", s.username)
	if err := s.sendChunks(); err != nil {
		return fmt.Errorf("send chunks: %w", err)
	}

	// Set initial position and broadcast to other players
	s.handlers.UpdatePlayerPosition(s.username, 0, 100, 0, 0, 0, true)

	// Sync player position (spawn at 0, 100, 0)
	slog.Debug("sending player position sync", "username", s.username)
	if err := SendPlayerPositionAndLookPacket(s.conn, 0, 100, 0, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("send position sync: %w", err)
	}

	// Send bundle delimiter to flush all initial packets
	if err := SendBundleDelimiter(s.conn); err != nil {
		return fmt.Errorf("send final bundle delimiter: %w", err)
	}

	slog.Debug("play state initialized, waiting for client packets", "username", s.username)

	// Handle play state packets
	packetCount := 0
	for {
		packet, err := ReadPacket(s.conn)
		if err != nil {
			return fmt.Errorf("read play packet: %w", err)
		}
		packetCount++

		if packetCount <= 5 || packet.ID != 0x18 {
			// Log first 5 packets and any non-keepalive packets
			DumpPacket("serverbound", packet)
			slog.Debug("play packet received",
				"count", packetCount,
				"id", fmt.Sprintf("0x%02X", packet.ID),
				"username", s.username)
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

		// Handle other play packets - just log them for now
		slog.Debug("unhandled play packet", "id", fmt.Sprintf("0x%02X", packet.ID), "username", s.username)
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
	slog.Debug("sending Login Play packet", "username", s.username)

	// Send login play packet with spawn information
	var buf bytes.Buffer

	// Entity ID - use the registered entity ID
	binary.Write(&buf, binary.BigEndian, s.entityID)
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
	// Enforces secure chat (added in 1.21)
	buf.WriteByte(0)

	packet := &Packet{
		ID:   0x30,
		Data: buf.Bytes(),
	}

	DumpPacket("clientbound", packet)
	if _, err := packet.WriteTo(s.conn); err != nil {
		return fmt.Errorf("write login play: %w", err)
	}

	// Send bundle delimiter to group packets
	if err := SendBundleDelimiter(s.conn); err != nil {
		return fmt.Errorf("send bundle delimiter after login play: %w", err)
	}

	// Send player abilities (creative mode flying)
	slog.Debug("sending Player Abilities", "username", s.username)
	return s.sendPlayerAbilities()
}

func (s *Session) sendPlayerAbilities() error {
	slog.Debug("sending Player Abilities packet", "username", s.username)

	var buf bytes.Buffer

	// Flags: invulnerable, flying, allow flying, creative mode
	buf.WriteByte(0x0F)
	// Flying speed
	binary.Write(&buf, binary.BigEndian, float32(0.05))
	// Field of view modifier
	binary.Write(&buf, binary.BigEndian, float32(0.1))

	packet := &Packet{
		ID:   0x3E,
		Data: buf.Bytes(),
	}

	DumpPacket("clientbound", packet)
	_, err := packet.WriteTo(s.conn)
	if err != nil {
		return fmt.Errorf("write player abilities: %w", err)
	}
	return nil
}

func (s *Session) sendDisconnect(reason string) {
	var buf bytes.Buffer
	WriteString(&buf, fmt.Sprintf(`{"text":"%s"}`, reason))

	packet := &Packet{
		ID:   0x20,
		Data: buf.Bytes(),
	}

	packet.WriteTo(s.conn)
}

func (s *Session) sendPlayerInfoUpdate() error {
	// Player Info Update (0x44) - adds player to tab list
	var buf bytes.Buffer

	// Actions bitmask: 0x01 (Add Player) | 0x04 (Update Game Mode) | 0x08 (Update Listed)
	buf.WriteByte(0x0D) // Actions: Add Player + Update Game Mode + Update Listed

	// Number of players
	WriteVarInt(&buf, 1)

	// Player UUID (16 bytes)
	uuid := generateOfflineUUID(s.username)
	buf.Write(uuid[:])

	// Add Player action fields:
	// Username
	WriteString(&buf, s.username)
	// Number of properties (VarInt) - 0 for offline mode
	WriteVarInt(&buf, 0)

	// Update Game Mode action fields:
	// Game mode (VarInt) - 1 = Creative
	WriteVarInt(&buf, 1)

	// Update Listed action fields:
	// Listed (Boolean) - true
	buf.WriteByte(1)

	packet := &Packet{
		ID:   0x44,
		Data: buf.Bytes(),
	}

	DumpPacket("clientbound", packet)
	slog.Debug("sending Player Info Update", "id", "0x44", "username", s.username)
	_, err := packet.WriteTo(s.conn)
	return err
}

func (s *Session) encodeDimensionTypeNBT() []byte {
	// Build proper NBT compound for dimension type
	// Tags: 0x01=Byte, 0x03=Int, 0x05=Float, 0x06=Double, 0x08=String, 0x0A=Compound, 0x00=End
	var buf bytes.Buffer

	// TAG_Compound start with name
	buf.WriteByte(0x0A) // TAG_Compound
	buf.WriteByte(0x00) // Name length high
	buf.WriteByte(0x00) // Name length low (empty name)

	// natural: true (byte)
	buf.WriteByte(0x01) // Byte tag
	buf.WriteByte(0x00) // Name length high
	buf.WriteByte(0x07) // Name length low (7 bytes for "natural")
	buf.WriteString("natural")
	buf.WriteByte(0x01) // Value: true

	// ambient_light: 1.0 (float)
	buf.WriteByte(0x05) // Float tag
	buf.WriteByte(0x00)
	buf.WriteByte(0x0D) // 13 bytes for "ambient_light"
	buf.WriteString("ambient_light")
	binary.Write(&buf, binary.BigEndian, float32(1.0))

	// has_skylight: true (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x0B) // 11 bytes for "has_skylight"
	buf.WriteString("has_skylight")
	buf.WriteByte(0x01)

	// has_ceiling: false (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x0B) // 11 bytes for "has_ceiling"
	buf.WriteString("has_ceiling")
	buf.WriteByte(0x00)

	// ultrawarm: false (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x09) // 9 bytes for "ultrawarm"
	buf.WriteString("ultrawarm")
	buf.WriteByte(0x00)

	// coordinate_scale: 1.0 (double)
	buf.WriteByte(0x06) // Double tag
	buf.WriteByte(0x00)
	buf.WriteByte(0x10) // 16 bytes for "coordinate_scale"
	buf.WriteString("coordinate_scale")
	binary.Write(&buf, binary.BigEndian, float64(1.0))

	// bed_works: true (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x09) // 9 bytes for "bed_works"
	buf.WriteString("bed_works")
	buf.WriteByte(0x01)

	// respawn_anchor_works: true (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x14) // 20 bytes for "respawn_anchor_works"
	buf.WriteString("respawn_anchor_works")
	buf.WriteByte(0x01)

	// min_y: -64 (int)
	buf.WriteByte(0x03) // Int tag
	buf.WriteByte(0x00)
	buf.WriteByte(0x05) // 5 bytes for "min_y"
	buf.WriteString("min_y")
	binary.Write(&buf, binary.BigEndian, int32(-64))

	// height: 384 (int)
	buf.WriteByte(0x03)
	buf.WriteByte(0x00)
	buf.WriteByte(0x06) // 6 bytes for "height"
	buf.WriteString("height")
	binary.Write(&buf, binary.BigEndian, int32(384))

	// logical_height: 384 (int)
	buf.WriteByte(0x03)
	buf.WriteByte(0x00)
	buf.WriteByte(0x0D) // 13 bytes for "logical_height"
	buf.WriteString("logical_height")
	binary.Write(&buf, binary.BigEndian, int32(384))

	// infiniburn: "#minecraft:infiniburn_overworld" (string)
	infiniburn := "#minecraft:infiniburn_overworld"
	buf.WriteByte(0x08) // String tag
	buf.WriteByte(0x00)
	buf.WriteByte(0x0B) // 11 bytes for "infiniburn"
	buf.WriteString("infiniburn")
	binary.Write(&buf, binary.BigEndian, int16(len(infiniburn)))
	buf.WriteString(infiniburn)

	// effects: "minecraft:overworld" (string)
	effects := "minecraft:overworld"
	buf.WriteByte(0x08)
	buf.WriteByte(0x00)
	buf.WriteByte(0x07) // 7 bytes for "effects"
	buf.WriteString("effects")
	binary.Write(&buf, binary.BigEndian, int16(len(effects)))
	buf.WriteString(effects)

	// piglin_safe: false (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x0B) // 11 bytes for "piglin_safe"
	buf.WriteString("piglin_safe")
	buf.WriteByte(0x00)

	// has_raids: true (byte)
	buf.WriteByte(0x01)
	buf.WriteByte(0x00)
	buf.WriteByte(0x09) // 9 bytes for "has_raids"
	buf.WriteString("has_raids")
	buf.WriteByte(0x01)

	// monster_spawn_block_light_limit: 0 (int)
	buf.WriteByte(0x03)
	buf.WriteByte(0x00)
	buf.WriteByte(0x1F) // 31 bytes for "monster_spawn_block_light_limit"
	buf.WriteString("monster_spawn_block_light_limit")
	binary.Write(&buf, binary.BigEndian, int32(0))

	// monster_spawn_light_level: 0 compound (int min, int max)
	buf.WriteByte(0x03)
	buf.WriteByte(0x00)
	buf.WriteByte(0x19) // 25 bytes for "monster_spawn_light_level"
	buf.WriteString("monster_spawn_light_level")
	binary.Write(&buf, binary.BigEndian, int32(0))

	// TAG_End
	buf.WriteByte(0x00)

	return buf.Bytes()
}

func (s *Session) sendChunks() error {
	slog.Debug("sending chunks", "username", s.username)

	// Get the world from handlers
	w, ok := s.handlers.GetWorld().(*world.World)
	if !ok {
		slog.Debug("no world available, skipping chunks", "username", s.username)
		return nil
	}

	// Send chunks in a radius around spawn (0, 0)
	const viewDistance = 3
	chunkCount := 0
	for x := -viewDistance; x <= viewDistance; x++ {
		for z := -viewDistance; z <= viewDistance; z++ {
			chunk := w.GetChunk(int32(x), int32(z))
			slog.Debug("sending chunk", "x", x, "z", z, "username", s.username)
			if err := SendChunkDataPacket(s.conn, chunk); err != nil {
				return fmt.Errorf("send chunk %d,%d: %w", x, z, err)
			}
			chunkCount++
		}
	}

	// Set the center chunk
	slog.Debug("sending center chunk", "username", s.username)
	if err := SendCenterChunkPacket(s.conn, 0, 0); err != nil {
		return fmt.Errorf("send center chunk: %w", err)
	}

	slog.Debug("chunks sent", "count", chunkCount, "username", s.username)
	return nil
}
