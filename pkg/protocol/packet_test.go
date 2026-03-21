package protocol

import (
	"bytes"
	"testing"
)

func TestVarInt_EncodeDecode(t *testing.T) {
	tests := []struct {
		name     string
		value    VarInt
		expected []byte
	}{
		{"zero", 0, []byte{0x00}},
		{"one", 1, []byte{0x01}},
		{"127", 127, []byte{0x7f}},
		{"128", 128, []byte{0x80, 0x01}},
		{"255", 255, []byte{0xff, 0x01}},
		{"2147483647 (max)", 2147483647, []byte{0xff, 0xff, 0xff, 0xff, 0x07}},
		{"negative", -1, []byte{0xff, 0xff, 0xff, 0xff, 0x0f}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test encoding
			var buf bytes.Buffer
			written, err := tt.value.WriteTo(&buf)
			if err != nil {
				t.Fatalf("WriteTo failed: %v", err)
			}
			if written != int64(len(tt.expected)) {
				t.Errorf("written = %d, want %d", written, len(tt.expected))
			}
			if !bytes.Equal(buf.Bytes(), tt.expected) {
				t.Errorf("encoded = %v, want %v", buf.Bytes(), tt.expected)
			}

			// Test decoding
			decoded, err := ReadVarInt(&buf)
			if err != nil {
				t.Fatalf("ReadVarInt failed: %v", err)
			}
			if decoded != tt.value {
				t.Errorf("decoded = %d, want %d", decoded, tt.value)
			}
		})
	}
}

func TestVarInt_ReadTooBig(t *testing.T) {
	// A VarInt that exceeds 5 bytes should error
	data := []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	buf := bytes.NewReader(data)
	_, err := ReadVarInt(buf)
	if err == nil {
		t.Error("expected error for oversized VarInt")
	}
}

func TestPacket_EncodeDecode(t *testing.T) {
	tests := []struct {
		name string
		id   VarInt
		data []byte
	}{
		{"empty packet", 0x00, []byte{}},
		{"status request", 0x00, []byte{}},
		{"ping", 0x01, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
		{"login start", 0x00, []byte{0x05, 'h', 'e', 'l', 'l', 'o'}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := &Packet{
				ID:   tt.id,
				Data: tt.data,
			}

			// Encode
			var buf bytes.Buffer
			_, err := original.WriteTo(&buf)
			if err != nil {
				t.Fatalf("WriteTo failed: %v", err)
			}

			// Decode
			decoded, err := ReadPacket(&buf)
			if err != nil {
				t.Fatalf("ReadPacket failed: %v", err)
			}

			if decoded.ID != original.ID {
				t.Errorf("ID = %d, want %d", decoded.ID, original.ID)
			}
			if !bytes.Equal(decoded.Data, original.Data) {
				t.Errorf("Data = %v, want %v", decoded.Data, original.Data)
			}
		})
	}
}

func TestState_String(t *testing.T) {
	tests := []struct {
		state    State
		expected string
	}{
		{StateHandshake, "HANDSHAKE"},
		{StateStatus, "STATUS"},
		{StateLogin, "LOGIN"},
		{StateConfiguration, "CONFIGURATION"},
		{StatePlay, "PLAY"},
		{State(99), "UNKNOWN"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.state.String(); got != tt.expected {
				t.Errorf("State.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}
