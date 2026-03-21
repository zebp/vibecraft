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
}

type Player struct {
	Conn      net.Conn
	Username  string
	State     protocol.State
	KeepAlive time.Time
	EntityID  int32
}

func New(cfg Config) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{
		cfg:     cfg,
		ctx:     ctx,
		cancel:  cancel,
		players: make(map[string]*Player),
	}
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
	}

	s.players[username] = player
	slog.Info("player joined", "username", username, "count", len(s.players))
	return entityID, nil
}

func (s *Server) UnregisterPlayer(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.players, username)
	slog.Info("player left", "username", username, "count", len(s.players))
}

// Ensure Server implements protocol.SessionHandlers
var _ protocol.SessionHandlers = (*Server)(nil)
