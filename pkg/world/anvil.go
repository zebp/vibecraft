package world

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	RegionChunkWidth  = 32
	RegionChunkHeight = 32
	ChunksPerRegion   = RegionChunkWidth * RegionChunkHeight
	RegionHeaderSize  = ChunksPerRegion * 4
	RegionSizeLimit   = 4096 * 4096
	FlushInterval     = 1 * time.Minute
)

// RegionStore manages Anvil region files for chunk persistence
type RegionStore struct {
	worldDir    string
	regions     map[[2]int32]*RegionFile
	regionMutex sync.RWMutex
	flushTicker *time.Ticker
	flushStop   chan struct{}
}

// RegionFile represents an open region file (r.X.Z.mca)
type RegionFile struct {
	path       string
	rx, rz     int32
	file       *os.File
	locations  [ChunksPerRegion]uint32
	timestamps [ChunksPerRegion]uint32
	mutex      sync.RWMutex
	dirty      bool
}

// chunkLocation calculates region coordinates and local chunk index
func chunkToRegion(cx, cz int32) (rx, rz int32, localIdx int) {
	rx = cx >> 5 // Divide by 32
	rz = cz >> 5
	localX := cx & 31 // Modulo 32
	localZ := cz & 31
	localIdx = int(localZ*32 + localX)
	return
}

// NewRegionStore creates a new region store with periodic flushing
func NewRegionStore(worldDir string) (*RegionStore, error) {
	if err := os.MkdirAll(worldDir, 0755); err != nil {
		return nil, fmt.Errorf("create world dir: %w", err)
	}

	rs := &RegionStore{
		worldDir:  worldDir,
		regions:   make(map[[2]int32]*RegionFile),
		flushStop: make(chan struct{}),
	}

	// Start background flush goroutine
	rs.flushTicker = time.NewTicker(FlushInterval)
	go rs.flushLoop()

	return rs, nil
}

// Close stops the flush loop and closes all region files
func (rs *RegionStore) Close() error {
	close(rs.flushStop)
	rs.flushTicker.Stop()

	// Final flush before close
	rs.FlushAll()

	rs.regionMutex.Lock()
	defer rs.regionMutex.Unlock()

	var firstErr error
	for _, region := range rs.regions {
		if err := region.close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return firstErr
}

// flushLoop runs periodic background flushing
func (rs *RegionStore) flushLoop() {
	for {
		select {
		case <-rs.flushTicker.C:
			rs.FlushAll()
		case <-rs.flushStop:
			return
		}
	}
}

// LoadChunk loads a chunk from disk if it exists
func (rs *RegionStore) LoadChunk(cx, cz int32) (*Chunk, error) {
	rx, rz, localIdx := chunkToRegion(cx, cz)

	rs.regionMutex.RLock()
	region, ok := rs.regions[[2]int32{rx, rz}]
	rs.regionMutex.RUnlock()

	if !ok {
		// Region not loaded, try to open it
		var err error
		region, err = rs.openRegion(rx, rz)
		if err != nil {
			return nil, err
		}
		if region == nil {
			// Region file doesn't exist
			return nil, nil
		}
	}

	return region.loadChunk(localIdx, cx, cz)
}

// SaveChunk saves a chunk to disk
func (rs *RegionStore) SaveChunk(chunk *Chunk) error {
	rx, rz, localIdx := chunkToRegion(chunk.X, chunk.Z)

	rs.regionMutex.RLock()
	region, ok := rs.regions[[2]int32{rx, rz}]
	rs.regionMutex.RUnlock()

	if !ok {
		var err error
		region, err = rs.openOrCreateRegion(rx, rz)
		if err != nil {
			return err
		}
	}

	return region.saveChunk(localIdx, chunk)
}

// FlushAll flushes all dirty chunks to disk
func (rs *RegionStore) FlushAll() {
	rs.regionMutex.RLock()
	regions := make([]*RegionFile, 0, len(rs.regions))
	for _, r := range rs.regions {
		regions = append(regions, r)
	}
	rs.regionMutex.RUnlock()

	for _, region := range regions {
		region.flush()
	}
}

// openRegion opens an existing region file
func (rs *RegionStore) openRegion(rx, rz int32) (*RegionFile, error) {
	path := filepath.Join(rs.worldDir, fmt.Sprintf("r.%d.%d.mca", rx, rz))

	file, err := os.OpenFile(path, os.O_RDWR, 0644)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("open region %d,%d: %w", rx, rz, err)
	}

	return rs.loadRegionFile(file, path, rx, rz)
}

// openOrCreateRegion opens or creates a region file
func (rs *RegionStore) openOrCreateRegion(rx, rz int32) (*RegionFile, error) {
	rs.regionMutex.Lock()
	defer rs.regionMutex.Unlock()

	key := [2]int32{rx, rz}
	if region, ok := rs.regions[key]; ok {
		return region, nil
	}

	path := filepath.Join(rs.worldDir, fmt.Sprintf("r.%d.%d.mca", rx, rz))

	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return nil, fmt.Errorf("open/create region %d,%d: %w", rx, rz, err)
	}

	region, err := rs.loadRegionFile(file, path, rx, rz)
	if err != nil {
		file.Close()
		return nil, err
	}

	rs.regions[key] = region
	return region, nil
}

// loadRegionFile loads region metadata from disk, initializing empty files
func (rs *RegionStore) loadRegionFile(file *os.File, path string, rx, rz int32) (*RegionFile, error) {
	region := &RegionFile{
		path: path,
		rx:   rx,
		rz:   rz,
		file: file,
	}

	// Check file size
	stat, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat region file: %w", err)
	}

	// Initialize new file with empty headers
	if stat.Size() == 0 {
		// Write empty headers (location table + timestamp table = 8KB)
		headers := make([]byte, RegionHeaderSize*2)
		if _, err := file.Write(headers); err != nil {
			return nil, fmt.Errorf("initialize region headers: %w", err)
		}
		if err := file.Sync(); err != nil {
			return nil, fmt.Errorf("sync region file: %w", err)
		}
		// locations and timestamps are already zero-initialized
		return region, nil
	}

	// Read location table
	locationBytes := make([]byte, RegionHeaderSize)
	if _, err := file.ReadAt(locationBytes, 0); err != nil {
		return nil, fmt.Errorf("read location table: %w", err)
	}
	for i := 0; i < ChunksPerRegion; i++ {
		region.locations[i] = binary.BigEndian.Uint32(locationBytes[i*4:])
	}

	// Read timestamp table
	timestampBytes := make([]byte, RegionHeaderSize)
	if _, err := file.ReadAt(timestampBytes, RegionHeaderSize); err != nil {
		return nil, fmt.Errorf("read timestamp table: %w", err)
	}
	for i := 0; i < ChunksPerRegion; i++ {
		region.timestamps[i] = binary.BigEndian.Uint32(timestampBytes[i*4:])
	}

	return region, nil
}

// close closes the region file
func (r *RegionFile) close() error {
	r.flush()
	return r.file.Close()
}

// loadChunk loads a specific chunk from the region
func (r *RegionFile) loadChunk(localIdx int, cx, cz int32) (*Chunk, error) {
	r.mutex.RLock()
	location := r.locations[localIdx]
	r.mutex.RUnlock()

	if location == 0 {
		// Chunk not saved
		return nil, nil
	}

	offset := int64((location >> 8) * 4096)
	length := int64((location & 0xFF) * 4096)

	if length == 0 {
		return nil, nil
	}

	// Read chunk header and data
	header := make([]byte, 5)
	if _, err := r.file.ReadAt(header, offset); err != nil {
		return nil, fmt.Errorf("read chunk header: %w", err)
	}

	dataLen := binary.BigEndian.Uint32(header[0:4])
	compression := header[4]

	data := make([]byte, dataLen)
	if _, err := r.file.ReadAt(data, offset+5); err != nil {
		return nil, fmt.Errorf("read chunk data: %w", err)
	}

	// Decompress
	var decompressed []byte
	switch compression {
	case 2: // zlib
		reader, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("create zlib reader: %w", err)
		}
		defer reader.Close()

		var buf bytes.Buffer
		if _, err := buf.ReadFrom(reader); err != nil {
			return nil, fmt.Errorf("decompress chunk: %w", err)
		}
		decompressed = buf.Bytes()
	default:
		return nil, fmt.Errorf("unsupported compression: %d", compression)
	}

	// Parse NBT
	return r.parseChunkNBT(decompressed, cx, cz)
}

// parseChunkNBT parses chunk data from NBT format
func (r *RegionFile) parseChunkNBT(data []byte, cx, cz int32) (*Chunk, error) {
	chunk := NewChunk(cx, cz)

	// Parse NBT structure
	reader := &nbtReader{data: data, pos: 0}

	// Read root compound
	tag, err := reader.readTag()
	if err != nil {
		return nil, fmt.Errorf("parse chunk NBT: %w", err)
	}

	compound, ok := tag.(*nbtCompound)
	if !ok {
		return nil, fmt.Errorf("expected root compound, got %T", tag)
	}

	// Get sections list
	sectionsTag, ok := compound.value["sections"]
	if !ok {
		// No sections, return empty chunk
		return chunk, nil
	}

	sectionsList, ok := sectionsTag.(*nbtList)
	if !ok {
		return nil, fmt.Errorf("expected sections list")
	}

	// Parse each section
	for _, sectionTag := range sectionsList.value {
		sectionCompound, ok := sectionTag.(*nbtCompound)
		if !ok {
			continue
		}

		// Get Y coordinate
		yTag, ok := sectionCompound.value["Y"]
		if !ok {
			continue
		}

		var sectionY int8
		switch y := yTag.(type) {
		case *nbtByte:
			sectionY = y.value
		case *nbtInt:
			sectionY = int8(y.value)
		default:
			continue
		}

		// Get block states
		blockStatesTag, ok := sectionCompound.value["block_states"]
		if !ok {
			continue
		}

		blockStates, ok := blockStatesTag.(*nbtCompound)
		if !ok {
			continue
		}

		// Parse palette
		paletteTag, ok := blockStates.value["palette"]
		if !ok {
			continue
		}

		paletteList, ok := paletteTag.(*nbtList)
		if !ok {
			continue
		}

		// Build palette mapping
		palette := make([]uint16, len(paletteList.value))
		for i, entry := range paletteList.value {
			entryCompound, ok := entry.(*nbtCompound)
			if !ok {
				continue
			}

			nameTag, ok := entryCompound.value["Name"]
			if !ok {
				continue
			}

			name, ok := nameTag.(*nbtString)
			if !ok {
				continue
			}

			palette[i] = blockNameToID(name.value)
		}

		// Get data
		dataTag, ok := blockStates.value["data"]
		if !ok {
			continue
		}

		data, ok := dataTag.(*nbtLongArray)
		if !ok {
			continue
		}

		// Calculate bits per block
		bitsPerBlock := 4
		if len(palette) > 16 {
			bitsPerBlock = 8
			if len(palette) > 256 {
				bitsPerBlock = 16
			}
		}

		// Get section index
		sectionIdx := int(sectionY) + 4
		if sectionIdx < 0 || sectionIdx >= 24 {
			continue
		}

		section := chunk.Sections[sectionIdx]

		// Decode block data
		blocksPerLong := 64 / bitsPerBlock
		mask := uint64((1 << bitsPerBlock) - 1)

		for i := 0; i < 4096; i++ {
			longIdx := i / blocksPerLong
			bitOffset := (i % blocksPerLong) * bitsPerBlock

			if longIdx >= len(data.value) {
				break
			}

			paletteIdx := int((uint64(data.value[longIdx]) >> bitOffset) & mask)
			if paletteIdx < len(palette) {
				block := palette[paletteIdx]
				section.Blocks[i] = block
				if block != BlockAir {
					section.BlockCount++
				}
			}
		}
	}

	return chunk, nil
}

// blockNameToID converts block name to internal ID
func blockNameToID(name string) uint16 {
	switch name {
	case "minecraft:air":
		return BlockAir
	case "minecraft:stone":
		return BlockStone
	case "minecraft:grass_block":
		return BlockGrass
	case "minecraft:dirt":
		return BlockDirt
	default:
		return BlockAir
	}
}

// saveChunk saves a chunk to the region file
func (r *RegionFile) saveChunk(localIdx int, chunk *Chunk) error {
	// Serialize chunk to NBT
	nbtData, err := r.serializeChunkNBT(chunk)
	if err != nil {
		return fmt.Errorf("serialize chunk %d,%d: %w", chunk.X, chunk.Z, err)
	}

	// Compress with zlib
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(nbtData); err != nil {
		writer.Close()
		return fmt.Errorf("compress chunk: %w", err)
	}
	writer.Close()

	compressedData := compressed.Bytes()
	dataLen := len(compressedData)

	// Calculate sectors needed (4KB each, round up)
	sectorsNeeded := (dataLen + 5 + 4095) / 4096
	if sectorsNeeded > 255 {
		return fmt.Errorf("chunk too large: %d sectors", sectorsNeeded)
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	// Find or allocate space
	offset := r.findFreeSpace(sectorsNeeded)
	if offset == 0 {
		offset = r.extendFile(sectorsNeeded)
	}

	// Write chunk data
	writeBuf := make([]byte, 5+len(compressedData))
	binary.BigEndian.PutUint32(writeBuf[0:4], uint32(dataLen))
	writeBuf[4] = 2 // zlib compression
	copy(writeBuf[5:], compressedData)

	if _, err := r.file.WriteAt(writeBuf, int64(offset)); err != nil {
		return fmt.Errorf("write chunk data: %w", err)
	}

	// Update location table
	sectorOffset := offset / 4096
	r.locations[localIdx] = uint32(sectorOffset<<8 | uint64(sectorsNeeded))
	r.timestamps[localIdx] = uint32(time.Now().Unix())
	r.dirty = true

	return nil
}

// serializeChunkNBT serializes chunk data to NBT format
func (r *RegionFile) serializeChunkNBT(chunk *Chunk) ([]byte, error) {
	// Build sections list
	var sections []nbtTag

	for i, section := range chunk.Sections {
		if section == nil {
			continue
		}

		sectionY := int8(i - 4)

		// Build palette for this section
		palette := []string{"minecraft:air"}
		blockToPalette := map[uint16]int{BlockAir: 0}

		for _, block := range section.Blocks {
			if _, ok := blockToPalette[block]; !ok {
				blockToPalette[block] = len(palette)
				palette = append(palette, blockIDToName(block))
			}
		}

		// Build palette entries
		paletteEntries := make([]nbtTag, len(palette))
		for i, name := range palette {
			paletteEntries[i] = &nbtCompound{
				value: map[string]nbtTag{
					"Name": &nbtString{value: name},
				},
			}
		}

		// Calculate bits per block
		bitsPerBlock := 4
		if len(palette) > 16 {
			bitsPerBlock = 8
			if len(palette) > 256 {
				bitsPerBlock = 16
			}
		}

		// Encode block data
		blocksPerLong := 64 / bitsPerBlock
		numLongs := (4096 + blocksPerLong - 1) / blocksPerLong
		data := make([]int64, numLongs)

		for i, block := range section.Blocks {
			paletteIdx := blockToPalette[block]
			longIdx := i / blocksPerLong
			bitOffset := (i % blocksPerLong) * bitsPerBlock
			data[longIdx] |= int64(paletteIdx) << bitOffset
		}

		// Build section compound
		sectionCompound := &nbtCompound{
			value: map[string]nbtTag{
				"Y": &nbtByte{value: sectionY},
				"block_states": &nbtCompound{
					value: map[string]nbtTag{
						"palette": &nbtList{
							tagType: 10, // compound
							value:   paletteEntries,
						},
						"data": &nbtLongArray{value: data},
					},
				},
				"biomes": &nbtCompound{
					value: map[string]nbtTag{
						"palette": &nbtList{
							tagType: 8, // string
							value: []nbtTag{
								&nbtString{value: "minecraft:plains"},
							},
						},
					},
				},
			},
		}

		sections = append(sections, sectionCompound)
	}

	// Build root compound
	root := &nbtCompound{
		value: map[string]nbtTag{
			"DataVersion": &nbtInt{value: 3953}, // 1.21.1
			"xPos":        &nbtInt{value: int32(chunk.X)},
			"yPos":        &nbtInt{value: -4},
			"zPos":        &nbtInt{value: int32(chunk.Z)},
			"Status":      &nbtString{value: "minecraft:full"},
			"sections": &nbtList{
				tagType: 10, // compound
				value:   sections,
			},
		},
	}

	// Write NBT
	writer := &nbtWriter{}
	if err := writer.writeTag(root); err != nil {
		return nil, err
	}

	return writer.data, nil
}

// blockIDToName converts internal block ID to name
func blockIDToName(id uint16) string {
	if state, ok := BlockStates[id]; ok {
		return state.Name
	}
	return "minecraft:air"
}

// findFreeSpace finds existing free space for chunk data
func (r *RegionFile) findFreeSpace(sectorsNeeded int) uint64 {
	// Simple strategy: check existing location, if same size or larger, reuse
	// Otherwise return 0 to trigger file extension
	return 0
}

// extendFile appends space to the file
func (r *RegionFile) extendFile(sectorsNeeded int) uint64 {
	stat, _ := r.file.Stat()
	size := stat.Size()

	// Extend to next 4KB boundary plus needed sectors
	newSize := ((size + 4095) / 4096) * 4096
	offset := newSize
	newSize += int64(sectorsNeeded * 4096)

	// Actually extend the file
	if err := r.file.Truncate(newSize); err != nil {
		// Fall back to current size
		return uint64(size)
	}

	return uint64(offset)
}

// flush writes region header to disk
func (r *RegionFile) flush() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if !r.dirty {
		return nil
	}

	// Write location table
	locationBytes := make([]byte, RegionHeaderSize)
	for i := 0; i < ChunksPerRegion; i++ {
		binary.BigEndian.PutUint32(locationBytes[i*4:], r.locations[i])
	}
	if _, err := r.file.WriteAt(locationBytes, 0); err != nil {
		return fmt.Errorf("write location table: %w", err)
	}

	// Write timestamp table
	timestampBytes := make([]byte, RegionHeaderSize)
	for i := 0; i < ChunksPerRegion; i++ {
		binary.BigEndian.PutUint32(timestampBytes[i*4:], r.timestamps[i])
	}
	if _, err := r.file.WriteAt(timestampBytes, RegionHeaderSize); err != nil {
		return fmt.Errorf("write timestamp table: %w", err)
	}

	// Sync to disk
	if err := r.file.Sync(); err != nil {
		return fmt.Errorf("sync region file: %w", err)
	}

	r.dirty = false
	return nil
}
