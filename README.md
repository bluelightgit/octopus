<div align="center">

<img src="web/public/logo.svg" alt="Octopus Logo" width="120" height="120">

### Octopus

**A Simple, Beautiful, and Elegant LLM API Aggregation & Load Balancing Service for Individuals**

 English | [简体中文](README_zh.md)

</div>

This repository is a fork of the upstream Octopus project. Compared with upstream, it adds idle-aware SQLite maintenance and external lossless storage for oversized relay request/response bodies, with authenticated download/copy and ZIP backup support.

## ✨ Features

- 🔀 **Multi-Channel Aggregation** - Connect multiple LLM provider channels with unified management
- 🔑 **Multi-Key Support** - Support multiple API keys for a single channel
- ⚡ **Smart Selection** - Multiple endpoints per channel, smart selection of the endpoint with the shortest delay
- ⚖️ **Load Balancing** - Automatic request distribution for stable and efficient service
- 🔄 **Protocol Conversion** - Seamless conversion between OpenAI Chat / OpenAI Responses / Anthropic API formats
- 💰 **Price Sync** - Automatic model pricing updates
- 🔃 **Model Sync** - Automatic synchronization of available model lists with channels
- 📊 **Analytics** - Comprehensive request statistics, token consumption, and cost tracking
- 🎨 **Elegant UI** - Clean and beautiful web management panel
- 🗄️ **Multi-Database Support** - Support for SQLite, MySQL, PostgreSQL


## 🚀 Quick Start

### 🐳 Docker

Run directly:

```bash
docker run -d --name octopus -v /path/to/data:/app/data -p 8080:8080 ghcr.io/bluelightgit/octopus:latest
```

Or use docker compose:

```bash
wget https://raw.githubusercontent.com/bluelightgit/octopus/refs/heads/dev/docker-compose.yml
docker compose up -d
```


### 📦 Download from Release

Download the binary for your platform from [Releases](https://github.com/bluelightgit/octopus/releases), then run:

```bash
./octopus start
```

### 🛠️ Build from Source

**Requirements:**
- Go 1.26.11 or later
- Node.js 18+
- pnpm

```bash
# Clone the repository
git clone https://github.com/bluelightgit/octopus.git
cd octopus
# Build frontend
cd web && pnpm install && pnpm run build && cd ..
# Move frontend assets to static directory
mv web/out static/
# Start the backend service
go run main.go start 
```

> 💡 **Tip**: The frontend build artifacts are embedded into the Go binary, so you must build the frontend before starting the backend.

**Development Mode**

```bash
cd web && pnpm install && NEXT_PUBLIC_API_BASE_URL="http://127.0.0.1:8080" pnpm run dev
## Open a new terminal, start the backend service
go run main.go start
## Access the frontend at
http://localhost:3000
```

### 🔐 First sign-in

The first administrator is `admin`. On an empty database, set `OCTOPUS_INITIAL_ADMIN_PASSWORD` (12–72 bytes) or read the randomly generated password from `data/initial-admin-password` in the server's working directory. Change it after signing in. Existing accounts are preserved. Admin sessions expire within 24 hours and end on a server restart or account change.

### 📝 Configuration File

The configuration file is located at `data/config.json` by default and is automatically generated on first startup.

**Complete Configuration Example:**

```json
{
  "server": {
    "host": "0.0.0.0",
    "port": 8080,
    "trusted_proxies": []
  },
  "database": {
    "type": "sqlite",
    "path": "data/data.db"
  },
  "log": {
    "level": "info"
  }
}
```

**Configuration Options:**

| Option | Description | Default |
|--------|-------------|---------|
| `server.host` | Listen address | `0.0.0.0` |
| `server.port` | Server port | `8080` |
| `database.type` | Database type | `sqlite` |
| `database.path` | Database connection string | `data/data.db` |
| `log.level` | Log level | `info` |

**Relay Original Body Storage:**

Relay logs retain the original request body sent by the client and the final response body visible to the client. Intermediate protocol-converted payloads are not stored. Bodies at or below `inline_max_bytes` are stored inline in SQLite; larger bodies keep only a bounded prefix, size, SHA-256, and a reference in SQLite, while the complete byte stream is stored as a gzip file under `data/relay-bodies`. The copy/download buttons in the log details use an authenticated endpoint to read the complete body.

```json
{
  "relay_body_storage": {
    "enabled": true,
    "capture_media": false,
    "directory": "data/relay-bodies",
    "inline_max_bytes": 1048576,
    "preview_max_bytes": 262144,
    "compression": "gzip"
  }
}
```

`directory` must be on a persistent data volume. Startup and relay-log retention cleanup remove external files that are no longer referenced by the database or in-memory log tail, so backing up only the SQLite file is not sufficient for full log restoration. In the Settings page, enable “Include Logs” and “Include Full Log Bodies” to download a ZIP archive containing `database.json` and the external body artifacts; the importer accepts this ZIP. JSON export remains available as the logical database-only format.

Set `relay_body_storage.enabled` to `false` to disable external body files. In that compatibility mode, the legacy `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_REQUEST_BYTES` and `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_RESPONSE_BYTES` limits are used and oversized bodies retain only their prefixes.

The body download endpoint is `GET /api/v1/log/:id/body?kind=request` or `kind=response` and requires admin authentication.

Enable **Capture original media bodies** under **Settings → Log settings** to archive media bodies from new requests and connections in the configured body store. Until the admin setting is saved, Octopus uses the startup value of `relay_body_storage.capture_media`, which defaults to off. Archiving requires enabled body storage. Log details continue to display the summary and the download action streams the separate file. HTTP archives preserve JSON spacing, multipart boundaries and file bytes, and the SSE bytes written to the client. Downloads supply `X-Original-Content-Type` when available, including the multipart boundary. Realtime and Responses image-generation WebSockets export separate request and response JSON Lines files. Each line records one application message with `message_type` and `payload_base64`. Decode the Base64 field to recover the original message bytes.

To use AWS S3 or a compatible service such as RustFS, see the [S3 file storage setup](docs/s3-storage.md) for the configuration, historical body migration, and backup endpoints.

**SQLite Background Maintenance:**

SQLite deployments enable a conservative background maintenance pass by default. It first applies the relay-log retention policy, then runs bounded incremental vacuum only when there are no active relay requests and the service has been idle for the configured period. Long-lived SSE relay requests therefore prevent compaction while they are active.

The settings can be placed in `data/config.json`:

```json
{
  "sqlite_maintenance": {
    "enabled": true,
    "interval_seconds": 600,
    "idle_seconds": 300,
    "min_database_bytes": 536870912,
    "min_reclaimable_bytes": 67108864,
    "wal_checkpoint_threshold_bytes": 67108864,
    "max_pages_per_run": 4096,
    "max_duration_seconds": 5
  }
}
```

Each setting can also be overridden with the corresponding environment variable, such as `OCTOPUS_SQLITE_MAINTENANCE_IDLE_SECONDS`. Set `min_database_bytes` to 0 to remove the total database-size gate; avoid setting `max_pages_per_run` or `max_duration_seconds` unnecessarily high.

If the database still reports `auto_vacuum=none`, stop the service and run `octopus sqlite repair` once before relying on background incremental vacuum.

**Database Configuration:**

Three database types are supported:

| Type | `database.type` | `database.path` Format |
|------|-----------------|-----------------------|
| SQLite | `sqlite` | `data/data.db` |
| MySQL | `mysql` | `user:password@tcp(host:port)/dbname` |
| PostgreSQL | `postgres` | `postgresql://user:password@host:port/dbname?sslmode=disable` |

**MySQL Configuration Example:**

```json
{
  "database": {
    "type": "mysql",
    "path": "root:password@tcp(127.0.0.1:3306)/octopus"
  }
}
```

**PostgreSQL Configuration Example:**

```json
{
  "database": {
    "type": "postgres",
    "path": "postgresql://user:password@localhost:5432/octopus?sslmode=disable"
  }
}
```

> 💡 **Tip**: MySQL and PostgreSQL require manual database creation. The application will automatically create the table structure.

### 🌐 Environment Variables

All configuration options can be overridden via environment variables using the format `OCTOPUS_` + configuration path (joined with `_`):

| Environment Variable | Configuration Option |
|---------------------|---------------------|
| `OCTOPUS_SERVER_PORT` | `server.port` |
| `OCTOPUS_SERVER_HOST` | `server.host` |
| `OCTOPUS_SERVER_TRUSTED_PROXIES` | `server.trusted_proxies` (comma-separated IP addresses or CIDRs) |
| `OCTOPUS_DATABASE_TYPE` | `database.type` |
| `OCTOPUS_DATABASE_PATH` | `database.path` |
| `OCTOPUS_LOG_LEVEL` | `log.level` |
| `OCTOPUS_GITHUB_PAT` | For rate limiting when getting the latest version (optional) |
| `OCTOPUS_RELAY_MAX_SSE_EVENT_SIZE` | Maximum SSE event size (optional) |
| `OCTOPUS_RELAY_UPSTREAM_HEADER_TIMEOUT_MS` | Upstream response header timeout for relay requests (default: 30000ms) |
| `OCTOPUS_RELAY_NON_STREAM_TIMEOUT_MS` | End-to-end timeout for non-stream relay requests (default: 300000ms) |
| `OCTOPUS_RELAY_STREAM_IDLE_TIMEOUT_MS` | Idle timeout between upstream stream events (default: 90000ms) |
| `OCTOPUS_RELAY_RESPONSES_PRELUDE_TIMEOUT_MS` | Fallback timeout for OpenAI Responses prelude-only passthrough streams when group first token timeout is disabled (default: 30000ms) |
| `OCTOPUS_SQLITE_MAINTENANCE_ENABLED` | Enable SQLite background maintenance (default: `true`) |
| `OCTOPUS_SQLITE_MAINTENANCE_INTERVAL_SECONDS` | SQLite maintenance interval (default: 600 seconds) |
| `OCTOPUS_SQLITE_MAINTENANCE_IDLE_SECONDS` | Required idle time before maintenance (default: 300 seconds) |
| `OCTOPUS_SQLITE_MAINTENANCE_MIN_DATABASE_BYTES` | Total database-size gate (default: 536870912 bytes) |
| `OCTOPUS_SQLITE_MAINTENANCE_MIN_RECLAIMABLE_BYTES` | Reclaimable-space gate (default: 67108864 bytes) |
| `OCTOPUS_SQLITE_MAINTENANCE_WAL_CHECKPOINT_THRESHOLD_BYTES` | WAL checkpoint threshold (default: 67108864 bytes) |
| `OCTOPUS_SQLITE_MAINTENANCE_MAX_PAGES_PER_RUN` | Maximum pages reclaimed per pass (default: 4096) |
| `OCTOPUS_SQLITE_MAINTENANCE_MAX_DURATION_SECONDS` | Maximum duration of one maintenance pass (default: 5 seconds) |
| `OCTOPUS_RELAY_BODY_STORAGE_ENABLED` | Enable external original-body storage (default: `true`) |
| `OCTOPUS_RELAY_BODY_STORAGE_CAPTURE_MEDIA` | Archive original media bodies alongside the summaries (default: `false`) |
| `OCTOPUS_RELAY_BODY_STORAGE_DIRECTORY` | External body directory (default: `data/relay-bodies`) |
| `OCTOPUS_RELAY_BODY_STORAGE_INLINE_MAX_BYTES` | Maximum body size stored inline in SQLite (default: 1048576) |
| `OCTOPUS_RELAY_BODY_STORAGE_PREVIEW_MAX_BYTES` | Prefix retained in SQLite for oversized bodies (default: 262144) |
| `OCTOPUS_RELAY_BODY_STORAGE_COMPRESSION` | External body compression: `gzip` or `none` (default: `gzip`) |
| `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_REQUEST_BYTES` | Legacy request-body limit used only when external storage is disabled; `0` means unlimited |
| `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_RESPONSE_BYTES` | Legacy response-body limit used only when external storage is disabled; `0` means unlimited |

## 📸 Screenshots

### 🖥️ Desktop

<div align="center">
<table>
<tr>
<td align="center"><b>Dashboard</b></td>
<td align="center"><b>Channel Management</b></td>
<td align="center"><b>Group Management</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-home.png" alt="Dashboard" width="400"></td>
<td><img src="web/public/screenshot/desktop-channel.png" alt="Channel" width="400"></td>
<td><img src="web/public/screenshot/desktop-group.png" alt="Group" width="400"></td>
</tr>
<tr>
<td align="center"><b>Price Management</b></td>
<td align="center"><b>Logs</b></td>
<td align="center"><b>Settings</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-price.png" alt="Price Management" width="400"></td>
<td><img src="web/public/screenshot/desktop-log.png" alt="Logs" width="400"></td>
<td><img src="web/public/screenshot/desktop-setting.png" alt="Settings" width="400"></td>
</tr>
</table>
</div>

### 📱 Mobile

<div align="center">
<table>
<tr>
<td align="center"><b>Home</b></td>
<td align="center"><b>Channel</b></td>
<td align="center"><b>Group</b></td>
<td align="center"><b>Price</b></td>
<td align="center"><b>Logs</b></td>
<td align="center"><b>Settings</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/mobile-home.png" alt="Mobile Home" width="140"></td>
<td><img src="web/public/screenshot/mobile-channel.png" alt="Mobile Channel" width="140"></td>
<td><img src="web/public/screenshot/mobile-group.png" alt="Mobile Group" width="140"></td>
<td><img src="web/public/screenshot/mobile-price.png" alt="Mobile Price" width="140"></td>
<td><img src="web/public/screenshot/mobile-log.png" alt="Mobile Logs" width="140"></td>
<td><img src="web/public/screenshot/mobile-setting.png" alt="Mobile Settings" width="140"></td>
</tr>
</table>
</div>


## 📖 Documentation

### 📡 Channel Management

Channels are the basic configuration units for connecting to LLM providers.

**Base URL Guide:**

The program automatically appends API paths based on channel type. You only need to provide the base URL:

| Channel Type | Auto-appended Path | Base URL | Full Request URL Example |
|--------------|-------------------|----------|--------------------------|
| OpenAI Chat | `/chat/completions` | `https://api.openai.com/v1` | `https://api.openai.com/v1/chat/completions` |
| OpenAI Responses | `/responses` | `https://api.openai.com/v1` | `https://api.openai.com/v1/responses` |
| Anthropic | `/messages` | `https://api.anthropic.com/v1` | `https://api.anthropic.com/v1/messages` |
| Gemini | `/models/:model:generateContent` | `https://generativelanguage.googleapis.com/v1beta` | `https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent` |

> 💡 **Tip**: No need to include specific API endpoint paths in the Base URL - the program handles this automatically.

---

### 📁 Group Management

Groups aggregate multiple channels into a unified external model name.

**Core Concepts:**

- **Group name** is the model name exposed by the program
- When calling the API, set the `model` parameter to the group name

**Load Balancing Modes:**

| Mode | Description |
|------|-------------|
| 🔄 **Round Robin** | Cycles through channels sequentially for each request |
| 🎲 **Random** | Randomly selects an available channel for each request |
| 🛡️ **Failover** | Prioritizes high-priority channels, switches to lower priority only on failure |
| ⚖️ **Weighted** | Distributes requests based on configured channel weights |
| Least active, Fast start, Throughput | Rank routes using current load, recent first output times or output tokens per second |
| Price, Reliability, Balanced | Prefer lower configured prices, lower recent failure rates or a combination of price, load, latency and reliability |

The [operations guide](docs/gateway-operations.md) covers per-generation WebSocket accounting, background response recovery, live monitoring, quotas and optional daily snapshots.

> 💡 **Example**: Create a group named `gpt-4o`, add multiple providers' GPT-4o channels to it, then access all channels via a unified `model: gpt-4o`.

**Protocol Routing:**

- Each group can declare a preferred protocol family: `auto`, `openai_chat`, `openai_responses`, `anthropic_messages`, or `gemini_contents`
- `prefer_same_protocol` first tries same-protocol channels for direct passthrough, then falls back to cross-protocol conversion if needed
- `same_protocol_only` only allows same-protocol channels and returns `400` when none match
- `allow_cross_protocol` keeps the previous behavior and allows mixed-protocol routing immediately

### OpenAI Platform images, transcription, and realtime voice

1. Open **Channels → Create or Edit**, enter `https://api.openai.com/v1` as the base URL, add the OpenAI project key, and enter the upstream model ID for your project.
2. In **Selected Models**, click the pencil beside the model, choose an API protocol, and save the channel. Models follow the channel type by default. A highlight identifies explicit protocol settings.
3. Add the model to a group and use the group name as `model`. For a route pinned to a key or another API on the same model, expand **Group routes by key** in the pencil menu and add the route. Each route can be selected in a group with its own priority or weight.
4. In **Settings → API Key**, create an Octopus key and set its allowed groups and daily media limit. Send this key as `Authorization: Bearer <Octopus key>`.

| API protocol | Endpoint | Request format |
| --- | --- | --- |
| OpenAI Image Generation | `POST /v1/images/generations` | JSON with optional SSE previews |
| OpenAI Image Edit | `POST /v1/images/edits` | JSON or `multipart/form-data` with optional SSE previews |
| OpenAI Audio Transcription | `POST /v1/audio/transcriptions` | `multipart/form-data`, with a 25 MiB audio file limit |
| OpenAI Responses | `POST /v1/responses` | `image_generation` tool with optional SSE previews |
| OpenAI Realtime WebSocket | `GET /v1/realtime?model=<group name>` | Server-to-server WebSocket with Bearer authentication |

Media limits are counted per Octopus key and UTC day. A Realtime handshake uses one request from that limit, and all subsequent frames use the same model and key. Keys with a Max Cost require a positive daily media limit. Refer to OpenAI project billing for media costs.

Media logs show copyable request and response summaries with the model, endpoint parameters, available image counts and streaming events, file sizes, and usage. Prompt and transcript previews have a length limit. Enable media body archiving to download the original files for new requests from the same log entry.

---

### 💰 Price Management

Manage model pricing information in the system.

**Data Sources:**

- The system periodically syncs model pricing data from [models.dev](https://github.com/sst/models.dev)
- When creating a channel, if the channel contains models not in models.dev, the system automatically creates pricing information for those models on this page, so this page displays models that haven't had their prices fetched from upstream, allowing users to set prices manually
- Manual creation of models that exist in models.dev is also supported for custom pricing

**Price Priority:**

| Priority | Source | Description |
|:--------:|--------|-------------|
| 🥇 High | This Page | Prices set by user in price management page |
| 🥈 Low | models.dev | Auto-synced default prices |

> 💡 **Tip**: To override a model's default price, simply set a custom price for it in the price management page.

---

### Log filters

Use the toolbar at the top right of the logs page to combine session, client IP, and channel filters. Select an IP or session ID on a log card to filter by that value. Chat Completions and Messages use completed conversation prefixes within the group's session retention window when route affinity is enabled. Responses uses continuation information from the request and upstream response. Log records gain session and IP fields as new requests arrive. Existing rows can be filtered by channel.

Octopus records the direct peer IP by default. Behind a reverse proxy, set `server.trusted_proxies` to the IP addresses or CIDRs of your proxies to use forwarded client IPs.

### ⚙️ Settings

Global system configuration.

**Statistics Save Interval (minutes):**

Since the program handles numerous statistics, writing to the database on every request would impact read/write performance. The program uses this strategy:

- Statistics are first stored in **memory**
- Periodically **batch-written** to the database at the configured interval

> ⚠️ **Important**: When exiting the program, use proper shutdown methods (like `Ctrl+C` or sending `SIGTERM` signal) to ensure in-memory statistics are correctly written to the database. **Do NOT use `kill -9` or other forced termination methods**, as this may result in statistics data loss.

---

## 🔌 Client Integration

### OpenAI SDK

```python
from openai import OpenAI
import os

client = OpenAI(   
    base_url="http://127.0.0.1:8080/v1",   
    api_key="sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg", 
)
completion = client.chat.completions.create(
    model="octopus-openai",  # Use the correct group name
    messages = [
        {"role": "user", "content": "Hello"},
    ],
)
print(completion.choices[0].message.content)
```

### Claude Code

Edit `~/.claude/settings.json`

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:8080",
    "ANTHROPIC_AUTH_TOKEN": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg",
    "API_TIMEOUT_MS": "3000000",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
    "ANTHROPIC_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_SMALL_FAST_MODEL": "octopus-haiku-4-5",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "octopus-haiku-4-5"
  }
}
```

### Codex

Edit `~/.codex/config.toml`

```toml
model = "octopus-codex" # Use the correct group name

model_provider = "octopus"

[model_providers.octopus]
name = "octopus"
base_url = "http://127.0.0.1:8080/v1"
```

Edit `~/.codex/auth.json`

```json
{
  "OPENAI_API_KEY": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg"
}
```

---

## 🤝 Acknowledgments

- 🙏 [looplj/axonhub](https://github.com/looplj/axonhub) - The LLM API adaptation module in this project is directly derived from this repository
- 📊 [sst/models.dev](https://github.com/sst/models.dev) - AI model database providing model pricing data
