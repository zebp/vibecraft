package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
)

// HandshakePacket represents the initial handshake
type HandshakePacket struct {
	ProtocolVersion VarInt
	ServerAddress   string
	ServerPort      uint16
	NextState       VarInt
}

func ReadHandshakePacket(data []byte) (*HandshakePacket, error) {
	buf := bytes.NewReader(data)

	protoVersion, err := ReadVarInt(buf)
	if err != nil {
		return nil, fmt.Errorf("read protocol version: %w", err)
	}

	addrLen, err := ReadVarInt(buf)
	if err != nil {
		return nil, fmt.Errorf("read address length: %w", err)
	}

	addrBytes := make([]byte, int(addrLen))
	if _, err := buf.Read(addrBytes); err != nil {
		return nil, fmt.Errorf("read address: %w", err)
	}

	var port uint16
	if err := binary.Read(buf, binary.BigEndian, &port); err != nil {
		return nil, fmt.Errorf("read port: %w", err)
	}

	nextState, err := ReadVarInt(buf)
	if err != nil {
		return nil, fmt.Errorf("read next state: %w", err)
	}

	return &HandshakePacket{
		ProtocolVersion: protoVersion,
		ServerAddress:   string(addrBytes),
		ServerPort:      port,
		NextState:       nextState,
	}, nil
}

// StatusResponse represents the server status for ping requests
type StatusResponse struct {
	Version struct {
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	} `json:"version"`
	Players struct {
		Max    int `json:"max"`
		Online int `json:"online"`
	} `json:"players"`
	Description struct {
		Text string `json:"text"`
	} `json:"description"`
}

func BuildStatusResponse() []byte {
	resp := StatusResponse{}
	resp.Version.Name = "1.21.10"
	resp.Version.Protocol = 773
	resp.Players.Max = 8
	resp.Players.Online = 0
	resp.Description.Text = "Vibecraft Server"

	data, _ := json.Marshal(resp)
	return data
}

func HandleStatus(conn net.Conn) error {
	// Read status request
	packet, err := ReadPacket(conn)
	if err != nil {
		return fmt.Errorf("read status request: %w", err)
	}

	if packet.ID != 0x00 {
		return fmt.Errorf("unexpected packet ID in status: %d", packet.ID)
	}

	// Send status response
	respData := BuildStatusResponse()
	respPacket := &Packet{
		ID:   0x00,
		Data: respData,
	}
	if _, err := respPacket.WriteTo(conn); err != nil {
		return fmt.Errorf("send status response: %w", err)
	}

	// Read ping request
	pingPacket, err := ReadPacket(conn)
	if err != nil {
		return fmt.Errorf("read ping request: %w", err)
	}

	if pingPacket.ID != 0x01 {
		return fmt.Errorf("unexpected packet ID in ping: %d", pingPacket.ID)
	}

	// Send pong response
	pongPacket := &Packet{
		ID:   0x01,
		Data: pingPacket.Data,
	}
	if _, err := pongPacket.WriteTo(conn); err != nil {
		return fmt.Errorf("send pong response: %w", err)
	}

	return nil
}
