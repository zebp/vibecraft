package protocol

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
)

// VarInt is a variable-length integer encoding used by Minecraft
type VarInt int32

func ReadVarInt(r io.Reader) (VarInt, error) {
	var result int32
	var bytesRead int
	buf := make([]byte, 1)
	for {
		if _, err := r.Read(buf); err != nil {
			return 0, err
		}
		b := buf[0]
		bytesRead++
		result |= int32(b&0x7F) << (7 * (bytesRead - 1))
		if bytesRead > 5 {
			return 0, fmt.Errorf("VarInt too big")
		}
		if b&0x80 == 0 {
			break
		}
	}
	return VarInt(result), nil
}

func (v VarInt) WriteTo(w io.Writer) (int64, error) {
	val := uint32(v)
	var written int64
	for {
		b := byte(val & 0x7F)
		val >>= 7
		if val != 0 {
			b |= 0x80
		}
		if _, err := w.Write([]byte{b}); err != nil {
			return written, err
		}
		written++
		if val == 0 {
			break
		}
	}
	return written, nil
}

func (v VarInt) Bytes() []byte {
	var buf bytes.Buffer
	v.WriteTo(&buf)
	return buf.Bytes()
}

// Packet represents a Minecraft protocol packet
type Packet struct {
	ID   VarInt
	Data []byte
}

func ReadPacket(r io.Reader) (*Packet, error) {
	length, err := ReadVarInt(r)
	if err != nil {
		return nil, err
	}

	data := make([]byte, int(length))
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}

	buf := bytes.NewReader(data)
	packetID, err := ReadVarInt(buf)
	if err != nil {
		return nil, err
	}

	remainingData := make([]byte, buf.Len())
	buf.Read(remainingData)

	return &Packet{
		ID:   packetID,
		Data: remainingData,
	}, nil
}

func (p *Packet) WriteTo(w io.Writer) (int64, error) {
	var buf bytes.Buffer
	p.ID.WriteTo(&buf)
	buf.Write(p.Data)

	length := VarInt(buf.Len())
	written, err := length.WriteTo(w)
	if err != nil {
		return written, err
	}
	n, err := w.Write(buf.Bytes())
	written += int64(n)
	return written, err
}

// State represents the connection state
type State int

const (
	StateHandshake State = iota
	StateStatus
	StateLogin
	StateConfiguration
	StatePlay
)

// String returns the state name
func (s State) String() string {
	switch s {
	case StateHandshake:
		return "HANDSHAKE"
	case StateStatus:
		return "STATUS"
	case StateLogin:
		return "LOGIN"
	case StateConfiguration:
		return "CONFIGURATION"
	case StatePlay:
		return "PLAY"
	default:
		return "UNKNOWN"
	}
}

// LoggingConn wraps a net.Conn to log all packets
type LoggingConn struct {
	net.Conn
	state    State
	username string
}

func NewLoggingConn(conn net.Conn, state State) *LoggingConn {
	return &LoggingConn{Conn: conn, state: state}
}

func (lc *LoggingConn) SetUsername(username string) {
	lc.username = username
}

func (lc *LoggingConn) SetState(state State) {
	lc.state = state
}

func (lc *LoggingConn) Read(b []byte) (n int, err error) {
	n, err = lc.Conn.Read(b)
	if n > 0 {
		slog.Debug("raw read", "bytes", n, "state", lc.state.String(), "username", lc.username)
	}
	return n, err
}

func (lc *LoggingConn) Write(b []byte) (n int, err error) {
	n, err = lc.Conn.Write(b)
	if n > 0 {
		slog.Debug("raw write", "bytes", n, "hex", hex.EncodeToString(b[:min(50, len(b))]), "state", lc.state.String(), "username", lc.username)
	}
	return n, err
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
