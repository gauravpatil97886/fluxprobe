# FluxProbe — System Design

> Code-level walkthrough of the entire application. Read this before changing anything non-trivial.
> Author: **Gaurav Patil**.

---

## 1. Purpose

FluxProbe is a **single-binary, terminal-native HTTP load-testing tool**. The user pastes a `curl` command into a TUI, configures load and SLOs, runs the test, watches a live dashboard, and reads a plain-English report afterwards — including a full cloud-cost projection at 1×/2×/5×/10× traffic.

Everything runs locally. There are no external API calls. Pricing data is hardcoded from public AWS/GCP/Azure pricing pages. History is persisted to local SQLite.

---

## 2. Tech stack and why

| Library | Why this one |
|---|---|
| `cobra` (`github.com/spf13/cobra`) | Standard for Go CLI subcommands. Pairs with `viper` if/when config files are added. |
| `bubbletea` (`github.com/charmbracelet/bubbletea`) | Elm-style TUI framework. The whole app is a state machine of `tea.Model`s. Mouse and alt-screen support out of the box. |
| `lipgloss` (`github.com/charmbracelet/lipgloss`) | All styling — colors, borders, layouts. Centralised in [internal/tui/styles.go](internal/tui/styles.go). |
| `bubbles` (`github.com/charmbracelet/bubbles`) | Reusable bubbletea widgets: `textarea`, `textinput`, `viewport`, `progress`, `table`. |
| `asciigraph` (`github.com/guptarohit/asciigraph`) | Live ASCII line charts inside the TUI for RPS / p99 / cost bars. |
| `hdrhistogram-go` (`github.com/HdrHistogram/hdrhistogram-go`) | High-fidelity p50/p95/p99/p99.9 across millions of samples in O(log n) memory. Critical for honest tail latency. |
| `modernc.org/sqlite` | **Pure-Go** SQLite — no CGO, so cross-compilation and Docker stay simple. |
| `github.com/google/uuid` | UUIDs for run IDs. |
| stdlib `net/http` + `net/http/httptrace` | Custom `Transport` lets us measure DNS / TCP / TLS / TTFB / transfer phases per request. |
| stdlib `log/slog` | Structured logging to a file (since the TUI owns stdout/stderr). |

**Anti-deps**: no fasthttp, no testing-time mocks, no LLM. The report and cost narratives are deterministic rule-based generators.

---

## 3. Project layout

```
fluxprobe/
├── main.go                         tiny shim that calls cmd.Execute()
├── cmd/                            cobra commands
│   ├── root.go                     persistent flags, logger init/close
│   ├── run.go                      "fluxprobe run" → setup TUI
│   ├── history.go                  "fluxprobe history" / "fluxprobe report <id>"
│   ├── compare.go                  "fluxprobe compare <a> <b>"
│   └── profile.go                  "fluxprobe profiles list|delete"
├── internal/
│   ├── engine/                     load engine
│   │   ├── runner.go               orchestration: workers, pacer, ticker, snapshot
│   │   ├── worker.go               (folded into runner.go in this build)
│   │   ├── timing.go               TimingResult + httptrace wiring
│   │   ├── anomaly.go              spike detector (latency_spike / error_spike)
│   │   └── curl_parser.go          curl → Request, raw HTTP → Request
│   ├── report/                     report generation
│   │   ├── slo.go                  SLOCheck evaluator
│   │   └── generator.go            rule-based plain-English Summary
│   ├── cost/                       cost projection
│   │   ├── models.go               InfraConfig, TestMetrics, CostBreakdown, ProjectionResult
│   │   ├── pricing.go              hardcoded $/h tables for AWS/GCP/Azure (Q1 2025)
│   │   ├── projector.go            traffic extrapolation + cost per traffic level
│   │   ├── optimizer.go            7 deterministic optimization rules
│   │   └── format.go               $ formatting helpers
│   ├── store/                      sqlite persistence
│   │   ├── db.go                   Open, migrate, defaults, WAL+busy_timeout
│   │   └── runs.go                 SaveRun/ListRuns/GetRun/DeleteRun + Profiles + DTO
│   ├── export/                     portable formats
│   │   ├── html.go                 self-contained dark-themed HTML report w/ SVG bar
│   │   └── slack.go                Slack-flavored markdown summary
│   ├── logging/                    slog setup, file sink
│   └── tui/                        bubbletea screens
│       ├── styles.go               all lipgloss styles, color constants, ASCII logo
│       ├── app.go                  root model: state-machine across screens
│       ├── setup.go                paste + form + clickable badges + help panel
│       ├── dashboard.go            live charts + stats + anomaly log
│       ├── report.go               post-run report view (scrollable viewport)
│       ├── cost.go                 editable infra + cost table + bar + optimizations
│       ├── history.go              SQLite-backed runs table
│       └── compare.go              side-by-side run diff
├── Dockerfile                      multi-stage, alpine, non-root, /data volume
├── docker-compose.yml              host-network so the load test reaches localhost
├── .goreleaser.yml                 cross-platform release + GHCR images
├── .github/workflows/
│   ├── ci.yml                      vet + build + test on push/PR
│   └── release.yml                 GoReleaser on tag push
├── README.md
├── SYSTEM_DESIGN.md                ← you are here
└── LICENSE
```

---

## 4. Lifecycle (end-to-end)

```
┌──────────────┐  cobra args   ┌──────────────┐  StartTestMsg  ┌─────────────┐
│  fluxprobe   │──────────────▶│   tui.App    │───────────────▶│ engine.Run  │
│   binary     │               │ (state mach.)│                │  goroutine  │
└──────────────┘               └──────────────┘                └─────────────┘
                                      ▲                              │
                                      │ live snapshots               │ http
                                      │ + anomaly events             ▼
                                      │                       target service
                                      │                              │
                                      │   TestFinishedMsg            ▼
                                      ◀───────────────────────────  Result
                                      │
                                      ▼
                                ┌────────────┐  cost.Project  ┌──────────────┐
                                │  Report TUI│───────────────▶│ Cost screen  │
                                └────────────┘                └──────────────┘
                                      │                              │
                                      │ S=save                       │ E=export
                                      ▼                              ▼
                                store.SaveRun                  export.WriteHTMLReport
                                      │                              │
                                      ▼                              ▼
                                  SQLite                          /tmp/*.html
```

The user-facing flow is a finite state machine in [internal/tui/app.go](internal/tui/app.go):

```
setup ─▶ dashboard ─▶ report ─▶ cost
  ▲          │           │        │
  │          └───Esc─────┴────────┘   (Esc/Backspace returns to setup from any screen)
  │
  └── history ─▶ report (saved)
        │
        └─ compare (two selected ids)
```

---

## 5. CLI layer ([cmd/](cmd/))

`cmd.Execute()` is called from `main.go`. Cobra's `PersistentPreRunE` initialises the file-based slog logger before any command body runs, and `PersistentPostRun` closes the sink:

```go
PersistentPreRunE: func(...) error { _, err := logging.Init(); ... }
PersistentPostRun: func(...) { logging.Close() }
```

Why a file sink: the TUI owns stdout/stderr in alt-screen mode, so logs to either would be visually destroyed. Logs go to `$XDG_STATE_HOME/fluxprobe/fluxprobe.log` (override `FLUXPROBE_LOG`). Level via `FLUXPROBE_LOG_LEVEL`.

Each command opens the SQLite store, builds an `App`, and runs it:

```go
db, err := store.Open(dbPath)        // creates + migrates schema if missing
defer db.Close()
app := tui.NewApp(tui.AppOpts{DB: db, StartAt: "setup", PrefillCfg: prefill})
app.Run(ctx)                         // blocks until user quits
```

All cobra commands use `RunE` and return errors so `Execute()` reports a non-zero exit. Errors are wrapped with `fmt.Errorf("..: %w", err)` so the full chain is logged.

---

## 6. Engine ([internal/engine/](internal/engine/))

### 6.1 Curl parser ([internal/engine/curl_parser.go](internal/engine/curl_parser.go))

Hand-rolled tokenizer (`tokenize`) that supports:

- shell-style quoting (`'` and `"`),
- backslash escapes,
- `\<newline>` line continuations,
- whitespace separation.

`ParseCurl` walks the tokens and recognises `-X`, `-H`, `-d`/`--data`/`--data-raw`/`--data-binary`, `-u`, `-b`, `-F`, `-A`, `-e`, `-k`/`--insecure`, `--compressed`, plus a long list of no-arg flags it ignores (`-L`, `-s`, `-v`, …).

Auth-style flags transform the request (e.g. `-u user:pass` → `Authorization: Basic <b64>`).

`ParseRawHTTP` accepts the raw "GET /path HTTP/1.1\r\nHost: …\r\n\r\nbody" form (browser DevTools "Copy as raw"). `ParseAny` dispatches between the two.

### 6.2 HTTP timing ([internal/engine/timing.go](internal/engine/timing.go))

`TimingResult` records per-request timestamps for every phase. `NewTracedRequest` returns an `*http.Request` with a `httptrace.ClientTrace` callback bound that fills these fields as the connection progresses:

```
DNSStart ─▶ DNSDone
ConnectStart ─▶ ConnectDone
TLSHandshakeStart ─▶ TLSHandshakeDone
GotConn ─▶ WroteRequest ─▶ GotFirstResponseByte
                                     │
                                     └─▶ Done (after Body fully read)
```

`TimingResult.Phases()` returns `(dns, tcp, tls, ttfb, transfer, total)` durations, and `Latency()` returns the **coordinated-omission-corrected** total (from intended start time to done, not actual start time, so a busy worker can't hide tail latency).

### 6.3 Engine core ([internal/engine/runner.go](internal/engine/runner.go))

The `Engine` struct owns:

- one `Histogram` for total latency, plus a `map[string]*Histogram` for per-phase timings,
- atomic counters: `total`, `ok`, `failed`, `bytesIn`,
- a sliced ring of recent error labels,
- per-second time series (`rpsSeries`, `p99Series`, `errorSeries`, `concSeries`),
- a list of detected `Anomaly`s,
- two channels exposed to the TUI: `Live() <-chan LiveSnapshot`, `Anomalies() <-chan AnomalyEvent`,
- a `Done() <-chan struct{}` closed when the test ends.

Concurrency model — three groups of goroutines coordinated through atomics + channels:

1. **Worker pool** (`cfg.Concurrency × 5` capped at 200 minimum): each worker blocks on `jobs <-chan struct{}`. When it receives a token it makes one HTTP request.
2. **Pacer** (`pacer`): every 5ms it computes `need = targetWorkers - inflight` and pushes that many tokens into `jobs`. This is what implements *target concurrency* without spawning new goroutines mid-test.
3. **Coordinator** (the main loop in `Run`): a 1-second `time.Ticker` that adjusts `targetWorkers` per the load mode, takes a `snapshot`, feeds it to the `Detector`, appends to time-series, and emits a `LiveSnapshot` to the live channel.

Mode logic (`adjustWorkers`):

| Mode | Worker count over time |
|---|---|
| `constant` | linear ramp-up over `RampUp`, then steady at `Concurrency` |
| `sweep` | +10 workers every 10 s; **stops when SLO breaches or errors > 5%** — that's your capacity ceiling |
| `spike` | base for 30%, 5× spike for 20%, base for 50% |
| `soak` | flat at `Concurrency` for the duration |

Worker → `doOne`:
```go
tr := &TimingResult{IntendedStart: intended, ActualStart: time.Now()}
req := http.NewRequest(method, url, body)
req = NewTracedRequest(ctx, req, tr)
resp, err := client.Do(req)
n, _ := io.Copy(io.Discard, resp.Body)   // read fully so transfer phase is real
recordTiming(tr); recordStatus(...)
```

Errors are classified (`classifyErr`) into stable labels (`timeout`, `dns lookup failed`, `tls error`, `connection refused`, …) so the report can group them.

### 6.4 Anomaly detector ([internal/engine/anomaly.go](internal/engine/anomaly.go))

Two sliding windows:

- **p99 window**: 10 samples (10s). If current p99 > 2× the average of the prior 9, emit `latency_spike` (with cooldown to avoid flooding).
- **error window**: 5 samples. If error rate climbed > 5 percentage points across the window, emit `error_spike`.

Anomalies flow into the engine's anomaly channel and are mirrored into the dashboard's anomaly log and the final `Result.Anomalies`.

### 6.5 Variance ([Engine.buildBodyAndHeaders](internal/engine/runner.go))

When `Variance.Enabled` is true the engine, per request:

- rotates the `Authorization` header round-robin through `AuthTokens` (atomic counter `tokenIdx`),
- picks a random user id in `[UserIDMin, UserIDMax)` and either injects it as a header or substitutes `${user_id}` in the body,
- replaces top-level JSON fields named in `JSONFields` with random integers via a coarse string-level substitution (intentionally not a full JSON parse — keeps the per-request cost negligible).

This breaks server-side caches and avoids hitting per-user rate limits during stress tests.

---

## 7. Report ([internal/report/](internal/report/))

`report.Generate(*engine.Result) Summary`:

1. Calls `EvaluateSLO` to produce `[]SLOCheck` (one per defined SLO).
2. Builds an ordered list of paragraphs through if/else rules:
   - overall health (passed and clean / passed but errors / failed),
   - latency story (p99 vs p95 divergence, p99.9 outlier explanation),
   - sweep capacity ceiling narrative when `Mode == ModeSweep`,
   - anomaly summary (count + biggest event),
   - error-class explanation (HTTP 5xx vs transport),
   - connection-overhead commentary (DNS+TLS bands),
   - SLO verdict line.
3. Builds recommendations (TLS resumption, p99 outlier hunt, error capture, connection mode, soak degradation, …).

The whole module is deterministic — same input, same output. No LLM, no randomness. That's a deliberate design choice: a load tester's report has to be trustworthy and reproducible.

---

## 8. Cost projection ([internal/cost/](internal/cost/))

### 8.1 Inputs

- `TestMetrics` derived from a completed `engine.Result` via `MetricsFromResult` (avg/peak RPS, avg response size in KB, error rate, total requests).
- `InfraConfig` chosen by the user (provider, instance tier + count, DB tier + storage, LB type, CDN/cache toggles).

### 8.2 Traffic extrapolation

```
DailyRequests   = AvgRPS × 86400          (assume sustained 24/7 — worst case)
MonthlyRequests = DailyRequests × 30
DailyDataGB     = AvgResponseSizeKB / 1024 × DailyRequests / 1024
MonthlyDataGB   = DailyDataGB × 30
```

Then `scale(proj, factor)` produces 2×/5×/10× projections.

### 8.3 Per-traffic-level cost

For each scale `factor ∈ {1, 2, 5, 10}`, `computeCost`:

- **Compute** scales linearly: `count = ceil(cfg.ComputeCount × factor)`; `compute = $/h × 730h × count`.
- **Database** scales **in tiers** (not linearly): `scaleDBTier` walks a ladder of RDS instances, bumping +1 step at 3× and +2 at 10×. Storage: `GB × $0.115/GB-mo`.
- **Load balancer**: estimated LCUs from peak RPS via two heuristics (new connections/s ÷ 25, bytes/s ÷ 1 GB), pick the larger. ALB cost = `(base + LCUs × per-LCU) × 730`.
- **Data transfer**: linear with monthly GB.
- **CDN**: when enabled, 80% of traffic served from edge → origin transfer drops 80%; CDN cost = `0.80 × monthlyGB × $/GB`.
- **Cache**: when enabled, fixed monthly cost + assumed 40% reduction in DB cost (typical hit rate).

Output: `CostBreakdown { ComputeMonthly, DatabaseMonthly, …, TotalMonthly, TotalYearly, CostPerMillionReqs }`.

### 8.4 Optimizer ([internal/cost/optimizer.go](internal/cost/optimizer.go))

Seven deterministic rules, each yielding an `Optimization{Title, Description, MonthlySaving, Effort, Impact}`:

1. **Add CDN** — if data transfer > 30% of total and CDN disabled: save `transfer × 0.70`.
2. **Switch to Graviton** — if t3/m5/c5/e2 and compute cost > $200/mo: save `compute × 0.20`.
3. **Enable compression** — if avg response > 10 KB and not already compressed: save `transfer × 0.65`.
4. **Add app-layer cache** — if DB cost > compute cost and DB > $100/mo and cache disabled: save `db × 0.40`.
5. **Add load balancer** — if multiple instances without LB.
6. **Right-size** — if peak RPS < 100 and using m5/c5/n2/D-class.
7. **Reserved instances** — if cost-per-million > $10 or monthly > $1000: save `total × 0.37`.

Plus warnings for "data transfer dominates at 10×", "high error rate wastes spend", "you should already be on a savings plan".

### 8.5 Pricing source

[internal/cost/pricing.go](internal/cost/pricing.go) hardcodes hourly rates and per-GB rates. Comment at the top of the file: "Pricing sourced from public AWS/GCP/Azure pricing pages. Last updated: Q1 2025." Refreshing is a manual quarterly task — no live pricing API.

---

## 9. Persistence ([internal/store/](internal/store/))

### 9.1 SQLite setup

[internal/store/db.go](internal/store/db.go) uses `modernc.org/sqlite` (pure Go, no CGO). DSN:

```
?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)
```

`SetMaxOpenConns(1)` because SQLite is single-writer and we don't need read concurrency for this workload — keeps everything simple.

### 9.2 Schema

```sql
CREATE TABLE runs (
  id TEXT PRIMARY KEY,             -- UUID
  name TEXT, url TEXT, method TEXT, mode TEXT,
  started_at INTEGER, ended_at INTEGER, duration_sec REAL,
  concurrency INTEGER,
  total INTEGER, ok INTEGER, failed INTEGER,
  error_rate REAL, rps REAL,
  p50_ms REAL, p95_ms REAL, p99_ms REAL,
  slo_passed INTEGER,              -- 1/0
  result_json TEXT                  -- full Result encoded
);
CREATE INDEX runs_started_at_idx ON runs(started_at DESC);

CREATE TABLE profiles (
  name TEXT PRIMARY KEY,
  config_json TEXT,
  updated_at INTEGER
);
```

### 9.3 Encoding histograms

`hdrhistogram.Histogram.Export()` produces a `Snapshot` (counts + config) that is JSON-marshalable. `runs.go::resultDTO` mirrors `engine.Result` field-for-field but stores `*Snapshot` instead of `*Histogram`. On load, `hdrhistogram.Import(snap)` rebuilds the histogram with full fidelity.

This means a saved run is *bit-identical* to a fresh run when reopened — quantile queries and the report regenerator both still work.

---

## 10. Export ([internal/export/](internal/export/))

### 10.1 HTML

`WriteHTMLReport(*Result, *CostProjection) (path, error)` renders a self-contained single-file HTML using `html/template`. Output dir is `$FLUXPROBE_EXPORT_DIR` or `os.TempDir()`. Filename: `fluxprobe-YYYYMMDD-HHMMSS.html`.

The template includes:

- summary header with PASSED/FAILED badge,
- headline numbers table,
- SLO verdict table,
- anomalies table,
- recommendations bullet list,
- (when cost is provided) full cost table with 1×/2×/5×/10× columns + a tiny inline **stacked-bar SVG** showing cost composition + the optimization list with effort badges + warnings.

Styling matches the TUI's dark color palette so a screenshot of the HTML and a screenshot of the TUI feel like the same product.

### 10.2 Slack

`SlackSummary(*Result, *CostProjection) string` returns Slack-flavored markdown:

```
*FluxProbe — myapi-staging* :white_check_mark:
GET `https://api.example.com/v1/users` · mode `constant` · 30s
• 340 req/s · p99 *234ms* · errors *0.20%*

*💰 Cost Projection*
• Current load: *$596/mo*
• At 2x traffic: *$1,058/mo*
• Biggest cost: *Data Transfer* (56%)
• Quick win: Add CDN layer → save *$233/mo*
```

---

## 11. Logging ([internal/logging/](internal/logging/))

`Init()` resolves a log path (`FLUXPROBE_LOG` > `$XDG_STATE_HOME/fluxprobe/fluxprobe.log` > `~/.fluxprobe/fluxprobe.log` > tempdir), creates the dir, opens with `O_APPEND|O_CREATE`, and installs a `slog.NewTextHandler` as the default. `slog.SetDefault` so `slog.Info(...)` everywhere routes here.

The package exposes a thin API:

```go
logging.Init() (string, error)   // call once from PersistentPreRunE
logging.Close()                   // call once from PersistentPostRun
logging.L() *slog.Logger          // child-loggable handle
logging.With(args ...any) *slog.Logger
```

Engine, store, TUI commands all log lifecycle events (test starts, snapshot anomalies, save/load failures). Errors are logged with `slog.Error` and also wrapped with `fmt.Errorf("...: %w", err)` so the full chain reaches the user.

---

## 12. TUI architecture ([internal/tui/](internal/tui/))

### 12.1 Root model

[internal/tui/app.go](internal/tui/app.go)'s `App` is the single bubbletea program. It owns one model per screen and a `current screen` enum. The dispatch in `Update` routes messages to the active sub-model and **handles cross-screen transitions** via custom message types:

```go
type StartTestMsg struct{ Config engine.Config }
type TestFinishedMsg struct{ Result *engine.Result }
type OpenHistoryMsg struct{}
type OpenSetupMsg struct{}
type OpenReportMsg struct{ ID string }
type OpenCompareMsg struct{ A, B string }
type OpenCostMsg struct{ Result *engine.Result }
```

Sub-models emit these in their own `Update` via `tea.Cmd` returns. The root sees the message, swaps screens, and forwards `Init()` for the new screen.

### 12.2 Setup screen ([internal/tui/setup.go](internal/tui/setup.go))

A textarea (curl/raw HTTP) plus 14 textinputs grouped into sections A-E. Focus chain: textarea → URL → load fields → SLO fields → variance fields → profile name → wraps back to textarea.

User aids:
- Each label has an inline description ("Concurrency (parallel workers): __ e.g. 10–50 for an API").
- `fieldHints` map gives each field a sentence; the focused-field hint renders in a panel at the bottom.
- `modeHint`/`connHint` describe the currently selected mode/conn-mode in plain English.
- Mode and Conn lines are **clickable** — `MouseMsg` handler maps the click's Y to recorded `zoneModeY`, `zoneConnY`, etc. and cycles the value.
- Big visible **▶ START LOAD TEST** and **SAVE PROFILE** buttons are also click zones.

`buildConfig()` validates inputs and returns `(engine.Config, error)`. `startCmd()` emits `StartTestMsg{Config: cfg}` to the root.

### 12.3 Dashboard ([internal/tui/dashboard.go](internal/tui/dashboard.go))

`Init()` spawns the engine in a goroutine and starts three listener `tea.Cmd`s:

- `listenLive` — blocks on `engine.Live()` and emits `liveTickMsg` per snapshot. After each `liveTickMsg` it returns `listenLive` again, recursively.
- `listenAnomalies` — same pattern over `engine.Anomalies()`.
- `listenDone` — blocks on `engine.Done()` then waits up to 2s for the engine result via a package-level `doneSink chan` (used to bridge the goroutine result into the bubbletea message bus).

Layout: top progress bar + SLO badge, left panel with two ASCII charts (RPS / p99) drawn by `asciigraph`, right panel with live stats colored green/yellow/red based on SLO proximity, bottom anomaly log with the most recent 8 events.

Keys: `Q` quits the program, `Esc/Backspace` stops the test and returns to setup, `P` requests early stop, `H` hides charts.

### 12.4 Report ([internal/tui/report.go](internal/tui/report.go))

A scrollable `viewport` containing 10 sections built top-down by `body()`. Section 8 is the cost teaser — it computes `cost.Project(metrics, cost.DefaultInfra())` so even before the user opens the cost screen they see "Monthly: $X, Primary driver: Data Transfer (56%), Press C". Pressing C emits `OpenCostMsg`.

`saveCmd()` calls `db.SaveRun(ctx, name, result)` and toggles a status line.

### 12.5 Cost screen ([internal/tui/cost.go](internal/tui/cost.go))

Two halves rendered into a viewport:

- **Editable infra**: 9 fields (provider, compute tier, count, DB tier, storage, LB, CDN, cache, cache tier). Tab/Shift+Tab to focus, ←/→ to cycle through legal values, recalculates on every change.
- **Output**: traffic projection, 4-column cost table, ASCII cost-composition bar chart, optimization list with effort badges, warnings.

Keys: Tab/←/→ to edit, `R` to force recompute, `E` to call `export.WriteHTMLReport(result, &proj)`.

### 12.6 History ([internal/tui/history.go](internal/tui/history.go))

A `bubbles/table` showing the most recent 200 saved runs. Enter opens the saved report (`OpenReportMsg`). Space toggles a selection (max 2). `C` with two selected emits `OpenCompareMsg{A, B}`. `D` deletes.

### 12.7 Compare ([internal/tui/compare.go](internal/tui/compare.go))

Loads two `SavedRun`s by id, builds a row-per-metric diff (p50/p95/p99/p99.9/Mean/RPS/Error rate). Each row has a delta percentage, color-coded by regression severity. A short `diffNarrative` explains the headline change at p99.

### 12.8 Styles ([internal/tui/styles.go](internal/tui/styles.go))

Single source of truth for colors. Hex constants for cyan/green/yellow/red/magenta/dim/orange/purple. Pre-built `lipgloss.Style`s for `HeaderStyle`, `LabelStyle`, `ValueStyle`, `GoodStyle`, `WarnStyle`, `ErrorStyle`, panel borders, badges, focused-input style. Logo is a multi-line raw string + `GradientLogo()` which colors each line from a rotating palette.

---

## 13. Concurrency cheatsheet

```
goroutines per running test:
  1   coordinator   (the main Engine.Run loop)
  1   pacer         (5ms tick that fills the jobs channel)
  N×5 workers       (N = cfg.Concurrency, capped at min 200)
  1   bubbletea program loop
  3   tea.Cmd listeners (Live / Anomalies / Done)

shared state safety:
  total/ok/failed/bytesIn/targetWorkers/activeWorkers   atomic ops
  histograms / errCounts / statusCounts / recentErrs    Engine.mu Mutex
  series / anomalies                                    Engine.mu Mutex
```

`Engine.Stop()` flips a `stopFlag atomic.Bool` that the coordinator and pacer check on each tick. `close(jobsCh)` after the loop exits unblocks every worker. `wg.Wait()` joins all workers before `buildResult()` returns.

---

## 14. Performance notes

- **HDR histogram** at `(1µs, 60s, 3)` covers 6 orders of magnitude with 3 sig digits — measured per-record cost ~50ns.
- Worker pool is **pre-spawned** at start; the pacer just hands out tokens. This keeps GC pressure flat over the test.
- Response bodies are **fully read into `io.Discard`** so transfer-phase timing is real but no allocations beyond `bufio` defaults.
- The dashboard truncates time-series to the last 120 samples (2 minutes) to keep `asciigraph` cheap.
- Mouse motion is captured at "cell" granularity (`tea.WithMouseCellMotion`) to keep event volume low.

---

## 15. Configuration & environment

| Variable | Effect |
|---|---|
| `FLUXPROBE_DB` | SQLite path (default `~/.fluxprobe/fluxprobe.db`) |
| `FLUXPROBE_LOG` | Log file path |
| `FLUXPROBE_LOG_LEVEL` | `debug`/`info`/`warn`/`error` (default `info`) |
| `FLUXPROBE_EXPORT_DIR` | Where `E` saves HTML reports (default tempdir) |

Persistent flags: `--db` overrides `FLUXPROBE_DB`.

---

## 16. Extension points

If you want to add features, here's the cheap path:

| Goal | Where to add |
|---|---|
| New load mode | `engine.Mode` const + branch in `adjustWorkers` |
| New auth scheme in curl parser | a new flag case in `ParseCurl` |
| New SLO type | `engine.SLO` field, `evaluateSLO`, `report.EvaluateSLO`, optional UI field in setup |
| New optimization rule | one more block in `cost.GenerateOptimizations` |
| New cloud provider tier | extend `pricing.go` map + add to `computeRate`/`cacheRate` etc. |
| New export format | new file under `internal/export/`, plumb into report/cost screen |
| New TUI screen | new `*Model`, register in `app.go` (enum + Init/Update/View routing), add an `Open*Msg` |

---

## 17. What FluxProbe is **not**

- Not a fuzzer or chaos tool — it doesn't generate malformed requests.
- Not a real distributed load generator — single-process, single-machine.
- Not a replacement for k6 or Gatling at hyperscale; intended for a developer's terminal at a few thousand RPS where rich live UI and a useful narrative report matter.
- Not an APM — no traces or downstream observability beyond what `httptrace` exposes for the client side.

---

## 18. Build & release

`go build ./...` on Go 1.22+ produces a single static binary. `go vet ./...` and `go test ./...` pass clean.

[.goreleaser.yml](.goreleaser.yml) builds linux/darwin/windows × amd64/arm64, ships GHCR docker images for amd64+arm64, and writes a checksums.txt. Triggered by GitHub Actions ([release.yml](.github/workflows/release.yml)) on `v*` tags.

[Dockerfile](Dockerfile) is a two-stage build with a non-root user and a `/data` volume — the SQLite DB and log file live there so `docker compose run --rm fluxprobe` keeps history across restarts.

---

## 19. Glossary of one-liners

| Term | Meaning here |
|---|---|
| **Coordinated omission** | When a load tester's worker is busy, the requests it *should* have been sending get silently dropped, hiding tail latency. We correct for this by recording from `IntendedStart`. |
| **HDR histogram** | High Dynamic Range histogram — fixed-memory data structure that gives accurate quantiles across many orders of magnitude. |
| **LCU** | AWS ALB Load Balancer Capacity Unit — a billable bundle of new connections, active connections, throughput, and rule evaluations. |
| **SLO** | Service Level Objective — a numeric promise about a system's behavior (e.g. p99 ≤ 500ms). |
| **TTFB** | Time To First Byte — wall-clock from request sent to first response byte received. |

---

_Author: Gaurav Patil. Document mirrors the code in this repo. If something here disagrees with the source, the source wins — please open a PR to fix the doc._
