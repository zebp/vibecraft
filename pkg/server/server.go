package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"zebp.dev/vibecraft/pkg/protocol"
	"zebp.dev/vibecraft/pkg/world"
)

const (
	ProtocolVersion = 773
	GameVersion     = "1.21.10"
)

type Server struct {
	cfg       Config
	ctx       context.Context
	cancel    context.CancelFunc
	ln        net.Listener
	players   map[string]*Player
	mu        sync.RWMutex
	entityIDs atomic.Int32
	world     *world.World
}

type Player struct {
	Conn       net.Conn
	Username   string
	State      protocol.State
	KeepAlive  time.Time
	EntityID   int32
	X, Y, Z    float64
	Yaw, Pitch float32
	OnGround   bool
}

func New(cfg Config) (*Server, error) {
	ctx, cancel := context.WithCancel(context.Background())

	w, err := world.New(cfg.WorldDir)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create world: %w", err)
	}

	return &Server{
		cfg:     cfg,
		ctx:     ctx,
		cancel:  cancel,
		players: make(map[string]*Player),
		world:   w,
	}, nil
}

func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}
	s.ln = ln

	slog.Info("vibecraft server started", "addr", s.cfg.ListenAddr, "version", GameVersion)

	go s.acceptLoop()
	go s.keepAliveLoop()

	<-s.ctx.Done()
	return nil
}

func (s *Server) Stop() {
	s.cancel()
	if s.ln != nil {
		s.ln.Close()
	}

	// Save world on shutdown
	if s.world != nil {
		slog.Info("saving world...")
		if err := s.world.Save(); err != nil {
			slog.Error("failed to save world", "error", err)
		}
		if err := s.world.Close(); err != nil {
			slog.Error("failed to close world", "error", err)
		}
	}
}

func (s *Server) acceptLoop() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			slog.Error("accept failed", "error", err)
			continue
		}

		go s.handleConnection(conn)
	}
}

func (s *Server) handleConnection(conn net.Conn) {
	defer conn.Close()

	clientAddr := conn.RemoteAddr().String()
	slog.Info("player connected", "addr", clientAddr)

	session := protocol.NewSession(conn, s)
	if err := session.Run(); err != nil {
		slog.Warn("session ended", "addr", clientAddr, "error", err)
	}

	slog.Info("player disconnected", "addr", clientAddr)
}

func (s *Server) keepAliveLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.checkKeepAlives()
		}
	}
}

func (s *Server) checkKeepAlives() {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	for _, p := range s.players {
		if now.Sub(p.KeepAlive) > 30*time.Second {
			slog.Warn("player timed out", "username", p.Username)
			p.Conn.Close()
		}
	}
}

func (s *Server) RegisterPlayer(username string, conn net.Conn) (int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.players[username]; exists {
		return 0, fmt.Errorf("player already connected: %s", username)
	}

	entityID := s.entityIDs.Add(1)
	player := &Player{
		Conn:      conn,
		Username:  username,
		State:     protocol.StatePlay,
		KeepAlive: time.Now(),
		EntityID:  entityID,
		X:         0,
		Y:         100,
		Z:         0,
		Yaw:       0,
		Pitch:     0,
		OnGround:  false,
	}

	s.players[username] = player

	// Broadcast player spawn to other players (outside lock)
	go s.broadcastPlayerSpawnUnsafe(player)

	slog.Info("player joined", "username", username, "count", len(s.players))
	return entityID, nil
}

func (s *Server) broadcastPlayerSpawnUnsafe(newPlayer *Player) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Send existing players to new player
	for _, existing := range s.players {
		if existing.Username != newPlayer.Username {
			protocol.SendPlayerInfoPacket(newPlayer.Conn, existing.Username, existing.EntityID)
			protocol.SendSpawnPlayerPacket(newPlayer.Conn, existing.EntityID, existing.X, existing.Y, existing.Z, existing.Yaw, existing.Pitch)
		}
	}

	// Send new player to all existing players
	for _, existing := range s.players {
		if existing.Username != newPlayer.Username {
			protocol.SendPlayerInfoPacket(existing.Conn, newPlayer.Username, newPlayer.EntityID)
			protocol.SendSpawnPlayerPacket(existing.Conn, newPlayer.EntityID, newPlayer.X, newPlayer.Y, newPlayer.Z, newPlayer.Yaw, newPlayer.Pitch)
		}
	}
}

func (s *Server) UnregisterPlayer(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	player, exists := s.players[username]
	if !exists {
		return
	}

	// Broadcast player despawn to all other players
	for _, other := range s.players {
		if other.Username != username {
			protocol.SendRemoveEntityPacket(other.Conn, player.EntityID)
		}
	}

	delete(s.players, username)
	slog.Info("player left", "username", username, "count", len(s.players))
}

// UpdatePlayerPosition updates a player's position and broadcasts to others
func (s *Server) UpdatePlayerPosition(username string, x, y, z float64, yaw, pitch float32, onGround bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	player, exists := s.players[username]
	if !exists {
		return
	}

	// Check if position changed significantly (more than 1/8 block)
	dx := x - player.X
	dy := y - player.Y
	dz := z - player.Z
	dyaw := yaw - player.Yaw
	dpitch := pitch - player.Pitch

	moved := dx*dx+dy*dy+dz*dz > 0.015625 || dyaw != 0 || dpitch != 0

	player.X = x
	player.Y = y
	player.Z = z
	player.Yaw = yaw
	player.Pitch = pitch
	player.OnGround = onGround

	if moved {
		// Broadcast to other players
		for _, other := range s.players {
			if other.Username != username {
				protocol.SendEntityPositionPacket(other.Conn, player.EntityID, x, y, z, yaw, pitch, onGround)
			}
		}
	}
}

// GetPlayerCount returns the current number of connected players
func (s *Server) GetPlayerCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.players)
}

// GetAllPlayers returns a snapshot of all connected players
func (s *Server) GetAllPlayers() []*Player {
	s.mu.RLock()
	defer s.mu.RUnlock()

	players := make([]*Player, 0, len(s.players))
	for _, p := range s.players {
		players = append(players, p)
	}
	return players
}

// GetWorld returns the world instance
func (s *Server) GetWorld() interface{} {
	return s.world
}

// BroadcastBlockChange broadcasts a block change to all connected players
func (s *Server) BroadcastBlockChange(x, y, z int32, blockID uint16) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, player := range s.players {
		protocol.SendBlockUpdatePacket(player.Conn, x, y, z, blockID)
	}
}

// BroadcastChatMessage broadcasts a chat message to all connected players
func (s *Server) BroadcastChatMessage(senderUsername string, message string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	slog.Info("chat message", "username", senderUsername, "message", message)

	for _, player := range s.players {
		if err := protocol.SendChatMessagePacket(player.Conn, senderUsername, message); err != nil {
			slog.Warn("failed to send chat message", "target", player.Username, "error", err)
		}
	}
}

// Ensure Server implements protocol.SessionHandlers
var _ protocol.SessionHandlers = (*Server)(nil)
