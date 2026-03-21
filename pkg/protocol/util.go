package protocol

import (
	"crypto/md5"
	"io"
)

// WriteVarInt writes a VarInt to the writer
func WriteVarInt(w io.Writer, v VarInt) error {
	_, err := v.WriteTo(w)
	return err
}

// WriteString writes a length-prefixed string
func WriteString(w io.Writer, s string) error {
	if err := WriteVarInt(w, VarInt(len(s))); err != nil {
		return err
	}
	_, err := w.Write([]byte(s))
	return err
}

// generateOfflineUUID generates an offline mode UUID from username
func generateOfflineUUID(username string) [16]byte {
	// Offline mode UUID: UUID.nameUUIDFromBytes("OfflinePlayer:" + username)
	data := []byte("OfflinePlayer:" + username)
	hash := md5.Sum(data)

	// Set version (4) and variant (2) bits
	hash[6] = (hash[6] & 0x0F) | 0x30
	hash[8] = (hash[8] & 0x3F) | 0x80

	return hash
}
