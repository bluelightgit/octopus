<div align="center">

<img src="web/public/logo.svg" alt="Octopus Logo" width="120" height="120">

### Octopus

**为个人打造的简单、美观、优雅的 LLM API 聚合与负载均衡服务**

简体中文 | [English](README.md)

</div>

本项目是 Octopus 源项目的 fork。相较于源项目，增加了低负载时的 SQLite 自动维护，以及超大 Relay 请求/响应原文的外置无损存储、鉴权下载/复制和 ZIP 备份支持。

## ✨ 特性

- 🔀 **多渠道聚合** - 支持接入多个 LLM 供应商渠道，统一管理
- 🔑 **多Key支持** - 单渠道支持配置多 Key
- ⚡ **智能优选** - 单渠道多端点，智能选择延迟最小的端点请求
- ⚖️ **负载均衡** - 自动分配请求，确保服务稳定高效
- 🔄 **协议互转** - 支持 OpenAI Chat / OpenAI Responses / Anthropic 三种 API 格式互相转换
- 💰 **价格同步** - 自动更新模型价格
- 🔃 **模型同步** - 自动与渠道同步可用模型列表，省心省力
- 📊 **数据统计** - 全面的请求统计、Token 消耗、费用追踪
- 🎨 **优雅界面** - 简洁美观的 Web 管理面板
- 🗄️ **多数据库支持** - 支持 SQLite、MySQL、PostgreSQL


## 🚀 快速开始

### 🐳 Docker 运行

直接运行

```bash
docker run -d --name octopus -v /path/to/data:/app/data -p 8080:8080 ghcr.io/bluelightgit/octopus:latest
```

或者使用 docker compose 运行

```bash
wget https://raw.githubusercontent.com/bluelightgit/octopus/refs/heads/dev/docker-compose.yml
docker compose up -d
```


### 📦 从 Release 下载

从 [Releases](https://github.com/bluelightgit/octopus/releases) 下载对应平台的二进制文件，然后运行：

```bash
./octopus start
```

### 🛠️ 源码运行

**环境要求：**
- Go 1.26.11 或更高版本
- Node.js 18+
- pnpm

```bash
# 克隆项目
git clone https://github.com/bluelightgit/octopus.git
cd octopus
# 构建前端
cd web && pnpm install && pnpm run build && cd ..
# 移动前端产物到 static 目录
mv web/out static/
# 启动后端服务
go run main.go start 
```

> 💡 **提示**：前端构建产物会被嵌入到 Go 二进制文件中，所以必须先构建前端再启动后端。

**开发模式**

```bash
cd web && pnpm install && NEXT_PUBLIC_API_BASE_URL="http://127.0.0.1:8080" pnpm run dev
## 新建终端,启动后端服务
go run main.go start
## 访问前端地址
http://localhost:3000
```

### 🔐 首次登录

初始管理员为 admin。空库首次启动可通过环境变量 OCTOPUS_INITIAL_ADMIN_PASSWORD 指定 12–72 字节的密码。未设置时请从服务工作目录下的 data/initial-admin-password 读取随机密码。首次登录后请改密，改密后程序删除该文件。已有账户不会被覆盖。管理会话最长 24 小时，重启或修改账户将使原会话失效。

### 📝 配置文件

配置文件默认位于 `data/config.json`，首次启动时自动生成。

**完整配置示例：**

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

**配置项说明：**

| 配置项 | 说明 | 默认值 |
|--------|------|--------|
| `server.host` | 监听地址 | `0.0.0.0` |
| `server.port` | 服务端口 | `8080` |
| `database.type` | 数据库类型 | `sqlite` |
| `database.path` | 数据库连接地址 | `data/data.db` |
| `log.level` | 日志级别 | `info` |

**Relay 原始正文存储：**

Relay 日志只保存客户端发送的原始请求体和最终返回给客户端的原始响应体，不保存协议转换过程中的中间格式。正文不超过 `inline_max_bytes` 时完整写入 SQLite；超过阈值时，SQLite 只保存前缀、大小、SHA-256 和引用，完整字节流以 gzip 文件保存到 `data/relay-bodies`。日志详情中的复制/下载按钮会通过鉴权接口读取完整正文。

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

`directory` 必须位于持久化数据卷中。服务启动和日志保留清理时会删除未被数据库或内存日志引用的外部文件；因此备份日志时不能只备份 SQLite 文件。设置页面勾选“包含日志”和“包含日志完整正文”会下载包含 `database.json` 与外部正文文件的 ZIP 归档，导入时支持该 ZIP；仅下载 JSON 时仍保持原有逻辑备份格式。

如需关闭外置正文存储，可设置 `relay_body_storage.enabled` 为 `false`。此时旧的 `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_REQUEST_BYTES` 和 `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_RESPONSE_BYTES` 限制仍用于兼容模式，超过限制的正文只能保留前缀。

正文下载接口为 `GET /api/v1/log/:id/body?kind=request` 或 `kind=response`，需要管理端鉴权。

在「设置 → 日志设置」开启「采集媒体原文」后，新的请求和连接会将媒体原文归档到配置的文件仓库。后台保存前继承启动配置 `relay_body_storage.capture_media`，默认关闭。后台保存后以该设置为准。归档需要启用正文存储。日志详情仍显示摘要，下载按钮读取独立文件。HTTP 归档保留 JSON、multipart 边界和文件字节、客户端收到的 SSE 字节流。下载响应的 `X-Original-Content-Type` 可用于识别已有的原始正文类型，包括 multipart 的 `boundary`。Realtime 和 Responses 生图 WebSocket 的上下行正文各导出一个 JSON Lines 文件，每行的 `message_type` 和 `payload_base64` 记录一条应用消息。对 `payload_base64` 解码即可得到原始消息字节。

如需接入 AWS S3 或 RustFS 等兼容对象存储，可参考 [S3 文件存储配置](docs/s3-storage.md)，包括历史原文迁移、备份恢复和免持久卷部署。

**SQLite 后台维护：**

SQLite 模式默认启用低负载后台维护。它会先按日志保留周期清理旧日志，然后仅在没有活跃 relay 请求且空闲达到指定时间时，分批执行增量 vacuum。SSE 等长连接仍处于 relay 请求期间时不会执行维护。

可以在 `data/config.json` 中配置：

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

也可以使用同名环境变量覆盖，例如 `OCTOPUS_SQLITE_MAINTENANCE_IDLE_SECONDS`。`min_database_bytes` 为 0 可取消数据库总大小门槛；不建议将 `max_pages_per_run` 或 `max_duration_seconds` 设置得过大。

如果数据库的 `auto_vacuum` 仍为 `none`，需要先停止服务并执行一次 `octopus sqlite repair`，之后后台增量 vacuum 才能生效。

**数据库配置：**

支持三种数据库：

| 类型 | `database.type` | `database.path` 格式 |
|------|-----------------|---------------------|
| SQLite | `sqlite` | `data/data.db` |
| MySQL | `mysql` | `user:password@tcp(host:port)/dbname` |
| PostgreSQL | `postgres` | `postgresql://user:password@host:port/dbname?sslmode=disable` |

**MySQL 配置示例：**

```json
{
  "database": {
    "type": "mysql",
    "path": "root:password@tcp(127.0.0.1:3306)/octopus"
  }
}
```

**PostgreSQL 配置示例：**

```json
{
  "database": {
    "type": "postgres",
    "path": "postgresql://user:password@localhost:5432/octopus?sslmode=disable"
  }
}
```

> 💡 **提示**：MySQL 和 PostgreSQL 需要先手动创建数据库，程序会自动创建表结构。

已有 SQLite 实例可按 [PostgreSQL 迁移指南](docs/postgres-migration.md) 切换数据库并恢复历史数据。

**环境变量：**

所有配置项均可通过环境变量覆盖，格式为 `OCTOPUS_` + 配置路径（用 `_` 连接）：

| 环境变量 | 对应配置项 |
|----------|-----------|
| `OCTOPUS_SERVER_PORT` | `server.port` |
| `OCTOPUS_SERVER_HOST` | `server.host` |
| `OCTOPUS_SERVER_TRUSTED_PROXIES` | `server.trusted_proxies`（逗号分隔的 IP 或 CIDR） |
| `OCTOPUS_DATABASE_TYPE` | `database.type` |
| `OCTOPUS_DATABASE_PATH` | `database.path` |
| `OCTOPUS_LOG_LEVEL` | `log.level` |
| `OCTOPUS_GITHUB_PAT` | 用于获取最新版本时的速率限制(可选) |
| `OCTOPUS_RELAY_MAX_SSE_EVENT_SIZE` | 最大 SSE 事件大小(可选) |
| `OCTOPUS_RELAY_UPSTREAM_HEADER_TIMEOUT_MS` | Relay 上游响应头超时，默认 30000ms |
| `OCTOPUS_RELAY_NON_STREAM_TIMEOUT_MS` | Relay 非流式请求总超时，默认 300000ms |
| `OCTOPUS_RELAY_STREAM_IDLE_TIMEOUT_MS` | Relay 流式请求事件空闲超时，默认 90000ms |
| `OCTOPUS_RELAY_RESPONSES_PRELUDE_TIMEOUT_MS` | OpenAI Responses 同协议透传且仅收到前导事件时的兜底超时；仅在分组首 token 超时未设置时生效，默认 30000ms |
| `OCTOPUS_SQLITE_MAINTENANCE_ENABLED` | 是否启用 SQLite 后台维护，默认 `true` |
| `OCTOPUS_SQLITE_MAINTENANCE_INTERVAL_SECONDS` | SQLite 维护任务间隔，默认 600 秒 |
| `OCTOPUS_SQLITE_MAINTENANCE_IDLE_SECONDS` | 触发维护前需要保持空闲的时间，默认 300 秒 |
| `OCTOPUS_SQLITE_MAINTENANCE_MIN_DATABASE_BYTES` | 数据库总大小门槛，默认 536870912 字节 |
| `OCTOPUS_SQLITE_MAINTENANCE_MIN_RECLAIMABLE_BYTES` | 可回收空间门槛，默认 67108864 字节 |
| `OCTOPUS_SQLITE_MAINTENANCE_WAL_CHECKPOINT_THRESHOLD_BYTES` | WAL checkpoint 门槛，默认 67108864 字节 |
| `OCTOPUS_SQLITE_MAINTENANCE_MAX_PAGES_PER_RUN` | 每次最多回收的页数，默认 4096 |
| `OCTOPUS_SQLITE_MAINTENANCE_MAX_DURATION_SECONDS` | 单次维护最长时间，默认 5 秒 |
| `OCTOPUS_RELAY_BODY_STORAGE_ENABLED` | 是否启用外置原始正文存储，默认 `true` |
| `OCTOPUS_RELAY_BODY_STORAGE_DIRECTORY` | 外置正文目录，默认 `data/relay-bodies` |
| `OCTOPUS_RELAY_BODY_STORAGE_INLINE_MAX_BYTES` | 直接写入 SQLite 的正文上限，默认 1048576 |
| `OCTOPUS_RELAY_BODY_STORAGE_PREVIEW_MAX_BYTES` | 超限正文在 SQLite 中保留的前缀大小，默认 262144 |
| `OCTOPUS_RELAY_BODY_STORAGE_COMPRESSION` | 外置正文压缩方式：`gzip` 或 `none`，默认 `gzip` |
| `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_REQUEST_BYTES` | 仅在外置存储关闭时生效的兼容请求体上限，`0` 表示不截断 |
| `OCTOPUS_RELAY_MAX_LOGGED_CLIENT_RESPONSE_BYTES` | 仅在外置存储关闭时生效的兼容响应体上限，`0` 表示不截断 |


## 📸 界面预览

### 🖥️ 桌面端

<div align="center">
<table>
<tr>
<td align="center"><b>首页</b></td>
<td align="center"><b>渠道</b></td>
<td align="center"><b>分组</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-home.png" alt="首页" width="400"></td>
<td><img src="web/public/screenshot/desktop-channel.png" alt="渠道" width="400"></td>
<td><img src="web/public/screenshot/desktop-group.png" alt="分组" width="400"></td>
</tr>
<tr>
<td align="center"><b>价格</b></td>
<td align="center"><b>日志</b></td>
<td align="center"><b>设置</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-price.png" alt="价格" width="400"></td>
<td><img src="web/public/screenshot/desktop-log.png" alt="日志" width="400"></td>
<td><img src="web/public/screenshot/desktop-setting.png" alt="设置" width="400"></td>
</tr>
</table>
</div>

### 📱 移动端

<div align="center">
<table>
<tr>
<td align="center"><b>首页</b></td>
<td align="center"><b>渠道</b></td>
<td align="center"><b>分组</b></td>
<td align="center"><b>价格</b></td>
<td align="center"><b>日志</b></td>
<td align="center"><b>设置</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/mobile-home.png" alt="移动端首页" width="140"></td>
<td><img src="web/public/screenshot/mobile-channel.png" alt="移动端渠道" width="140"></td>
<td><img src="web/public/screenshot/mobile-group.png" alt="移动端分组" width="140"></td>
<td><img src="web/public/screenshot/mobile-price.png" alt="移动端价格" width="140"></td>
<td><img src="web/public/screenshot/mobile-log.png" alt="移动端日志" width="140"></td>
<td><img src="web/public/screenshot/mobile-setting.png" alt="移动端设置" width="140"></td>
</tr>
</table>
</div>


## 📖 功能说明

### 📡 渠道管理

渠道是连接 LLM 供应商的基础配置单元。

**Base URL 说明：**

程序会根据渠道类型自动补全 API 路径，您只需填写基础 URL 即可：

| 渠道类型 | 自动补全路径 | 填写 URL | 完整请求地址示例 |
|----------|-------------|----------|-----------------|
| OpenAI Chat | `/chat/completions` | `https://api.openai.com/v1` | `https://api.openai.com/v1/chat/completions` |
| OpenAI Responses | `/responses` | `https://api.openai.com/v1` | `https://api.openai.com/v1/responses` |
| Anthropic | `/messages` | `https://api.anthropic.com/v1` | `https://api.anthropic.com/v1/messages` |
| Gemini | `/models/:model:generateContent` | `https://generativelanguage.googleapis.com/v1beta` | `https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent` |

> 💡 **提示**：填写 Base URL 时无需包含具体的 API 端点路径，程序会自动处理。

---

### 📁 分组管理

分组用于将多个渠道聚合为一个统一的对外模型名称。

**核心概念：**

- **分组名称** 即程序对外暴露的模型名称
- 调用 API 时，将请求中的 `model` 参数设置为分组名称即可

**负载均衡模式：**

| 模式 | 说明 |
|------|------|
| 🔄 **轮询** | 每次请求依次切换到下一个渠道 |
| 🎲 **随机** | 每次请求随机选择一个可用渠道 |
| 🛡️ **故障转移** | 优先使用高优先级渠道，仅当其故障时才切换到低优先级渠道 |
| ⚖️ **加权分配** | 根据渠道设置的权重比例分配请求 |
| 最少并发 | 优先选择当前活跃生成数较少的渠道和模型 |
| 首响优先 | 根据近期首个有效输出耗时排序，降低失败候选的优先级 |
| 吞吐优先 | 根据输出 Token 与请求用时估算输出速度 |
| 低价优先 | 按实际模型的输入与输出单价之和排序，缺少单价时排在最后 |
| 成功率优先 | 优先选择近期失败较少的候选 |
| 综合调度 | 综合活跃请求、首响、失败情况和已配置的价格 |

> 💡 **示例**：创建分组名称为 `gpt-4o`，将多个供应商的 GPT-4o 渠道加入该分组，即可通过统一的 `model: gpt-4o` 访问所有渠道。

**协议路由：**

- 每个分组都可以声明协议族：`auto`、`openai_chat`、`openai_responses`、`anthropic_messages`、`gemini_contents`
- `prefer_same_protocol` 会优先尝试同协议直通；若没有可用同协议渠道，再回退到跨协议转换
- `same_protocol_only` 只允许同协议渠道；若没有匹配渠道会直接返回 `400`
- `allow_cross_protocol` 保持原有行为，允许立即进入跨协议路由

### Responses WebSocket 与断线重连

分组选择 `openai_responses` 并开启 Responses WebSocket，渠道和上游均需支持 `GET /v1/responses` 的 WebSocket 升级。开启路由亲和后，网关在转发上游响应标识前就记录对应渠道。即使旧连接仍在使用，新连接也可以通过 `previous_response_id` 找回原路由。上游能否复用该响应取决于其状态保留策略。

开启路由亲和后，如果 Codex 重发完整输入且缺少其他会话线索，网关会用 `client_metadata.thread_id` 关联日志。该字段不参与渠道选择或请求去重。客户端断开时网关关闭对应上游连接，不会后台继续生成或自动重放输出。网关为每次生成单独结算用量并记录终止状态。同一连接需要保持请求分组不变。

管理后台新增「运行中心」。后台任务恢复、检测、用量分析、Key 限额和备份说明见[网关运行指南](docs/gateway-operations.md)。

### OpenAI 平台生图、转写和实时语音

1. 打开 **渠道 → 创建渠道 / 编辑渠道**。基础 URL 填 `https://api.openai.com/v1`，在 API Key 列表中添加 OpenAI 项目 Key，并在模型输入框中添加项目可用的上游模型 ID。
2. 在 **已选模型** 点模型旁的铅笔按钮，选择下表中的接口协议并保存渠道。默认跟随渠道类型，单独指定协议的模型会以描边高亮显示。
3. 打开 **分组**，添加模型并保存。调用接口时将分组名称作为 `model`。需要固定 Key 或为同一模型补充另一接口时，从铅笔菜单展开 **按 Key 配置分组路由**，添加后可在分组中单独选择并设置优先级或权重。
4. 打开 **设置 → API Key**，为调用方创建 Octopus Key，按需设置允许的分组和媒体请求每日上限。调用方使用 `Authorization: Bearer <Octopus Key>`。

| 接口协议 | 调用接口 | 请求格式 |
| --- | --- | --- |
| OpenAI Image Generation | `POST /v1/images/generations` | JSON，支持 SSE 预览 |
| OpenAI Image Edit | `POST /v1/images/edits` | JSON 或 `multipart/form-data`，支持 SSE 预览 |
| OpenAI Audio Transcription | `POST /v1/audio/transcriptions` | `multipart/form-data`，音频文件上限 25 MiB |
| OpenAI Responses | `POST /v1/responses` | 通过 `image_generation` 工具生图，支持 SSE 预览 |
| OpenAI Realtime WebSocket | `GET /v1/realtime?model=<分组名称>` | 服务端 Bearer 鉴权，连接建立后双向转发 WebSocket 帧 |

媒体限额按 UTC 日期和 Octopus Key 计数。一次 Realtime 握手占用一个请求额度，后续帧沿用已连接的模型和 Key。使用金额上限的 Key 需要设置正数的媒体日限额。当前媒体用量以次数限制，费用以 OpenAI 平台账单为准。

媒体调用的日志详情提供可复制的请求和响应摘要。摘要包含模型、接口参数、已知的图片数量和流式事件、文件大小、可用用量等。提示词和转写内容按长度留存预览。启用媒体原文归档后，可以从同一条日志下载新请求的完整原文文件。

---

### 💰 价格管理

管理系统中的模型价格信息。

**数据来源：**

- 系统会定期从 [models.dev](https://github.com/sst/models.dev) 同步更新模型价格数据
- 当创建渠道时，若渠道包含的模型不在 models.dev 中，系统会自动在此页面创建该模型的价格信息,所以此页面显示的是没有从上游获取到价格的模型，用户可以手动设置价格
- 也支持手动创建 models.dev 中已存在的模型，用于自定义价格

**价格优先级：**

| 优先级 | 来源 | 说明 |
|:------:|------|------|
| 🥇 高 | 本页面 | 用户在价格管理页面设置的价格 |
| 🥈 低 | models.dev | 自动同步的默认价格 |

> 💡 **提示**：如需覆盖某个模型的默认价格，只需在价格管理页面为其设置自定义价格即可。

---

### 日志筛选

日志页右上角可以组合筛选会话、客户端 IP 和渠道。点击日志卡片上的 IP 或会话 ID，即可按该值筛选。开启路由亲和的 Chat Completions 和 Messages 请求，会在分组的会话保持时间内按已完成的对话前缀关联。Responses 使用请求和上游响应里的续接信息。会话和 IP 从新请求开始记录，已有日志可按渠道筛选。

默认记录直连地址。经反向代理访问时，将代理的 IP 或 CIDR 加入 `server.trusted_proxies`，Octopus 才会从这些代理的转发请求头读取客户端 IP。

### ⚙️ 设置

系统全局配置项。

**统计保存周期（分钟）：**

由于程序涉及大量统计项目，若每次请求都直接写入数据库会影响读写性能。因此程序采用以下策略：

- 统计数据先保存在 **内存** 中
- 按设定的周期 **定期批量写入** 数据库

> ⚠️ **重要提示**：退出程序时，请使用正常的关闭方式（如 `Ctrl+C` 或发送 `SIGTERM` 信号），以确保内存中的统计数据能正确写入数据库。**请勿使用 `kill -9` 等强制终止方式**，否则可能导致统计数据丢失。




## 🔌 客户端接入

### OpenAI SDK

```python
from openai import OpenAI
import os

client = OpenAI(   
    base_url="http://127.0.0.1:8080/v1",   
    api_key="sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg", 
)
completion = client.chat.completions.create(
    model="octopus-openai",  // 填写正确的分组名称
    messages = [
        {"role": "user", "content": "Hello"},
    ],
)
print(completion.choices[0].message.content)
```

### Claude Code

编辑 `~/.claude/settings.json`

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

编辑 `~/.codex/config.toml`

```toml
model = "octopus-codex" # 填写正确的分组名称

model_provider = "octopus"

[model_providers.octopus]
name = "octopus"
base_url = "http://127.0.0.1:8080/v1"
```
编辑 `~/.codex/auth.json`

```json
{
  "OPENAI_API_KEY": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg"
}
```


---

## 🤝 致谢

- 🙏 [looplj/axonhub](https://github.com/looplj/axonhub) - 本项目的 LLM API 适配模块直接源自该仓库的实现
- 📊 [sst/models.dev](https://github.com/sst/models.dev) - AI 模型数据库，提供模型价格数据
