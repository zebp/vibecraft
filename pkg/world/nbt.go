package world

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// NBT tag types
const (
	TagEnd       byte = 0
	TagByte      byte = 1
	TagShort     byte = 2
	TagInt       byte = 3
	TagLong      byte = 4
	TagFloat     byte = 5
	TagDouble    byte = 6
	TagByteArray byte = 7
	TagString    byte = 8
	TagList      byte = 9
	TagCompound  byte = 10
	TagIntArray  byte = 11
	TagLongArray byte = 12
)

// nbtTag is the interface for all NBT tags
type nbtTag interface {
	getType() byte
}

// nbtEnd represents the end of a compound
type nbtEnd struct{}

func (n *nbtEnd) getType() byte { return TagEnd }

// nbtByte represents a byte tag
type nbtByte struct {
	value int8
}

func (n *nbtByte) getType() byte { return TagByte }

// nbtShort represents a short tag
type nbtShort struct {
	value int16
}

func (n *nbtShort) getType() byte { return TagShort }

// nbtInt represents an int tag
type nbtInt struct {
	value int32
}

func (n *nbtInt) getType() byte { return TagInt }

// nbtLong represents a long tag
type nbtLong struct {
	value int64
}

func (n *nbtLong) getType() byte { return TagLong }

// nbtFloat represents a float tag
type nbtFloat struct {
	value float32
}

func (n *nbtFloat) getType() byte { return TagFloat }

// nbtDouble represents a double tag
type nbtDouble struct {
	value float64
}

func (n *nbtDouble) getType() byte { return TagDouble }

// nbtByteArray represents a byte array tag
type nbtByteArray struct {
	value []int8
}

func (n *nbtByteArray) getType() byte { return TagByteArray }

// nbtString represents a string tag
type nbtString struct {
	value string
}

func (n *nbtString) getType() byte { return TagString }

// nbtList represents a list tag
type nbtList struct {
	tagType byte
	value   []nbtTag
}

func (n *nbtList) getType() byte { return TagList }

// nbtCompound represents a compound tag
type nbtCompound struct {
	value map[string]nbtTag
}

func (n *nbtCompound) getType() byte { return TagCompound }

// nbtIntArray represents an int array tag
type nbtIntArray struct {
	value []int32
}

func (n *nbtIntArray) getType() byte { return TagIntArray }

// nbtLongArray represents a long array tag
type nbtLongArray struct {
	value []int64
}

func (n *nbtLongArray) getType() byte { return TagLongArray }

// nbtReader reads NBT data
type nbtReader struct {
	data []byte
	pos  int
}

func (r *nbtReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("unexpected EOF")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *nbtReader) readBytes(n int) ([]byte, error) {
	if r.pos+n > len(r.data) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, nil
}

func (r *nbtReader) readInt16() (int16, error) {
	b, err := r.readBytes(2)
	if err != nil {
		return 0, err
	}
	return int16(binary.BigEndian.Uint16(b)), nil
}

func (r *nbtReader) readInt32() (int32, error) {
	b, err := r.readBytes(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(b)), nil
}

func (r *nbtReader) readInt64() (int64, error) {
	b, err := r.readBytes(8)
	if err != nil {
		return 0, err
	}
	return int64(binary.BigEndian.Uint64(b)), nil
}

func (r *nbtReader) readFloat32() (float32, error) {
	b, err := r.readBytes(4)
	if err != nil {
		return 0, err
	}
	return float32(binary.BigEndian.Uint32(b)), nil
}

func (r *nbtReader) readFloat64() (float64, error) {
	b, err := r.readBytes(8)
	if err != nil {
		return 0, err
	}
	return float64(binary.BigEndian.Uint64(b)), nil
}

func (r *nbtReader) readString() (string, error) {
	length, err := r.readInt16()
	if err != nil {
		return "", err
	}
	if length < 0 {
		return "", fmt.Errorf("negative string length")
	}
	b, err := r.readBytes(int(length))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (r *nbtReader) readTag() (nbtTag, error) {
	tagType, err := r.readByte()
	if err != nil {
		return nil, err
	}

	if tagType == TagEnd {
		return &nbtEnd{}, nil
	}

	// Read name for non-end tags in root context (skip name in compounds)
	_, err = r.readString()
	if err != nil {
		return nil, err
	}

	return r.readPayload(tagType)
}

func (r *nbtReader) readPayload(tagType byte) (nbtTag, error) {
	switch tagType {
	case TagEnd:
		return &nbtEnd{}, nil
	case TagByte:
		v, err := r.readByte()
		if err != nil {
			return nil, err
		}
		return &nbtByte{value: int8(v)}, nil
	case TagShort:
		v, err := r.readInt16()
		if err != nil {
			return nil, err
		}
		return &nbtShort{value: v}, nil
	case TagInt:
		v, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		return &nbtInt{value: v}, nil
	case TagLong:
		v, err := r.readInt64()
		if err != nil {
			return nil, err
		}
		return &nbtLong{value: v}, nil
	case TagFloat:
		v, err := r.readFloat32()
		if err != nil {
			return nil, err
		}
		return &nbtFloat{value: v}, nil
	case TagDouble:
		v, err := r.readFloat64()
		if err != nil {
			return nil, err
		}
		return &nbtDouble{value: v}, nil
	case TagByteArray:
		length, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if length < 0 {
			return nil, fmt.Errorf("negative byte array length")
		}
		arr := make([]int8, length)
		for i := int32(0); i < length; i++ {
			b, err := r.readByte()
			if err != nil {
				return nil, err
			}
			arr[i] = int8(b)
		}
		return &nbtByteArray{value: arr}, nil
	case TagString:
		s, err := r.readString()
		if err != nil {
			return nil, err
		}
		return &nbtString{value: s}, nil
	case TagList:
		listType, err := r.readByte()
		if err != nil {
			return nil, err
		}
		length, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if length < 0 {
			return nil, fmt.Errorf("negative list length")
		}
		list := make([]nbtTag, length)
		for i := int32(0); i < length; i++ {
			item, err := r.readPayload(listType)
			if err != nil {
				return nil, err
			}
			list[i] = item
		}
		return &nbtList{tagType: listType, value: list}, nil
	case TagCompound:
		compound := make(map[string]nbtTag)
		for {
			tagType, err := r.readByte()
			if err != nil {
				return nil, err
			}
			if tagType == TagEnd {
				break
			}
			name, err := r.readString()
			if err != nil {
				return nil, err
			}
			tag, err := r.readPayload(tagType)
			if err != nil {
				return nil, err
			}
			compound[name] = tag
		}
		return &nbtCompound{value: compound}, nil
	case TagIntArray:
		length, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if length < 0 {
			return nil, fmt.Errorf("negative int array length")
		}
		arr := make([]int32, length)
		for i := int32(0); i < length; i++ {
			v, err := r.readInt32()
			if err != nil {
				return nil, err
			}
			arr[i] = v
		}
		return &nbtIntArray{value: arr}, nil
	case TagLongArray:
		length, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if length < 0 {
			return nil, fmt.Errorf("negative long array length")
		}
		arr := make([]int64, length)
		for i := int32(0); i < length; i++ {
			v, err := r.readInt64()
			if err != nil {
				return nil, err
			}
			arr[i] = v
		}
		return &nbtLongArray{value: arr}, nil
	default:
		return nil, fmt.Errorf("unknown tag type: %d", tagType)
	}
}

// nbtWriter writes NBT data
type nbtWriter struct {
	data []byte
}

func (w *nbtWriter) writeByte(b byte) {
	w.data = append(w.data, b)
}

func (w *nbtWriter) writeBytes(b []byte) {
	w.data = append(w.data, b...)
}

func (w *nbtWriter) writeInt16(v int16) {
	b := make([]byte, 2)
	binary.BigEndian.PutUint16(b, uint16(v))
	w.writeBytes(b)
}

func (w *nbtWriter) writeInt32(v int32) {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(v))
	w.writeBytes(b)
}

func (w *nbtWriter) writeInt64(v int64) {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(v))
	w.writeBytes(b)
}

func (w *nbtWriter) writeFloat32(v float32) {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(v))
	w.writeBytes(b)
}

func (w *nbtWriter) writeFloat64(v float64) {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(v))
	w.writeBytes(b)
}

func (w *nbtWriter) writeString(s string) {
	w.writeInt16(int16(len(s)))
	w.writeBytes([]byte(s))
}

func (w *nbtWriter) writeTag(tag nbtTag) error {
	return w.writeNamedTag("", tag)
}

func (w *nbtWriter) writeNamedTag(name string, tag nbtTag) error {
	tagType := tag.getType()
	w.writeByte(tagType)

	if tagType != TagEnd && name != "" {
		w.writeString(name)
	}

	return w.writePayload(tag)
}

func (w *nbtWriter) writePayload(tag nbtTag) error {
	switch t := tag.(type) {
	case *nbtEnd:
		// Nothing to write
	case *nbtByte:
		w.writeByte(byte(t.value))
	case *nbtShort:
		w.writeInt16(t.value)
	case *nbtInt:
		w.writeInt32(t.value)
	case *nbtLong:
		w.writeInt64(t.value)
	case *nbtFloat:
		w.writeFloat32(t.value)
	case *nbtDouble:
		w.writeFloat64(t.value)
	case *nbtByteArray:
		w.writeInt32(int32(len(t.value)))
		for _, v := range t.value {
			w.writeByte(byte(v))
		}
	case *nbtString:
		w.writeString(t.value)
	case *nbtList:
		w.writeByte(t.tagType)
		w.writeInt32(int32(len(t.value)))
		for _, item := range t.value {
			if err := w.writePayload(item); err != nil {
				return err
			}
		}
	case *nbtCompound:
		for name, value := range t.value {
			if err := w.writeNamedTag(name, value); err != nil {
				return err
			}
		}
		w.writeByte(TagEnd)
	case *nbtIntArray:
		w.writeInt32(int32(len(t.value)))
		for _, v := range t.value {
			w.writeInt32(v)
		}
	case *nbtLongArray:
		w.writeInt32(int32(len(t.value)))
		for _, v := range t.value {
			w.writeInt64(v)
		}
	default:
		return fmt.Errorf("unknown tag type: %T", tag)
	}
	return nil
}

// Helper to convert byte slices
func uint32SliceToBytes(slice []uint32) []byte {
	buf := new(bytes.Buffer)
	for _, v := range slice {
		binary.Write(buf, binary.BigEndian, v)
	}
	return buf.Bytes()
}

func bytesToUint32Slice(data []byte) ([]uint32, error) {
	if len(data)%4 != 0 {
		return nil, fmt.Errorf("data length not multiple of 4")
	}
	result := make([]uint32, len(data)/4)
	for i := 0; i < len(result); i++ {
		result[i] = binary.BigEndian.Uint32(data[i*4:])
	}
	return result, nil
}
