# Agents Dashboard

A local usage tracker for coding agents. It reads the session and telemetry files that
**Claude Code, Codex, OpenCode, Pi, omp and Freebuff** already write on your machine,
normalizes them into its own SQLite database, and serves a dashboard from that database.

One Go binary, two shapes: a native desktop window (Wails v3 webview) or — with
`-tags server` — a headless HTTP server serving the identical embedded frontend.

![Overview](docs/screenshots/overview.png)

## What it does

- **Scans your own files.** No agent instrumentation, no proxy, no API key. Point it at a home
  directory and it reads what the agents already wrote.
- **Normalizes everything.** Tokens, cost, model, project, session, outcome — one schema no
  matter which agent produced the record.
- **Resolves cost.** The harness-reported cost wins; otherwise a price catalog is used
  (models.dev / LiteLLM). Unknown models are recorded as *unavailable*, never as `$0`.
- **Stays fast.** Incremental cursors per file, batched upserts, and precomputed daily /
  hourly / session rollups.

### Views

| View | What is on it |
|---|---|
| **Overview** | Token / cost / event KPIs with period-over-period deltas, usage trend, token composition, per-harness and per-model shares, activity heatmap |
| **Realtime** | Per-minute usage velocity over a 15/30/60-minute window, active sessions with a request in the last 5 minutes |
| **Analysis** | Period comparison, model efficiency, latency by harness, outcome breakdown, per-project table |
| **Events** | Raw normalized events, configurable columns, paginated |
| **Sessions** | Session table plus a detail panel that groups a session's events, models and projects |
| **Pokémon** | A companion raised on the tokens your agents use: eggs, evolutions, Pokédex, bag, shop, and import from PokeTokenBar |
| **Settings** | Timezone / locale / theme, scan roots, price rules and the resolved pricing table, data actions |

| Realtime | Analysis |
|---|---|
| ![Realtime](docs/screenshots/realtime.png) | ![Analysis](docs/screenshots/analysis.png) |

| Events | Sessions |
|---|---|
| ![Events](docs/screenshots/events.png) | ![Sessions](docs/screenshots/sessions.png) |

![Settings](docs/screenshots/settings.png)

## Supported agents

| Harness | Read from |
|---|---|
| `claude` | `~/.claude/projects/**/*.jsonl` |
| `codex` | `~/.codex/sessions` + `~/.codex/state_5.sqlite` |
| `opencode` | `~/.local/share/opencode/opencode*.db` |
| `pi` | `~/.pi/agent/sessions` |
| `omp` | `~/.omp/stats.db` + `~/.omp/agent/sessions` |
| `freebuff` | `~/.config/manicode/projects/**/chats/*/log.jsonl` |
| `freebuff-desktop` | `~/.config/freebuff-desktop/projects/*/desktop-v2.db` |

Freebuff meters in Freebucks and reports context occupancy rather than billed tokens or
USD, so its two harnesses record the per-step context increase with no cost, shown as
*unavailable* rather than `$0`.

Additional roots can be registered per harness in **Settings → Scan roots**; they are merged
with the built-in roots and de-duplicated. A root that does not exist yet is shown as the
expected location rather than an error.

## Privacy

The parsers JSON-decode into fixed whitelist structs. Prompt text, response text and tool
payloads are **never** read into memory, and usage/session data never leaves the machine.
Outbound requests are price-catalog downloads (disable with
`AGENTS_DASHBOARD_AUTO_SYNC_PRICES=false`), desktop release checks against GitHub, and
Pokémon sprites from `raw.githubusercontent.com`, each cached after its first download. The
desktop app fetches the current sprite for its icon even if the Pokémon page is never opened;
turn that off under **Pokémon → Settings**. Update payloads are downloaded only after explicit
confirmation.

**Pokémon → Bag → Free Rare Candy** is off by default. When switched on, it reads the Claude
Code sign-in (`.credentials.json` or the macOS Keychain) to ask `api.anthropic.com` for your
limits, and asks the installed Codex CLI for its own. The token goes nowhere else and is never
stored or logged.

Pokémon progress is kept in `pokemon/state.json` in the data directory, outside the database, so
deleting all data does not touch it.

## Install & run

Requirements: **Go 1.26+**, **pnpm**, and the [`wails3`](https://v3.wails.io/) CLI on `PATH`.
Taskfile tasks can be invoked as `task <name>` or `wails3 task <name>`.

```bash
pnpm --dir frontend install

task dev             # desktop app in watch mode (vite on 127.0.0.1:9245, hot reload)
task build           # production desktop binary -> bin/Agents Dashboard[.exe]
task run             # build and launch

task build:server    # headless server binary -> bin/agents-dashboard-server
task run:server      # build and run the server
```

Release builds pass the full tag through the existing tasks:

```bash
wails3 task darwin:package VERSION=v26.10.01.001
wails3 task windows:package ARCH=amd64 INSTALL_SCOPE=user VERSION=v26.10.01.001
wails3 task linux:build ARCH=arm64 VERSION=v26.10.01.001
wails3 task build:server VERSION=v26.10.01.001
```

`VERSION` defaults to `dev`; stamping does not strip development builds.
Binding generation bootstraps the ignored `frontend/dist` directory before
loading Go packages, then Vite replaces it with the real frontend. macOS and
Windows release metadata copies live under `bin/release-metadata`; committed
templates retain their development values.

Cross-compilation uses the `GOOS` variable (dev mode is desktop-only):

```bash
task build GOOS=windows
task build GOOS=linux ARCH=arm64
```

### Desktop updates

Stamped desktop releases check GitHub at startup and once every 24 hours.
An available-update banner links to **Settings → About**; it never downloads
anything or opens a popup. **Check for updates** uses the same check-only path.
**Update and restart** asks for confirmation of the exact tag before download,
SHA-256 verification and normal application shutdown/restart. Cancel does not
download anything. Failed downloads or verification leave the old process
running; database and settings remain in their existing data directory.

Blocked installations still show the release/manual-install link. Server and
development builds do not initialize the updater or contact the release feed.
macOS builds are ad-hoc signed, not notarized; Windows builds have no Authenticode
signature. First-install Gatekeeper/SmartScreen approval may be required.
Checksums protect integrity, not independent publisher authentication: updates
trust the GitHub repository over HTTPS.

### Headless / server mode

`bin/agents-dashboard-server` serves the same frontend over HTTP — no GUI dependencies.
Default `http://localhost:8080`:

```bash
AGENTS_DASHBOARD_SERVER_HOST=0.0.0.0 AGENTS_DASHBOARD_SERVER_PORT=8080 \
  ./bin/agents-dashboard-server
```

### Docker

```bash
task build:docker
docker run --rm -e AGENTS_DASHBOARD_SERVER_HOST=0.0.0.0 -p 8080:8080 agents-dashboard:latest
```

The image is a static, distroless build. Note the `SERVER_HOST` override: the default bind
address is `localhost`, so a plain `-p 8080:8080` mapping is not reachable from the host
without it.

## Configuration

Environment variables set process defaults; anything in **Settings** is persisted in the
database and overlays them without a restart.

| Variable | Default | Meaning |
|---|---|---|
| `AGENTS_DASHBOARD_HOME` | OS user config dir + `/agents-dashboard` | Data directory (database + log) |
| `AGENTS_DASHBOARD_TZ` | system zone | IANA timezone used for day bucketing |
| `AGENTS_DASHBOARD_IDLE_INTERVAL` | `60s` | Scan interval when idle |
| `AGENTS_DASHBOARD_BURST_INTERVAL` | `10s` | Scan interval while a session is active |
| `AGENTS_DASHBOARD_CONCURRENCY` | `NumCPU/2`, clamped to 2–4 | Parallel file scans |
| `AGENTS_DASHBOARD_SERVER_HOST` | `localhost` | HTTP bind host (server build) |
| `AGENTS_DASHBOARD_SERVER_PORT` | `8080` | HTTP bind port (server build) |
| `AGENTS_DASHBOARD_AUTO_SYNC_PRICES` | `true` | Download the price catalog at startup |
| `AGENTS_DASHBOARD_SLEEP_MODE` | `off` | Sleep prevention policy: `off`, `agent`, or `always` |
| `AGENTS_DASHBOARD_SLEEP_AFTER` | `5m` | Delay before sleeping once every agent stops |
| `AGENTS_DASHBOARD_SLEEP_ACTIVE_WINDOW` | `2m` | How recently a session must have written to count as active |
| `AGENTS_DASHBOARD_PREVENT_SYSTEM_SLEEP` | `true` | Prevent idle system sleep under the selected policy |
| `AGENTS_DASHBOARD_PREVENT_DISPLAY_SLEEP` | `true` | Prevent display sleep under the selected policy |
| `AGENTS_DASHBOARD_PREVENT_LID_SLEEP` | `false` | Keep running with the lid closed where supported (Linux only) |

The database lives at `<AGENTS_DASHBOARD_HOME>/dashboard.db`, the log at
`<AGENTS_DASHBOARD_HOME>/agents-dashboard.log`. Delete both to start over — the next scan
rebuilds everything from the agent files.

### Sleep prevention and the menu bar

**Settings → Sleep prevention** and the menu bar share one policy choice and the same
supported scopes. Saved changes update both surfaces immediately:

- **Off** leaves ordinary sleep to the operating system, retaining the selected scopes.
- **While an agent is active** holds the selected assertions while an agent process is running
  **and** its session was written within the active window. On macOS, omp also counts as active
  for as long as it is running a turn, even while it waits on a long command that writes
  nothing. For other agents, raise the active window if they run such commands. After
  activity stops, it sleeps after the configured delay only when the keyboard and mouse are
  idle. Before any agent has run, it does not start a countdown.
- **Always prevent sleep** continuously holds the selected assertions while the app is running,
  even without an agent. It never starts a countdown or automatically suspends the machine.
  On macOS this prevents **idle** sleep, not an explicit **Apple → Sleep** request. The system
  scope must be selected to prevent idle system sleep; selecting no supported scopes holds
  nothing and the status says so.

The two durations apply only to agent mode and are retained when switching modes. Existing
stored enabled/disabled settings migrate once to `agent`/`off` without changing scopes or
durations. The new environment variable replaces `AGENTS_DASHBOARD_SLEEP_ENABLED`; the old
variable is no longer read.

| | Keep-awake | Display | Lid closed | Sleep now | Display now | Screensaver |
|---|---|---|---|---|---|---|
| macOS | `caffeinate -i` (idle sleep only) | `caffeinate -d` | best-effort private selector 12 (CGO builds) | `pmset sleepnow` | `pmset displaysleepnow` | `ScreenSaverEngine` |
| Windows | `SetThreadExecutionState` | `+ ES_DISPLAY_REQUIRED` | no supported API | `SetSuspendState` | `SC_MONITORPOWER` broadcast | `SC_SCREENSAVE` broadcast |
| Linux | `systemd-inhibit --what=idle:sleep` | best-effort (may be unavailable on Wayland) | `handle-lid-switch` | `systemctl suspend` | `xset dpms force off` | `xdg-screensaver activate` |

The menu bar also has three one-shot **actions** below the switches. **Sleep now** suspends
the machine immediately; when an agent is still working it asks for confirmation first, so a
stray click cannot cut a session short. **Turn off display** blanks the screen without
suspending, and **Start screensaver** switches the session to the screensaver. Its
**Session usage (today)** section and the menu-bar count report every token — input, cache
reads, cache writes and output — not just input plus output.

On macOS ordinary prevention uses only `caffeinate -i`/`-d`, bound to the dashboard PID with
`-w` so an idle child cannot retain assertions after dashboard exit. The separate **Keep running with
the lid closed** scope uses the private RootDomain selector 12 without administrator
authorization; it does not enable `pmset disablesleep` or a demand-sleep assertion. Manual
**Apple → Sleep** remains available by design, and lid prevention does not require keeping
the display awake. Windows has no supported lid API; macOS builds without CGO hide the lid
control and retain its saved choice. Linux keeps its existing lid-switch inhibitor.

The lid status separates the saved choice, an acknowledged request, and observed shared
policy. An acknowledgement alone is not proof that lid sleep remains blocked. This private
policy is shared with `powerd`, not owned by a process: another writer may overwrite it,
and changing AC power with the lid closed may sleep the Mac before reconciliation. Avoid
running another lid manager. Turning the scope off or quitting with the lid closed may
immediately allow sleep. A same-executable, unprivileged guardian resets applied requests
when its parent pipe closes, reducing but not guaranteeing crash cleanup. Startup does not
reset another writer's policy. See [the macOS lid research](docs/macos-lid-sleep-research.md)
for the source evidence and limitations.

Verification for this implementation uses injected transports, fake child processes,
controller runtime smoke, and compile/build checks. Actual lid/power transitions and
Apple-menu Sleep have not been exercised; no hardware guarantee is claimed.

**Upgrading from a version that used `pmset disablesleep`:** the machine-wide `SleepDisabled`
flag can remain enabled after that version exits. The app detects it and shows a warning:
Apple-menu Sleep remains blocked until the flag is cleared. Use **Restore system sleep** in
Settings or the menu bar for explicit recovery; that one action may require administrator
authorization. The app never enables this flag again and does not silently change the machine's
power policy on startup, mode changes, or Quit. The app's explicit **Sleep now** action also
restores a detected legacy flag before sleeping and reports failure if recovery is refused.

Ordinary assertions and acknowledged lid requests are released on Quit. If lid release fails,
the error remains visible and **Sleep now** does not proceed. The headless server has no native
menu bar; sleep control still follows the host platform's capabilities and the saved policy.

On macOS the window's close button **hides the app into the menu bar**: the window is hidden
rather than destroyed, the Dock tile and application menu disappear (the app switches to the
accessory activation policy), and the menu bar icon keeps running. **Open Dashboard** in the
menu bar restores the Dock icon and brings the window back; the app only exits through the
tray's **Quit** or Cmd+Q. On Windows and Linux closing the window keeps its usual behaviour
(quit on the last window).

### Status file

While it runs, the desktop app keeps `status.json` in the data directory for other status bars
(SketchyBar, for example): today's tokens, cost and top harnesses, the number of active sessions,
the sleep prevention mode, the Pokémon being raised and the paths of its sprite frames. It is
replaced after every scan and settings change and at least every 30 seconds, and removed on quit.
Treat an `updatedAt` older than five minutes as "not running". `sprite` is `null` when the Pokémon
icon is switched off.

To change the sleep prevention mode from a script, send `sleepMode off`, `sleepMode agent` or
`sleepMode always` to the unix socket `control.sock` in the same directory; it answers `ok` or
`error`. Only your own user can open it, and it accepts nothing else:

```bash
echo "sleepMode always" | nc -U "$HOME/Library/Application Support/agents-dashboard/control.sock"
```

## CLI scan report

```bash
go run ./cmd/scan-report            # per-harness table into a throwaway DB
go run ./cmd/scan-report -json      # machine-readable
go run ./cmd/scan-report -db ./tmp.db -home ~/.config/agents-dashboard
```

Useful to check what a harness actually exposes before trusting the dashboard: it scans into
a temporary database and prints the per-harness results.

## Architecture

```
main.go (composition root)
  └─ internal/service   Wails binding surface (JSON-only signatures)
       └─ internal/sync      scheduler + engine: scan loop, rollups, reporting
            ├─ internal/harness   per-agent adapters, file/DB parsing
            ├─ internal/pricing   cost resolution + catalog sync
            └─ internal/store     SQLite schema + every read/write path
       ├─ internal/config        env defaults + mutable runtime config
       └─ internal/update        CalVer provider + safe install capability
internal/version                 build stamp
```

Scan flow: each adapter walks its roots newest-first, prefiltering lines by a byte marker
before JSON-decoding; every file keeps a `scan_state` cursor (`mtime,size,inode,offset,
watermark,parser_version`), so an unchanged file is skipped and a bumped parser version
forces a re-read. Events are upserted on `event_key` (the larger total wins), dirty days are
collected, and the rollups are refreshed once per harness. The UI updates by push, not
polling: `data:changed` bumps a version counter that refetches the live queries.

| Path | Purpose |
|---|---|
| `main.go`, `window_{desktop,server}.go` | Composition root; build-tagged window openers |
| `cmd/scan-report/` | Standalone scan report CLI |
| `internal/harness/` | One file per agent adapter + shared JSONL/SQLite sinks |
| `internal/store/` | Schema, DSN, queries, rollups, DTOs |
| `internal/sync/` | Engine, adaptive scheduler, reporting |
| `internal/service/` | Wails bindings (dashboard, events, meta, settings, sync) |
| `internal/pricing/` | Price catalog, catalog sync, model normalization |
| `internal/pokemon/` | Companion rules, saved progress, PokeTokenBar import, sprite cache |
| `internal/limits/` | Claude Code and Codex limit readers |
| `cmd/pokemon-data/` | Regenerates the embedded species dataset (`go generate ./internal/pokemon`) |
| `internal/update/` | Wails GitHub adapter and platform-specific install preflight |
| `frontend/src/api/` | The single seam over generated bindings |
| `frontend/src/views/`, `components/`, `stores/`, `composables/` | Vue 3 + TypeScript UI |
| `build/` | Wails Taskfiles per platform, icons, Dockerfiles, packaging |

## Development

```bash
go test ./...                            # full suite (~1.3s)
go test ./internal/store -run Rollup -v  # one package
pnpm --dir frontend build                # vue-tsc + vite build (type errors fail the build)
task common:generate:bindings            # regenerate frontend/bindings after changing a Go service type
```

`frontend/bindings/**` is committed but generated — never hand-edit it. The frontend has no
test suite; `vue-tsc` is its only automated check. Go tests use the stdlib `testing` package
with temp-dir fixtures. `internal/pricing/live_test.go` is the only network test and is
skipped under `-short` unless `AGENTS_DASHBOARD_LIVE_PRICING` is set.

The application icon was generated with `gpt-image-1.5` and resized to a
512×512 transparent PNG (`build/appicon.png`, about 195 KiB). Run
`wails3 task common:generate:icons` to regenerate macOS ICNS and Windows ICO;
the browser uses a 64×64 derivative in `frontend/public/appicon.png`.

### GitHub Actions

`.github/workflows/release.yml` runs release-script fixtures, the real frontend
build, desktop/server Go checks and an isolated server smoke for PRs to `main`.
Pushes to `main`, and manual runs on `main`, then reserve a tag, build four native
desktop/server targets and publish only after every native smoke passes. Manual
runs on other branches run checks only. No PAT, signing secret, tag-triggered
workflow or committed version file is required; only reserve/publish jobs get
`contents: write` through the workflow token.

The entire main release run is serialized with `queue: max` (GitHub permits up
to 100 pending runs). Commit ancestry still controls latest promotion because
queue waiting order is not necessarily commit order. Rerunning a failed build
reuses its reserved tag and replaces only that run's temporary Actions artifact;
an already complete public release is left untouched.

After pushing a release-script fix to `main`, use the new push run or start a
new manual run on `main`. Workflow reruns keep their original checkout SHA,
so rerunning the old failed job does not pick up that fix.

Native jobs verify binary architecture, macOS signing/plist versions and Windows
VERSIONINFO. `scripts/smoke-server.mjs <binary> <version> [port]` launches the actual
server with isolated home/data, checks `/health` and the embedded frontend, and
calls `AppService.Version`/`UpdateStatus` to prove the full stamp and disabled
server updater. Go's `-trimpath` omits linker flags from `go version -m`, so build
info is used for OS/architecture and the live binding for version verification.

### Release contract

Release tags and binary versions use `vYY.MM.DD.NNN` (Vietnam date,
`Asia/Ho_Chi_Minh`; daily serial `001..999`). `dev` is not a release version.
Reruns reuse the tag reserved for their source commit; failed builds may leave gaps.

`scripts/release.mjs` uses only Node's standard library. Its commands are `reserve`,
`metadata <tag> <output-dir>`, `checksums <asset-dir>` and `publish <asset-dir>`;
run their fixture checks with `node --test scripts/release.test.mjs`.
Metadata is copied from `build/` templates rather than modifying them.

Each release contains desktop and server payloads for macOS arm64,
windows amd64 and linux amd64/arm64, plus a Windows per-user installer:
nine payloads and `SHA256SUMS`. macOS Intel builds are not published and do not
support automatic updates. Basenames are stable: `agents-dashboard-<os>-<arch>` and
`agents-dashboard-server-<os>-<arch>`, with `os` equal to `macos`, `windows` or
`linux` (macOS desktop ZIP, Windows desktop EXE, Windows server ZIP, other payloads
tar.gz). The macOS download is `agents-dashboard-macos-arm64.zip`; extract it and
copy `Agents Dashboard.app` to a writable local folder. The Windows standalone
download remains `agents-dashboard-windows-amd64.exe`; the per-user installer is
`agents-dashboard-windows-amd64-installer.exe` and installs `Agents Dashboard.exe`.
Archives contain one root: `Agents Dashboard.app`, `Agents Dashboard`, or
`agents-dashboard-server[.exe]`. The macOS bundle's inner executable remains
`agents-dashboard`.
Existing macOS installations using the former `darwin` download name need a
one-time manual installation of the newly named bundle; older updater builds
look for the old asset name.
No mobile, Docker or Linux package-manager artifacts are published.

Publication verifies the complete asset manifest and hashes in a private draft
before making it public. Existing public releases are never overwritten;
only a draft bearing the exact source-SHA ownership marker may be recreated.
Existing draft lookup uses the authenticated, paginated releases list when
GitHub's by-tag endpoint returns 404; drafts are matched by exact tag and
ambiguous matches fail without mutation. New drafts are created through REST;
the creation response supplies the release ID used for subsequent verification
and publication, so fresh draft visibility in tag/list indexes is not required.
`gh` still handles asset uploads and removal of automation-owned drafts.
Commit ancestry prevents an older or diverged build from replacing `latest`.

Desktop update payloads are selected by exact OS/architecture name, never by a
substring that could match a server or installer. A newer valid CalVer release
must supply a SHA-256 checksum before it can be offered for installation.
Missing or malformed release metadata is an error, not an up-to-date result;
GitHub's no-release 404 is the no-update case.
Replacement requires a writable installation; macOS must run from an extracted
`.app` outside a disk image or App Translocation. Linux system/package paths
(`/usr`, `/bin`, `/sbin`, `/opt`) require manual updates even when run as root.
Unix installations must share a filesystem with the OS temporary directory;
Windows uses Wails' cross-volume copy support. No privilege escalation is used.


## Notes

- Costs are estimates unless the harness reported one. Events whose model has no price carry
  a NULL cost and are excluded from totals, with a note in the UI rather than a silent zero.
- The scheduler scans continuously (idle and burst intervals); there is no daemon mode.
- macOS/Windows/Linux are all supported for both shapes; packaging targets live in `build/`.