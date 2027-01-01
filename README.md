# Vauldy Community Edition · 社区版

**Your private, permanent, and secure family digital safe** / *私人的、永久的、安全的家庭数字保险箱*

[Go](https://go.dev)
[React](https://react.dev)
[TypeScript](https://www.typescriptlang.org)
[SQLite](https://sqlite.org)
[Docker](https://docker.com)
[Website](https://knoxmedia.github.io/)

[English](#english) · [中文](#中文) · [Download v0.1.6 / 下载](https://github.com/knoxmedia/Vauldy/releases/tag/0.1.6) · [Release notes / 发布说明](./.release-notes-v0.1.6.md)

---

## English

### Overview

**Vauldy** is a self-hosted media library for movies, TV shows, music, photos and documents. Store files on your own disks or mounted folders and choose who can browse each library.

Vauldy ships as a single binary with an embedded web UI, or as a Docker container. It runs anywhere — a home NAS, an old PC, a Raspberry Pi alternative, or a VPS you control.

**New in v0.1.6** — Light and dark themes, reverse proxy sub-paths, folder-scoped browsing, improved media uploads and more reliable background tasks. [See all changes](./.release-notes-v0.1.6.md).


| Item         | Details                                            |
| ------------ | -------------------------------------------------- |
| Backend | Go 1.25.4+ · Gin · SQLite |
| Frontend     | React 19 · TypeScript 6 · Ant Design 6 · Vite 8    |
| Media Engine | FFmpeg / FFprobe |
| Storage | Optional local encryption with resumable processing |
| Task Control | Unified task plane · resource scheduler · durable ingest & publication |
| Default Port | `8200`                                             |
| Platforms    | Windows / Linux / macOS / Docker                   |
| Releases     | `build.ps1` cross-compiles 6 binaries (Win/Linux/macOS × amd64/arm64) · Docker Hub `knoxmedia/vauldy` (amd64/arm64) |


**Default demo accounts** (auto-created on first boot — change immediately in production):


| Username | Password    | Role          |
| -------- | ----------- | ------------- |
| `admin`  | `admin123`  | Administrator |
| `viewer` | `viewer123` | Regular user  |


---

### Why Vauldy?

| Principle            | What it means                                                        |
| -------------------- | -------------------------------------------------------------------- |
| 🔐 **Local storage** | Keep your media on disks or mounted folders you control. |
| 🛡️ **Folder permissions** | Give each user access to selected folders in a library. |
| 👁️ **Zero Telemetry** | No analytics, no phone-home, no tracking. Your data is yours.        |
| 🧱 **Offline playback** | Play local files offline. Online metadata providers need a connection. |
| 🔑 **You Hold the Keys** | JWT auth, OAuth credentials, per-library ACL — you decide who sees what. |


---

### Feature Matrix

| Domain              | Capabilities                                                                                      |
| ------------------- | ------------------------------------------------------------------------------------------------- |
| 🏦 Media Vault       | Movies · TV · Anime · Music · Photos · Documents — multiple libraries, each with dedicated browse & playback UI |
| 🔐 Local encryption | Resumable encryption for media and derived assets |
| ▶️ Secure Playback   | Direct MP4 · HLS adaptive streaming · JIT on-demand transcode · Global music player          |
| 🔍 Metadata          | TMDB · TVDB · Douban · Bangumi · OMDb · AI LLM fallback · cast/crew scraping                     |
| 🖼️ Previews          | Scrubber sprite thumbnails + WebVTT timeline, poster pre-capture during scan                      |
| 📝 Subtitles         | Embedded extraction · Sidecar scan · PGS bitmap OCR · Whisper ASR · LLM proofreading              |
| 🎵 Multi-audio       | Pre-extracted audio tracks, multi-audio HLS master playlist                                       |
| ⚙️ Task Manager      | Unified task control plane · overview & drill-down · batch actions · alignment display            |
| 🛠️ Resource Scheduler | Capacity reservations · queue claims · admission explain · aging & library fairness              |
| 🔄 Durable Ingest    | Enqueue/claim/recovery · immutable processing lifecycle · publication policy v3 · scan coordination |
| 👥 Access Control    | Multi-role accounts · Library-level ACL · Parental controls (ratings + PIN + time windows)        |
| 🔒 Auth & Tokens     | JWT sessions · OAuth client credentials · Bearer / Query token dual mode                          |
| 🛠️ Deployment | Single server or Docker, with optional reverse proxy sub-path |


---

### System Architecture

#### Core Architecture

```mermaid
flowchart TB
  subgraph Client["Clients"]
    Web["Web UI (React)"]
    APIClient["Third-party / OAuth clients"]
  end

  subgraph Server["Vauldy Service (cmd/server)"]
    Router["Gin API Router"]
    Auth["JWT / OAuth Auth"]
    Handler["Business Handlers"]
  end

  subgraph Core["Core Layer (internal/)"]
    Scanner["Library Scan & File Watch"]
    Ingest["Ingest (enqueue/claim/recovery)"]
    Publication["Publication (policy v2 DAG)"]
    PostIngest["Post-ingest (poster/encrypt)"]
    Scheduler["Resource Scheduler"]
    TaskCtrl["Task Control Plane"]
    TaskAlign["Task Alignment"]
    Scraper["Metadata Scraping"]
    TVStore["Series / Season / Episode"]
    MusicStore["Albums / Artists / Genres"]
    PhotoAI["Photo Classify / Face / Geo"]
    DocParse["Document Parse & PDF Preview"]
    Transcode["On-demand HLS transcoding"]
    JIT["On-Demand Transcode Sessions"]
    Preview["Preview Thumbnails"]
    Subtitle["Subtitle Pipeline & OCR/ASR"]
    Lyric["Lyric ASR"]
  end

  subgraph Workers["Background Workers"]
    TW["Transcode Worker"]
    ATW["Audio Track Extraction"]
    KFW["Keyframe Indexing"]
    LTW["Lyric Tasks"]
    PCW["Photo Classify"]
    PFW["Face Clustering"]
    DCW["Document Covers"]
  end

  subgraph Storage["Encrypted Storage"]
    SQLite[("SQLite (local)")]
    FS["Local Files / Mounted Paths"]
    Cache["Transcode / Preview / Subtitle Cache"]
    MetaLib["Scraped Artwork Library"]
  end

  Web --> Router
  APIClient --> Router
  Router --> Auth --> Handler
  Handler --> Core
  Scanner --> Ingest
  Ingest --> Publication
  Publication --> PostIngest
  Scheduler --> Workers
  TaskCtrl --> TaskAlign
  Core --> Workers
  Core --> SQLite
  Workers --> FS
  Workers --> Cache
  Scraper --> MetaLib
  Scanner --> FS
```

#### Deployment modes

Run the embedded server directly or in Docker. Both serve the UI and API on port `8200` by default. Mount persistent storage for the database, keys and media when using Docker.


---

### Key Design Principles

1. **Local storage.** Your library lives on your own filesystem. You choose the metadata providers.
2. **Local encryption.** Enable encryption for selected libraries and back up the keys with your data.
3. **Single-binary simplicity.** `cmd/server` embeds the React frontend — one command, one process, one port.
4. **Durable by design.** Ingest, publication, and task control persist every step — crash-safe with startup recovery and self-repair.
5. **Permissions you control.** Per-library ACL, parental controls with PIN and schedule windows, OAuth credentials for external integrations.
6. **Sub-path support.** Serve the UI and API under one reverse proxy prefix.
7. **Offline playback.** Local playback works without online metadata lookups.

---

### Project Layout

```
vauldy/
├── .github/workflows/   # CI: desktop builds + Docker Hub publishing
├── cmd/
│   ├── server/           # Main entrypoint
│   ├── buildinfo-check/  # Release metadata validation helper
│   ├── dedupe-scheduled/ # Scheduled dedupe helper
│   └── doctrans-test/    # Office→PDF conversion smoke test
├── api/
│   ├── handler/          # REST handlers (~86 files)
│   ├── middleware/       # JWT · CORS
│   └── router.go
├── internal/
│   ├── scanner/          # Library scan & fsnotify watcher
│   ├── ingest/           # Durable enqueue / claim / recovery
│   ├── publication/      # Immutable processing lifecycle (policy v2 DAG)
│   ├── postingest/       # Post-ingest orchestration (poster / encrypt)
│   ├── scheduler/        # Resource scheduler, reservations, admission
│   ├── taskcontrol/      # Unified task control plane (overview/query/mutations)
│   ├── taskalign/        # Per-media task alignment & display status
│   ├── scancoord/        # Scan coordination / concurrency guard
│   ├── sqliteretry/      # Safe SQLite busy/retry handling
│   ├── scraper/          # TMDB / Douban / Bangumi providers
│   ├── caststore/        # Cast & crew metadata store
│   ├── personscrape/     # Person metadata scraping
│   ├── tvparse/          # TV filename parser
│   ├── tvstore/          # Series · season · episode models
│   ├── musicparse/       # Music filename / ID3 parser
│   ├── musicstore/       # Album · artist · genre aggregation
│   ├── musiclyrics/      # Lyric parsing (LRC/VTT)
│   ├── lyrictask/        # Lyric ASR tasks
│   ├── photoparse/       # Photo EXIF/GPS parser
│   ├── photoclass/       # Photo AI classify (heuristic/ONNX)
│   ├── photoface/        # Face detect & person clustering
│   ├── photogeocode/     # GPS reverse geocoding
│   ├── imagethumb/       # Photo thumb/medium generation
│   ├── docparse/         # Document metadata (PDF/EPUB)
│   ├── doccover/         # Document cover generation
│   ├── doctrans/         # Office → PDF preview
│   ├── transcode/        # HLS transcoding
│   ├── jit/              # On-demand transcode sessions (+ hwenc detection)
│   ├── preview/          # Scrubber sprite thumbnails
│   ├── subtitle/         # Subtitle pipeline (extract/OCR/ASR)
│   ├── recognition/      # ASR/OCR tool install & probe
│   ├── atrack/           # Audio track extraction
│   ├── keyframe/         # Keyframe indexing
│   ├── upload/           # Chunked upload service
│   ├── monitor/          # Real-time filesystem watcher
│   ├── metadatalib/      # Local artwork library
│   ├── mediautil/        # Codec compatibility checks
│   ├── storage/          # Encryption, staging, volume guards
│   ├── crypto/           # Resumable AES-CTR encryption sessions
│   ├── libraryprocessing/# Per-library processing option wiring
│   ├── branding/         # App name / favicon branding
│   ├── progressctx/      # Progress-driven task timeouts
│   ├── playback/         # Playback plan & completion evidence
│   ├── config/           # YAML config loading
│   ├── store/            # SQLite schema & migrations
│   ├── auth/             # JWT generate & validate
│   ├── webembed/         # Embedded web/dist (go:embed)
│   └── model/            # Internal data models
├── pkg/
│   ├── ffprobe/          # FFprobe wrapper
│   ├── fileutil/         # File type / extension detection
│   └── hashutil/         # Hash utilities
├── web/                  # React SPA frontend
│   └── src/
│       ├── pages/        # Home · Browse · Play/Read · Admin · Task Manager
│       ├── components/   # Task manager · music player · photo lightbox
│       └── i18n/         # Locales: zh-CN, zh-TW, en, ja, ko
├── tools/
│   ├── ffmpeg/bin/       # ffmpeg/ffprobe binaries
│   ├── asr/              # ASR scripts (Whisper/Paraformer)
│   ├── subtitle_ocr/     # Bitmap subtitle OCR scripts
│   ├── photo_classify/   # ONNX image classification model
│   ├── photo_face/       # InsightFace detection
│   └── doctran/          # Portable LibreOffice (doc preview)
├── data/                 # Runtime data (DB/caches/uploads)
├── config.yml            # Runtime configuration
├── build.ps1             # Release build (6-platform cross-compile)
├── docker/               # Container-friendly default config.yml
├── Dockerfile
└── docker-compose.yml
```

---

### Quick Start

#### Install or upgrade v0.1.6

[Download the Community Edition](https://github.com/knoxmedia/Vauldy/releases/tag/0.1.6) for Windows, Linux or macOS (AMD64 and ARM64). Verify the file against `SHA256SUMS`. All six builds embed the web UI. The Windows and Linux AMD64 archives include FFmpeg and FFprobe. For standalone binaries, install both separately and set their paths in `config.yml`.

On Linux AMD64, extract the archive and run `./startup.sh` from its `vauldy` directory. The launcher sets the bundled library paths. On Windows AMD64, run `vauldy.exe` from the extracted folder.

For an upgrade, stop the server, back up `config.yml`, the data directory and any external database or keys, then replace the executable. Keep the existing configuration. [Read the upgrade notes](./.release-notes-v0.1.6.md).

#### Build prerequisites

- Go 1.25.4 or later
- Node.js 22.12+ with npm for the web UI
- FFmpeg / FFprobe

#### Key Configuration

Edit `config.yml` before deployment. The example uses Windows tool paths and an optional proxy prefix.

```yaml
security:
  jwt_secret: "change-me-in-production-use-long-random-string"  # ⚠️ Required

branding:
  app_name: "Vauldy"   # Shown in sidebar, browser tab, favicon

ffmpeg:
  ffprobe_path: "tools/ffmpeg/bin/ffprobe.exe"   # Windows
  ffmpeg_path:  "tools/ffmpeg/bin/ffmpeg.exe"    # Linux: /usr/bin/ffmpeg

# Optional: restrict media extensions per category (defaults cover all built-in types)
scan:
  file_extensions:
    video: [".mp4", ".mkv", ".webm", ".avi", ".mov", ".ts"]
    audio: [".mp3", ".flac", ".wav", ".aac", ".m4a"]

# Optional reverse proxy prefix. Leave empty to serve at the root.
server:
  context_path: "/vauldy"
```

With this example, open `http://localhost:8200/vauldy/` and forward the prefix unchanged. API calls start with `/vauldy/api/v1/`. Omit `context_path` to keep existing root URLs.

#### Development

```powershell
# Backend (from project root)
go run ./cmd/server

# Frontend (separate terminal)
cd web && npm install && npm run dev   # http://localhost:5173 → proxies API to :8200
```

#### Release Build

```powershell
# Cross-compiles 6 binaries (Windows/Linux/macOS × amd64/arm64)
# with the web UI embedded — requires a clean working tree.
.\build.ps1
# Development artifact from a dirty tree:
.\build.ps1 -AllowDirty
# Outputs land in bin/
```

#### Production

```powershell
cd web && npm run build && cd ..
go build -o vauldy ./cmd/server
./vauldy
```

#### Docker

Pre-built images (**linux/amd64 + linux/arm64**) are published to **Docker Hub** as `knoxmedia/vauldy`:

```bash
docker pull knoxmedia/vauldy:latest

docker run -d \
  --name vauldy \
  -p 8200:8200 \
  -v ./data:/app/data \
  -v /your/media:/media \
  knoxmedia/vauldy:latest
```

Or with the bundled `docker-compose.yml`:

```bash
docker compose up -d   # uses knoxmedia/vauldy:latest
```

> The image ships ffmpeg/ffprobe plus a container-friendly default config. Mount your own config at `/app/config.yml` to override, and mount your media directories wherever you like (then add those paths as library folders in the admin console). Build from source with `docker build -t knoxmedia/vauldy:local .`.

**Hardware transcoding (NVENC)**

- **linux/amd64** images bundle the release ffmpeg build with NVENC / NPP / fdk-aac, so NVIDIA GPU transcoding works out of the box.
- **linux/arm64** images use Debian's ffmpeg (software transcode only).

To enable NVENC you need the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) on the host, then pass `--gpus all`:

```bash
docker run -d \
  --name vauldy \
  --gpus all \
  -p 8200:8200 \
  -v ./data:/app/data \
  -v /your/media:/media \
  knoxmedia/vauldy:latest
```

#### First Use

1. Open `http://localhost:8200` in a browser
2. Login with `admin` / `admin123`
3. Go to **Admin Console → Libraries**, create a library (movie / TV / music / photo / document)
4. **Add folders** pointing to your media directories (Docker: ensure paths are mounted)
5. Click **Scan** — files are processed by type (video: ffprobe + scrape + previews + subtitles; music: album aggregation + lyrics; photos: thumbnails + classify/faces; documents: metadata + cover + PDF preview)
6. Return to Home once scanning finishes — browse, play, or read securely

---

### Implemented Features

#### Libraries & Scanning

- Library types: **movies, TV, anime, general video, music, photos, documents** — each has dedicated browse/play/read UI
- Multi-folder paths, enable/disable, auto-scan, **real-time filesystem watch** (fsnotify)
- Full & incremental scan tasks with progress, cancel, and **scan logs**
- Detects **video / audio / image / document** by extension; ffprobe for video, EPUB/PDF parsers for documents
- **Configurable media extension maps** (`scan.file_extensions`) for video/audio/document categories
- **Episode filename parsing** (`S01E01`, `Season 1`, etc.) and **series aggregation** with season/episode detail views
- Scan tuning: `fast_ffprobe`, optional file hashing (`file_hash_on_scan`)

#### Durable Ingest & Publication

- **Durable ingest pipeline**: enqueue, claim, scoped startup locking, and crash recovery
- **Immutable processing lifecycle**: scan → poster → scrape → prepare → post-ingest, with dependency enforcement
- **Publication policy v2**: capability-driven planning, generation superseding, idempotent artifacts
- **Startup preflight & self-repair**: stale/orphaned plan dependencies recovered automatically
- **Poster pre-capture** during scan; poster retry on ingest stalls (fixes head-of-line starvation)
- **Scan coordination**: ingest progress surfaced during scans, poster capture outside the scan transaction
- **Resource scheduler**: capacity reservations, queue claims, admission explanations, aging & library fairness

#### Metadata Scraping

- Providers: **TMDB, TVDB, Douban, Bangumi, OMDb**, plus **AI LLM** fallback
- Auto-scrape on ingest and batch scrape tasks
- **Cast & crew scraping** and **person management UI** (persons, filmographies)
- Manual match/unmatch, title parsing, TMDb image search
- Local artwork storage; poster / backdrop / logo management
- TV episode-level scraping tied to series metadata

#### Secure Playback

- **Direct progressive** playback for browser-compatible MP4
- **HLS playback** with on-demand transcoding
- **In-process JIT sessions** with seek, pause, resume and stop
- **Hardware acceleration detection**: NVENC / QSV / AMF / VAAPI, configurable in system options
- Player engines: **PowerPlayer, xgplayer, Shaka Player** (auto-selected per scenario)
- **Preview thumbnails** on the progress bar (sprite + WebVTT)
- Multi-audio HLS; embedded & external subtitles as WebVTT
- **Resume progress**, watched state, playback history with filtering

#### Encrypted storage

- **Resumable AES-CTR encryption sessions** with checkpointed media encryption; staged-encryption resume

#### Subtitles & Audio

- Auto subtitle tasks on scan: embedded track extraction, sidecar files (srt/ass/ssa/vtt/sub/…)
- Optional **Whisper ASR** speech-to-text and **PGS bitmap OCR** (Tesseract)
- **LLM-powered proofreading** after ASR/OCR with inline edit dialogs
- Pre-extracted audio tracks for cheaper video-only HLS segments, multi-track switching

#### Music Module

- Scan: ID3/filename parsing with **album · artist · genre** aggregation
- Browse UI: **albums / artists / genres / tracks** tabs, grid/table views, in-library search & sort
- **Album detail**, **artist detail**, **genre** pages
- **Global music player**: bottom bar, fullscreen player, queue & play modes
- **Lyrics**: sidecar LRC/VTT; **ASR lyric tasks** when no lyrics exist
- Add tracks to playlists; play from home / continue listening

#### Photo Module

- Scan generates **thumb + medium** variants and reads EXIF capture time
- Browse UI: **timeline** (by month), grid/list layouts, keyword filter
- **Smart classify**: heuristics + optional **ONNX MobileNet** model
- **People**: InsightFace detect & cluster, rename persons, face thumbnails
- **Places**: GPS reverse geocode (China regions), batch backfill
- **Lightbox** with navigation and tag editing

#### Document Module

- Extensions: PDF, EPUB, Office (doc/docx/xls/xlsx/ppt/pptx), txt/md/html/csv/rtf, mobi/azw/azw3
- Scan extracts title, author, publisher, pages, tags; auto **cover** generation
- Browse UI: folder tree, **author/format/tag/year** facets, recent reads, grid/list
- **Reader**: PDF (pdf.js), EPUB (epub.js); Office via **LibreOffice/WPS/Office** → PDF preview
- **Read progress** (local + server), theme/font prefs, original download

#### User Features

- Home: library cards, **continue watching/listening**, **recently added** by media type
- Browse: poster/thumb/list/table views; auto-routes to **TV / music / photo / document** pages
- Favorites, **playlists** (sortable, multi-image), title keyword search
- Settings: profile, password, avatar upload, player preferences, **UI locale** (zh-CN / zh-TW / en / ja / ko)
- **Playback history** with per-type filters and progress clear

#### Admin Console

- Library CRUD & scan control; enqueue **full-library photo classify** for photo libraries
- **Task Manager**: unified task control plane with **overview counts, drill-down details, and authoritative actions** (retry/cancel/batch)
- Independent **grouped task tabs** with zero-count hiding; **task alignment display** (per-media current-generation status)
- Task types: transcode / preview / scrape / subtitle / lyrics / scan / audio / keyframe / ASR / AI / scheduled
- **Progress-driven timeouts** for long-running task types; audited mutations and idempotent batch operations
- **System options**: probe, test, and one-click install for ASR/OCR/photo classify/face/doc conversion
- Scrape config (provider toggles & priority), AI Provider config (OpenAI / DeepSeek / Tongyi / Ollama)
- User management (roles / permissions / library scope / parental controls), API credentials
- Access logs

#### Security & Access Control

- Multi-user (admin / regular), **per-library ACL**, per-folder permissions
- **Parental controls** (rating limits + PIN + time windows + daily schedules)
- JWT sessions; OAuth client credentials for external players
- Access logs; frontend permission-error prompts for 401/403

---

### API Overview

> Playback URLs accept `Authorization: Bearer` or `?access_token=` for HTML5 players.

#### Auth & User

| Endpoint                       | Auth  | Description                        |
| ------------------------------ | ----- | ---------------------------------- |
| `POST /api/v1/user/login`      | None  | User login, returns JWT            |
| `POST /api/v1/oauth/token`     | OAuth | OAuth client credentials → token   |
| `GET /api/v1/user/info`        | JWT   | Current user profile               |
| `PUT /api/v1/user/profile`     | JWT   | Profile, `ui_locale`, player prefs |
| `GET /api/v1/playback-history` | JWT   | Playback history                   |

#### Browse & Metadata

| Endpoint                                | Auth | Description                       |
| --------------------------------------- | ---- | --------------------------------- |
| `GET /api/v1/library`                   | JWT  | List media libraries              |
| `GET /api/v1/media`                     | JWT  | Media list (filter/sort/paginate) |
| `GET /api/v1/series/:id`                | JWT  | TV series detail                  |
| `GET /api/v1/library/:id/albums`        | JWT  | Music albums                      |
| `GET /api/v1/library/:id/artists`       | JWT  | Music artists                     |
| `GET /api/v1/library/:id/tracks`        | JWT  | Music tracks                      |
| `GET /api/v1/library/:id/documents`     | JWT  | Documents                         |
| `GET /api/v1/library/:id/photo/persons` | JWT  | Photo person clusters             |

#### Playback

| Endpoint                                     | Auth      | Description                        |
| -------------------------------------------- | --------- | ---------------------------------- |
| `GET /api/v1/media/:id/play`                 | JWT/Token | Playback plan (direct/HLS/JIT) |
| `GET /api/v1/media/:id/hls/`*                | Token     | HLS segments & playlists           |
| `GET /api/v1/media/:id/preview/*`            | Token     | Progress bar sprite + WebVTT       |
| `GET /api/v1/media/:id/lyrics`               | JWT       | Lyrics content                     |
| `GET /api/v1/media/:id/document/preview.pdf` | Token     | Document PDF preview               |
| `POST /api/v1/jit/session/:id/seek`          | Token     | JIT session seek                   |

#### Admin

| Endpoint                           | Auth  | Description                    |
| ---------------------------------- | ----- | ------------------------------ |
| `POST /api/v1/library`             | Admin | Create library                 |
| `POST /api/v1/library/:id/scan`    | Admin | Trigger scan                   |
| `GET /api/v1/admin/overview`       | Admin | Dashboard                      |
| `GET /api/v1/admin/system-options` | Admin | ASR/OCR/photo/doc tool options |
| `GET /api/v1/lyric/task`           | Admin | Lyric recognition tasks        |

> User management, tasks, scraping and upload endpoints require the **Admin** role.

---

### Roadmap

| Area                   | Status          | Description                                                                              |
| ---------------------- | --------------- | ---------------------------------------------------------------------------------------- |
| Core vault & playback  | ✅ Baseline     | Movies/TV/anime/music/photos/documents with browsing, playback and optional local encryption           |
| Metadata scraping      | ✅ Baseline     | TMDB/TVDB/Douban/Bangumi/OMDb/Fanart + Whisper ASR + cast/crew + person management       |
| Music module           | ✅ Baseline     | Albums/artists/genres/tracks, global player, ASR lyrics                                  |
| Photo module           | ✅ Baseline     | Timeline, AI tags, faces/places                                                          |
| Document module        | ✅ Baseline     | Multi-format ingest, PDF/EPUB/Office reading, progress sync                              |
| UI i18n                | ✅ Baseline     | Frontend zh-CN/zh-TW/en/ja/ko                                                            |
| Task manager           | ✅ Baseline     | Unified task control plane, overview/drill-down, batch ops, alignment display            |
| Ingest orchestration   | ✅ Baseline     | Durable ingest, publication policy v3, resource scheduler, scan coordination             |
| GPU acceleration       | ✅ Baseline     | NVENC/QSV/AMF/VAAPI hardware transcode detection & config                                |
| Client bitrate switch  | Planned         | Manual quality/bitrate selection in player                                               |
| Transcode cache reuse  | Planned         | Reuse prior transcode outputs                                                            |
| One-click import       | Planned         | Migrate from Plex/Emby/Jellyfin                                                          |
| Emby API compatibility | Planned         | Emby Server API for Infuse/Kodi/etc.                                                     |
| Live TV & IPTV         | Planned         | M3U sources, channel grid, EPG                                                           |
| DLNA & casting         | Planned         | DLNA server, Chromecast discovery                                                        |
| SyncPlay               | Planned         | Synchronized multi-user playback                                                         |
| Remote access | Partial | Reverse proxy sub-paths supported. Configure HTTPS on the proxy. |
| Advanced search        | Planned         | Full-text index with cast/genre/tag filters                                              |
| HDR tone mapping       | Planned         | HDR10/DV to SDR conversion                                                               |
| AI-powered features    | Planned         | Semantic search, smart rename, recommendation copy, library assistant                    |
| Backup & restore       | Planned         | Export/import settings and user data                                                     |
| Offline download       | Planned         | Mobile/PWA scheduled download of transcoded files                                        |
| LDAP / SSO             | Planned         | Enterprise directory login                                                               |
| Multi-device clients   | Planned         | Mobile/TV/PC native apps or PWA                                                          |

---

### Related Docs

| Document                                             | Purpose                                |
| ---------------------------------------------------- | -------------------------------------- |
| [FUNCTIONAL_TEST.md](./FUNCTIONAL_TEST.md)           | Manual regression checklist            |
| [v0.1.6](./.release-notes-v0.1.6.md) | Themes, sub-paths, folder permissions, uploads and reliability |
| [v0.1.5](./.release-notes-v0.1.5.md) | Deployment and publication recovery |
| [.release-notes-v0.1.4.md](./.release-notes-v0.1.4.md) | Release 0.1.4 notes (what's new)      |
| [docs/](docs/)                                       | Additional technical documentation     |

---

## 中文

### 项目简介

**Vauldy** 是面向家庭的自托管媒体库，可集中管理电影、剧集、音乐、照片和文档。媒体文件存放在自己的硬盘或挂载目录中，可按媒体库和文件夹分配访问权限。

Vauldy 以单一二进制文件（内置 Web UI）或 Docker 容器形式发布，可在家庭 NAS、旧电脑、树莓派替代品或您拥有的 VPS 上运行。

**v0.1.6 更新** · 浅色与深色主题、子路径部署、文件夹权限修复、上传与后台任务改进。[查看发布说明](./.release-notes-v0.1.6.md)


| 项目     | 说明                                            |
| ------ | --------------------------------------------- |
| 后端 | Go 1.25.4+ · Gin · SQLite |
| 前端     | React 19 · TypeScript 6 · Ant Design 6 · Vite 8 |
| 媒体引擎 | FFmpeg / FFprobe |
| 存储 | 可选本地加密，支持断点续传 |
| 任务控制   | 统一任务面 · 资源调度器 · 持久化摄入与发布编排                  |
| 默认端口   | `8200`                                        |
| 运行环境   | Windows / Linux / macOS / Docker              |
| 发布     | `build.ps1` 交叉编译 6 平台二进制（Win/Linux/macOS × amd64/arm64）· Docker Hub `knoxmedia/vauldy`（amd64/arm64） |


**默认演示账号**（首次启动自动创建，生产环境请立即修改）：


| 用户名      | 密码          | 角色   |
| -------- | ----------- | ---- |
| `admin`  | `admin123`  | 管理员  |
| `viewer` | `viewer123` | 普通用户 |


---

### 为什么选择 Vauldy？

| 理念         | 说明                                          |
| ---------- | ------------------------------------------- |
| 🔐 本地存储 | 媒体文件保存在自己的设备或挂载目录中。 |
| 🛡️ 目录权限 | 可将用户的访问范围限制在指定文件夹内。 |
| 👁️ 零遥测     | 无分析、无回传、无追踪。您的数据只属于您。                        |
| 🧱 离线播放 | 本地播放可离线使用，在线元数据服务需联网。 |
| 🔑 您掌控密钥   | JWT 认证、OAuth 凭证、库级 ACL —— 由您决定谁能访问什么。         |


---

### 功能矩阵

| 功能域      | 核心能力                                                        |
| -------- | ----------------------------------------------------------- |
| 🏦 媒体库   | 电影 · 剧集 · 动漫 · 音乐 · 图片 · 文档，多路径多库管理，各类型均有专属浏览/播放或阅读 UI     |
| 🔐 内容加密 | 支持媒体文件和派生资源的本地加密，处理可断点续传 |
| ▶️ 安全播放  | 直链 MP4 · HLS 自适应转码 · JIT 按需切片 · 音乐全局播放器 · 多播放器引擎自动切换 |
| 🔍 元数据刮削 | TMDB · TVDB · 豆瓣 · Bangumi · OMDb · AI 大模型兜底 · 演职人员刮削       |
| 🖼️ 预览图  | 进度条 sprite 缩略图 + WebVTT 时间线，扫描期海报预捕获                   |
| 📝 字幕    | 内嵌轨提取 · Sidecar 扫描 · PGS 图形 OCR · Whisper ASR · LLM 校对    |
| 🎵 多音轨   | 音轨预提取，多音轨 HLS master playlist                               |
| ⚙️ 任务管理器 | 统一任务控制面 · 概览与钻取 · 批量操作 · 任务对齐展示                    |
| 🛠️ 资源调度器 | 容量预留 · 队列声明 · 准入决策说明 · 老化与库公平                       |
| 🔄 持久化摄入 | 入队/认领/恢复 · 不可变处理生命周期 · 发布策略 v3 · 扫描协调               |
| 👥 访问控制  | 多角色账户 · 库级 ACL · 家长控制（分级+PIN+时段窗口）                           |
| 🔒 认证令牌  | JWT 会话 · OAuth 客户端凭证 · Bearer / Query Token 双模式              |
| 🛠️ 部署 | 单机或 Docker，支持反向代理子路径 |


---

### 快速开始

#### 安装与升级 v0.1.6

[下载社区版](https://github.com/knoxmedia/Vauldy/releases/tag/0.1.6)，按系统和 CPU 架构选择文件，并使用 `SHA256SUMS` 校验。六个平台版本均内嵌网页。Windows 和 Linux 的 AMD64 压缩包包含 FFmpeg 和 FFprobe。使用其他平台的独立程序时，请另行安装并在 `config.yml` 中配置路径。

Linux AMD64 解压后进入 `vauldy` 目录，执行 `./startup.sh` 加载随包提供的动态库。Windows AMD64 解压后运行 `vauldy.exe`。

升级前停止服务，备份 `config.yml`、数据目录以及单独存放的数据库和密钥。替换程序后沿用原配置启动。[查看完整发布说明](./.release-notes-v0.1.6.md)

#### 反向代理子路径

在 `config.yml` 已有的 `server` 节点中设置路径并重启服务。代理转发时请保留前缀。

```yaml
server:
  context_path: "/vauldy"
```

此时访问 `http://localhost:8200/vauldy/`，API 前缀为 `/vauldy/api/v1/`。留空或省略该设置可继续使用根路径。

#### 开发模式

```powershell
# 后端
go run ./cmd/server

# 前端（另开终端）
cd web && npm install && npm run dev    # http://localhost:5173，API 代理到 :8200
```

#### 发布构建

```powershell
# 交叉编译 6 个平台二进制（Windows/Linux/macOS × amd64/arm64），内嵌 Web UI
# 需要干净工作区。
.\build.ps1
# 工作区有未提交改动时（开发产物）：
.\build.ps1 -AllowDirty
# 产物输出到 bin/
```

#### 生产模式

```powershell
cd web && npm run build && cd ..
go build -o vauldy ./cmd/server
./vauldy
```

#### Docker

预构建镜像（**linux/amd64 + linux/arm64**）已发布到 **Docker Hub**，镜像名为 `knoxmedia/vauldy`：

```bash
docker pull knoxmedia/vauldy:latest

docker run -d \
  --name vauldy \
  -p 8200:8200 \
  -v ./data:/app/data \
  -v /your/media:/media \
  knoxmedia/vauldy:latest
```

或使用仓库自带的 `docker-compose.yml`：

```bash
docker compose up -d   # 使用 knoxmedia/vauldy:latest
```

> 镜像内置 ffmpeg/ffprobe 及容器友好默认配置；如需覆盖配置，可将自定义 config.yml 挂载到 `/app/config.yml`，并将媒体目录挂载后，在管理后台中添加对应路径为媒体库文件夹。从源码自建镜像：`docker build -t knoxmedia/vauldy:local .`

**硬件转码（NVENC）**

- **linux/amd64** 镜像内置 release 特殊编译的 ffmpeg（含 NVENC / NPP / fdk-aac），NVIDIA GPU 转码开箱即用。
- **linux/arm64** 镜像使用 Debian 自带 ffmpeg（仅软件转码）。

启用 NVENC 需在宿主机安装 [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html)，并在运行时加 `--gpus all`：

```bash
docker run -d \
  --name vauldy \
  --gpus all \
  -p 8200:8200 \
  -v ./data:/app/data \
  -v /your/media:/media \
  knoxmedia/vauldy:latest
```

#### 首次使用

1. 浏览器访问 `http://localhost:8200`
2. 使用默认账号 `admin` / `admin123` 登录
3. 进入 **管理后台 → 媒体库**，创建媒体库（电影/剧集/音乐/图片/文档）
4. 为媒体库 **添加文件夹**（指向存放文件的目录，Docker 需确保路径已挂载）
5. 点击 **扫描**，系统按文件类型自动处理
6. 扫描完成后返回首页，即可安全浏览、播放或阅读

---

### 已实现功能

v0.1.6 支持浅色与深色主题切换、按媒体库过滤上传文件、删除导入的字幕轨以及在任务管理器中查看歌词识别进度。本版还修复了目录授权用户浏览照片、音乐和剧集的问题，并改进了剧集识别、预览图生成、文档 OCR 和 SQLite 写入冲突时的重试机制。

更多功能请参见 [Implemented Features](#implemented-features)。

---

### API 概览

（参见上方 English 部分 [API Overview](#api-overview) 的端点表格。）

---

### 开发计划

（参见上方 English 部分 [Roadmap](#roadmap) 的路线图。）

---

## Links

- Website: [https://knoxmedia.github.io/](https://knoxmedia.github.io/)
- License: [LICENSE](./LICENSE)

---

[↑ English](#english) · [↑ 中文](#中文)
