# Vibecraft Minecraft Server

A production-ready Go implementation of a Java Edition 1.21.10-compatible sandbox server supporting up to 8 concurrent players in creative mode with Perlin-noise terrain generation and Anvil region file persistence.

## Quick Start

### Prerequisites

- Go 1.26+ installed
- Java Edition 1.21.10 client

### Running the Server

```bash
# Build the server
go build -o vibecraft ./cmd/vibecraft

# Run with defaults (localhost:25565, world in ./world)
./vibecraft serve

# Run with custom configuration
./vibecraft serve --listen-addr 0.0.0.0:25565 --world-dir ./my-world
```

### Connecting

1. Open Minecraft Java Edition 1.21.10
2. Add server with address `localhost` (or your server's IP)
3. Join the server

Players spawn at the center of the world (0, ~100, 0) in creative mode with flying enabled.

## Configuration

### Command Line Options

```
vibecraft serve [options]

Options:
  --listen-addr <addr>   TCP listen address (default: 0.0.0.0:25565)
  --world-dir <path>     World storage root directory (default: ./world)
  --log-level <level>    Logging verbosity: debug, info, warn, error (default: info)
  --flush-interval <dur> Dirty chunk flush interval (default: 1m)
```

### World Storage

World data is stored in the Anvil format compatible with vanilla Minecraft:

```
<world-dir>/
  region/
    r.0.0.mca      # Region file for chunks (0-31, 0-31)
    r.-1.0.mca     # Region files use chunk coordinates / 32
    ...
```

## Features

- **Protocol Support**: Java Edition 1.21.10 (protocol 773) offline mode
- **Multiplayer**: Up to 8 concurrent players
- **Creative Mode**: All players spawn in creative mode with flying
- **Terrain**: Perlin noise generation with fixed seed 1337
- **Block Editing**: Place and break blocks (server-authoritative)
- **Chat**: Messages relayed to all connected players
- **Persistence**: Block changes saved to Anvil region files

## Verification

### Automated Tests

Run the test suite:

```bash
# Run all tests
go test ./...

# Run with verbose output
go test -v ./...

# Run specific package tests
go test -v ./pkg/protocol
go test -v ./pkg/world
```

### Manual Verification

#### Join Test
1. Start the server: `./vibecraft serve`
2. Open Minecraft Java Edition 1.21.10
3. Add server `localhost:25565`
4. Join and verify:
   - World loads without errors
   - Player spawns above ground
   - Can move around (WASD)
   - Can look around (mouse)

#### Build Test
1. Select a block from creative inventory
2. Place blocks by right-clicking
3. Break blocks by left-clicking
4. Verify blocks appear/disappear

#### Chat Test
1. Press T to open chat
2. Type a message and press Enter
3. Verify message appears in chat window
4. Have another player join and verify they see the message

#### Persistence Test
1. Place some unique blocks (remember the pattern)
2. Disconnect from server
3. Stop the server (Ctrl+C) - wait for "saving world..." message
4. Restart the server
5. Rejoin and verify blocks are still there

#### Multiplayer Test
1. Have 2+ players join
2. Verify each player sees the other(s)
3. Have one player place a block
4. Verify all players see the block update
5. Have players move around
6. Verify positions update for all players

## Operations

### Starting the Server

```bash
# Production mode with logging
./vibecraft serve --log-level info --world-dir /var/vibecraft/world

# Daemon mode (using systemd, screen, etc.)
screen -dmS vibecraft ./vibecraft serve
```

### Stopping the Server

Press `Ctrl+C` or send SIGTERM:

```bash
kill -TERM <pid>
```

The server will:
1. Stop accepting new connections
2. Flush all dirty chunks to disk
3. Close region files
4. Exit cleanly

### Logs and Monitoring

The server outputs structured logs:

```
vibecraft server started addr=0.0.0.0:25565 version=1.21.10
player connected addr=127.0.0.1:54321
player joined username=Player1 count=1
chat message username=Player1 message="Hello World!"
player left username=Player1 count=0
saving world...
```

Key log events to monitor:
- `player joined` / `player left` - Track player connections
- `player timed out` - Network issues or crashes
- `error saving chunk` - Persistence failures
- `accept failed` - Network/bind issues

### Persistence Guarantees

- **Dirty chunks** are flushed every 1 minute (configurable)
- **Clean shutdown** flushes all changes before exit
- **Crash loss window**: Maximum 1 minute of acknowledged edits
- **World directory** must be on durable storage

### Backup Strategy

To back up the world:

```bash
# Safe backup while server is running
# (dirty chunks will be in memory, not yet on disk)
cp -r <world-dir> <backup-dir>

# Recommended: Stop server first for consistent backup
./vibecraft stop  # or kill -TERM
tar czf backup-$(date +%Y%m%d).tar.gz <world-dir>
```

### Recovery

If the server crashes:

1. Check logs for error messages
2. Verify world directory exists and is writable
3. Restart the server
4. Recent changes (within 1 minute) may be lost

If region files are corrupted:

1. Stop the server
2. Restore from backup
3. Or delete specific region files to regenerate chunks
4. Restart the server

## Troubleshooting

### "Connection refused"
- Verify server is running: `ps aux | grep vibecraft`
- Check listen address and firewall
- Test locally first: `telnet localhost 25565`

### "Outdated client"
- Verify Minecraft version is 1.21.10
- Check server logs for protocol version

### "Terrain not loading"
- Check server logs for chunk generation errors
- Verify sufficient disk space for world directory
- Try deleting region files to regenerate

### "Blocks disappear after reconnect"
- Check for `error saving chunk` in logs
- Verify disk has free space
- Ensure clean shutdown (wait for "saving world...")

### Performance Issues
- Reduce view distance in client settings
- Monitor dirty chunk backlog in logs
- Ensure adequate RAM for world cache

## Architecture

```
Server
├── Protocol Layer (pkg/protocol/)
│   ├── Packet encoding/decoding (VarInt, packet framing)
│   ├── Session management (state machine: HANDSHAKE → LOGIN → CONFIGURATION → PLAY)
│   └── Packet handlers (login, status, play, chat, blocks)
├── World Layer (pkg/world/)
│   ├── Chunk storage (16x16 sections, 384 height)
│   ├── Terrain generation (Perlin noise, seed 1337)
│   ├── Anvil persistence (region files, zlib compression)
│   └── NBT serialization
└── Server Layer (pkg/server/)
    ├── TCP listener
    ├── Player management (up to 8 concurrent)
    ├── Keep-alive handling
    └── Broadcast (block changes, chat, player movements)
```

## Development

### Running Tests

```bash
# All tests
go test ./...

# With coverage
go test -cover ./...

# Generate coverage report
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

### Project Structure

```
cmd/vibecraft/     - CLI entry point
pkg/
  protocol/        - Minecraft protocol implementation
    packet.go      - VarInt, packet framing
    session.go     - Connection state machine
    handshake.go   - Handshake, status, login
    chunk.go       - Chunk data packets
    blocks.go      - Block placement/breaking
    chat.go        - Chat packets
    multiplayer.go - Player spawn/movement
    util.go        - Helpers (UUID, string encoding)
  world/           - World generation and storage
    world.go       - World management
    chunk.go       - Chunk data structures
    perlin.go      - Terrain generation
    anvil.go       - Anvil region file format
    nbt.go         - NBT serialization
  server/          - Server orchestration
    server.go      - TCP server, player management
    config.go      - Configuration
```

## License

This project implements the Minecraft protocol for educational purposes.
Not affiliated with Mojang Studios or Microsoft.
