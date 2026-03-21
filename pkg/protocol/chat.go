package protocol

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"unicode/utf8"
)

// ChatMessage represents a chat message packet (0x05 serverbound)
type ChatMessage struct {
	Message string
}

// ReadChatMessagePacket parses a chat message packet
func ReadChatMessagePacket(data []byte) (*ChatMessage, error) {
	buf := bytes.NewReader(data)

	messageLen, err := ReadVarInt(buf)
	if err != nil {
		return nil, fmt.Errorf("read message length: %w", err)
	}

	if messageLen < 0 || messageLen > 256 {
		return nil, fmt.Errorf("invalid message length: %d", messageLen)
	}

	messageBytes := make([]byte, messageLen)
	if _, err := buf.Read(messageBytes); err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}

	message := string(messageBytes)

	// Validate UTF-8
	if !utf8.ValidString(message) {
		return nil, fmt.Errorf("invalid UTF-8 in message")
	}

	// Check for oversized message
	if len(message) > 256 {
		return nil, fmt.Errorf("message too long: %d characters", len(message))
	}

	return &ChatMessage{Message: message}, nil
}

// SendChatMessagePacket sends a chat message to a client (0x39)
func SendChatMessagePacket(conn net.Conn, senderUsername string, message string) error {
	var buf bytes.Buffer

	// Create the JSON chat component
	chatJSON := fmt.Sprintf(`[{"text":"<%s> "},{"text":"%s"}]`,
		senderUsername,
		escapeJSON(message))

	// Chat content (JSON string)
	WriteString(&buf, chatJSON)

	// Overlay (boolean) - false for normal chat, true for overlay
	buf.WriteByte(0)

	packet := &Packet{
		ID:   0x39,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// SendSystemMessagePacket sends a system message to a client (0x6A)
func SendSystemMessagePacket(conn net.Conn, message string) error {
	var buf bytes.Buffer

	// Chat content (JSON string)
	chatJSON := fmt.Sprintf(`{"text":"%s"}`, escapeJSON(message))
	WriteString(&buf, chatJSON)

	// Overlay (boolean) - false for normal chat
	buf.WriteByte(0)

	packet := &Packet{
		ID:   0x6A,
		Data: buf.Bytes(),
	}

	_, err := packet.WriteTo(conn)
	return err
}

// escapeJSON escapes a string for safe inclusion in JSON
func escapeJSON(s string) string {
	var buf bytes.Buffer
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				buf.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				buf.WriteRune(r)
			}
		}
	}
	return buf.String()
}

// WriteTo implements io.WriterTo for packet serialization
func (c *ChatMessage) WriteTo(w io.Writer) (int64, error) {
	var buf bytes.Buffer
	WriteString(&buf, c.Message)

	n, err := w.Write(buf.Bytes())
	return int64(n), err
}
