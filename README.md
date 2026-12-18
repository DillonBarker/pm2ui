# pm2ui

A terminal UI for [PM2](https://pm2.keymetrics.io/) — manage your processes without leaving the terminal. Inspired by [k9s](https://k9scli.io/).

## Features

- **k9s-style drill-down** — the process table owns the screen; `Enter` drills into logs, `Esc` comes back, with a breadcrumb trail. `v` toggles a side-by-side split view
- **Live process table** — ID, name, namespace, mode, status, PID, CPU, memory, restarts, uptime; sortable by any column
- **Cluster-aware** — every pm2 instance is its own row keyed by ID, so actions, selection and crash alerts target the instance you picked; per-instance logs show as `name#id`
- **Streaming logs** — all services merged with per-service colors, or drill into one; survives `pm2 flush` and log rotation
- **Log search** — case-insensitive regex with highlighted matches (`/`)
- **Multi-select** — Space-select instances to filter the log stream and run bulk restart/reload/stop/delete
- **Raw view** — the full `pm2 jlist` entry as JSON, including the process environment (`y`)
- **Edit** — open a process's script in `$VISUAL`/`$EDITOR` without leaving the UI (`e`)
- **Command mode** — `:restart api`, `:scale api 4`, `:logs worker`, `:ns prod`… with Tab completion and ↑/↓ history
- **Read-only mode** — `--readonly` for looking around production safely
- **Crash alerts** — flash notifications when a service errors or its restart count climbs; crash loops are folded into one alert every 10s instead of one per poll
- **Trends** — the describe view shows CPU and memory sparklines over the last 60 polls
- **Tab-title status** — terminal window/tab title tracks the whole set (`pm2ui ●6 ✖api,worker`), so a background tab still shows what's down
- **Log tools** — pause, timestamped marks, fullscreen, save to file, history depth presets
- **Describe view** — live per-process detail (script path, versions, log paths, stats)
- **Native daemon client** — reads the process list straight from pm2's RPC socket instead of spawning `pm2 jlist` (a Node.js process) every refresh, and listens on pm2's event bus so restarts, crashes and stops show up instantly. Falls back to the CLI automatically
- **Mouse support** and a `~/.config/pm2ui/config.yaml` for tuning

## Prerequisites

- [PM2](https://pm2.keymetrics.io/) installed and accessible in your `$PATH`

## Installation

### go install

```sh
go install github.com/DillonBarker/pm2ui@latest
```

### Download a binary

Pre-built binaries for Linux, macOS, and Windows are available on the [releases page](https://github.com/DillonBarker/pm2ui/releases).

Download the archive for your platform, extract it, and place the binary somewhere in your `$PATH`:

```sh
# macOS (Apple Silicon)
curl -LO https://github.com/DillonBarker/pm2ui/releases/latest/download/pm2ui_Darwin_arm64.tar.gz
tar -xzf pm2ui_Darwin_arm64.tar.gz
mv pm2ui /usr/local/bin/

# macOS (Intel)
curl -LO https://github.com/DillonBarker/pm2ui/releases/latest/download/pm2ui_Darwin_amd64.tar.gz
tar -xzf pm2ui_Darwin_amd64.tar.gz
mv pm2ui /usr/local/bin/

# Linux (amd64)
curl -LO https://github.com/DillonBarker/pm2ui/releases/latest/download/pm2ui_Linux_amd64.tar.gz
tar -xzf pm2ui_Linux_amd64.tar.gz
mv pm2ui /usr/local/bin/
```

### Build from source

```sh
git clone https://github.com/DillonBarker/pm2ui.git
cd pm2ui
go build -o pm2ui .
```

## Usage

```sh
pm2ui                      # all processes
pm2ui -n prod              # start scoped to the "prod" namespace
pm2ui --readonly           # browse without being able to change anything
pm2ui --split              # side-by-side table + logs
pm2ui --refresh 1s         # poll pm2 every second
pm2ui --version
```

pm2ui connects to your local PM2 daemon and displays all processes in an interactive table. Press `?` inside the app for the full key reference.

## Key Bindings

### Navigation

| Key           | Action                                                        |
|---------------|---------------------------------------------------------------|
| `j` / `↓`     | Move down                                                     |
| `k` / `↑`     | Move up                                                       |
| `Enter`       | Drill into logs (cursor row, or the Space selection)          |
| `l`           | Logs (all services, or the Space selection)                   |
| `Esc`         | Back one level / clear selection / clear filter               |
| `v`           | Toggle split view (table and logs side by side)               |
| `f`           | Fullscreen logs (split view)                                  |
| `/`           | Filter — case-insensitive regex; a leading `!` inverts (`/!worker`) |

### Process Actions

| Key      | Action                                                      |
|----------|-------------------------------------------------------------|
| `i`      | Describe process (live: paths, versions, stats)             |
| `y`      | Raw pm2 entry as JSON, incl. env vars (`i`/`y` switch)      |
| `Space`  | Toggle multi-select (cursor advances, so you can sweep)     |
| `r`      | Restart (`--update-env`)                                    |
| `ctrl+r` | Graceful reload (zero-downtime in cluster mode)             |
| `u`      | Start stopped instance(s)                                   |
| `s`      | Stop (confirms)                                             |
| `d`      | Delete (confirms)                                           |
| `e`      | Edit the script in `$VISUAL` / `$EDITOR`                    |

Rows are pm2 *instances*: the two instances of a cluster app are two rows,
and `r` on one restarts only that one. With a Space-selection active,
actions apply to **all selected** instances.

### Sorting (Process Table)

| Key       | Action           |
|-----------|------------------|
| `Shift+I` | Sort by ID       |
| `Shift+N` | Sort by name     |
| `Shift+S` | Sort by status (errored first) |
| `Shift+P` | Sort by PID      |
| `Shift+C` | Sort by CPU      |
| `Shift+M` | Sort by memory   |
| `Shift+R` | Sort by restarts |
| `Shift+U` | Sort by uptime   |

Press the same key again to reverse.

### Log Viewer

These work whenever the logs are on screen (except `/` and `S`, which act
on logs only while the log panel is focused).

| Key | Action                                                   |
|-----|----------------------------------------------------------|
| `/` | Search logs — case-insensitive regex, matches highlighted|
| `m` | Insert a timestamped mark line (see what's new since)    |
| `c` | Clear panel (tailing, search and selection keep running) |
| `t` | Toggle stdout / stderr / both                            |
| `a` | Toggle autoscroll                                        |
| `w` | Toggle word wrap                                         |
| `p` | Pause/resume log tailing (buffers while paused)          |
| `T` | Toggle arrival timestamps                                |
| `S` | Save the log buffer to a file in the temp dir            |

Scrolling up (`↑`, `PgUp`, `k`, `g`) pauses tailing automatically; jump back
to the end (`G`, `End`) to resume. Logs survive `pm2 flush` and log rotation.

In merged mode, lines are interleaved in arrival order — pm2 log files don't
carry reliable timestamps, so use `T` to stamp lines as they arrive. Cluster
instances that write separate files appear as `name#id`; instances sharing a
file (`merge_logs`) appear once under the app name.

### Log History

| Key      | Action              |
|----------|---------------------|
| `0`      | Tail (live from end)|
| `1`      | Head (first 200)    |
| `2`      | Last 50 lines       |
| `3`      | Last 100 lines      |
| `4`      | Last 200 lines      |
| `5`      | Last 500 lines      |
| `6`      | Last 1000 lines     |

Opening a single service shows its last 200 lines; the merged all-services
view starts with 50 lines per service. Both are configurable
(`defaultTailLines` / `allTailLines`), and `0`–`6` override either on the fly.

### Commands (`:`)

Command mode opens from any pane. `Tab` / `→` completes commands, process
names and namespaces; `↑` / `↓` walk the history.

| Command                              | Action                                   |
|--------------------------------------|------------------------------------------|
| `:logs [name\|id]`                   | Logs for a process (or the selection)    |
| `:procs`                             | Back to the process table                |
| `:ns [name]`                         | Scope to a pm2 namespace (`:ns` clears)  |
| `:restart\|reload\|start <name\|id\|all>` | Act on a name (all its instances), an ID, or everything |
| `:stop\|delete <name\|id\|all>`       | Same, with confirmation                  |
| `:scale <name> <n>`                  | Scale a cluster app to n instances       |
| `:save`                              | Persist process list to disk             |
| `:flush`                             | Clear all log files (confirms)           |
| `:help`                              | Key reference                            |
| `:q`                                 | Quit                                     |

### General

| Key   | Action                    |
|-------|---------------------------|
| `?`   | Toggle help               |
| `:`   | Command mode              |

The focused pane has an aqua border. Mouse is supported: click to focus a
pane or select a row; wheel-up pauses tailing like keyboard scrolling.
Terminal text selection usually needs a modifier key while mouse mode is on
(Option/Shift depending on terminal) — set `mouseEnabled: false` to opt out.

## Configuration

pm2ui reads `~/.config/pm2ui/config.yaml` (or `$XDG_CONFIG_HOME/pm2ui/config.yaml`)
if present. All keys are optional:

```yaml
refreshInterval: 2s    # how often the process list polls pm2
defaultTailLines: 200  # history shown when opening single-service logs
allTailLines: 50       # initial history per service in the merged view
maxLogLines: 5000      # log buffer cap (fair-shared across services)
logBatchInterval: 50ms # how often new log lines are flushed to screen
splitRatio: 2          # width of the logs pane relative to the table (1-5)
mouseEnabled: true     # click to focus/select, wheel scroll
windowTitle: true      # summarise status in the terminal window/tab title
layout: drilldown      # or "split" for side-by-side table + logs
readOnly: false        # disable every action that changes pm2 state
rpc: true              # read from pm2's socket; false = poll `pm2 jlist`
```

Command-line flags (`--readonly`, `--split`, `-n`, `--refresh`, `--no-rpc`) override the file.

### How pm2ui talks to pm2

Reads (the process list, the pm2 version) go over the daemon's own sockets in
`$PM2_HOME` (default `~/.pm2`): `rpc.sock` for requests and `pub.sock` for
process events — the same channels the `pm2` CLI uses. If the socket can't be
reached (daemon not started yet, a different user, Windows), pm2ui falls back
to `pm2 jlist`, which also starts the daemon, and switches back once the
socket answers. The header shows which is in use (`PM2: 5.4.3 (rpc)`).
Actions (restart, stop, scale…) always run through the `pm2` CLI.

Invalid config falls back to defaults and shows a warning on start.

## License

[MIT](LICENSE)
