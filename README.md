<img width="1919" height="1004" alt="image" src="https://github.com/user-attachments/assets/e412cdfd-8ee7-41bc-95bc-3742c44695b7" /><div align="center">

# FluxProbe

**The HTTP load tester that fits in your terminal — and tells you what to do next.**

[![Go Version](https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/License-MIT-00FF87?style=for-the-badge)](LICENSE)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20macOS%20%7C%20Windows-FF79C6?style=for-the-badge)]()
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?style=for-the-badge&logo=docker&logoColor=white)]()
[![CI](https://img.shields.io/github/actions/workflow/status/gauravpatil97886/fluxprobe/ci.yml?style=for-the-badge&label=CI)](https://github.com/gauravpatil97886/fluxprobe/actions)

![Author](https://img.shields.io/badge/Created%20by-Gaurav%20Patil-BD93F9?style=flat-square)
![Pure Go](https://img.shields.io/badge/Build-Pure%20Go%20·%20no%20CGO-00D7FF?style=flat-square)
![TUI](https://img.shields.io/badge/UI-Bubbletea%20·%20Lipgloss-FFD700?style=flat-square)

</div>

---

<div align="center">

![FluxProbe demo](docs/demo.gif)

<sub>Demo recorded against the bundled dummy API. Regenerate with <code>vhs docs/demo.tape</code> — see <a href="docs/README.md">docs/README.md</a>.</sub>
<img width="1919" height="1004" alt="image" src="https://github.com/user-attachments/assets/8c801635-2c3b-483d-b15b-2c9a36434e7c" />

</div>

---

## What is FluxProbe?

FluxProbe is a single-binary load testing tool that runs entirely inside your terminal. You paste a `curl` command, press a key, and the tool fires real HTTP traffic at your endpoint while drawing live charts of throughput and latency. When the test ends you get a written report in plain English, a side-by-side comparison against past runs, and a full **cloud cost projection** showing what your endpoint will cost on AWS, GCP, or Azure at 1×, 2×, 5×, and 10× traffic.

Everything is local. There are no API calls. There is no service to log into. There is one binary.

---

## The problem this tool solves

Most load testers do the **first half** of the job well. They send traffic, they print numbers, and then they stop. The numbers sit there. You stare at them. You guess.

FluxProbe is built to do the **second half** too — the part where someone has to read the result and decide what to change.

| What other load testers usually leave to you | What FluxProbe does for you |
|---|---|
| Hand you a wall of percentiles | Writes a paragraph explaining why p99 is high or why p99.9 is dragging the tail |
| Print errors as a count | Classifies each failure type and explains what HTTP 502 / 503 / 504 typically means in production |
| Show only client-side latency | Records DNS, TCP, TLS, time-to-first-byte, and content transfer **per request** so you can see *where* the time goes |
| Stop when you say stop | In stress-sweep mode, finds your **capacity ceiling automatically** by ramping workers up until your SLO breaks or errors exceed 5% |
| Hide tail latency under a busy worker | Applies coordinated-omission correction so a slow request never silently disappears |
| Be performance-only | Projects monthly and yearly **cloud cost** at 1× / 2× / 5× / 10× traffic, names the dominant cost driver, and lists optimizations with dollar values |
| Forget the run when you close it | Saves every run to a local SQLite database, lets you reopen any report later, and diffs two runs side by side to catch regressions |
| Need a separate dashboard server | Draws live ASCII charts inside the terminal — no browser, no Grafana, no Prometheus to set up |
| Require a complex DSL or YAML | Accepts a real `curl` command pasted from your browser's DevTools |

In short, it tries to behave like a senior engineer sitting next to you while you load-test something, instead of like a metrics printer.

---

## Why a terminal tool?

Because that is where developers already are. A TUI starts in under a second, runs over SSH, fits inside a tmux pane, works in CI, and survives a slow VPN. A web dashboard would need a server, an auth model, ports to open, and a deploy story — all of that for what should be a five-second workflow.

FluxProbe takes the things that traditionally pushed a load tester onto the web — pretty charts, comparison views, exportable reports — and proves they are perfectly comfortable in a terminal.

---

## Highlights

- **Paste-and-go input.** Drop a real `curl` command into the textarea, press Tab, and the tool extracts the method, URL, headers, and body. Edit anything before launch.
- **Four load profiles.** Constant load, automatic stress sweep, traffic spike, and long-running soak — each implemented as a real strategy in the engine, not just different durations.
- **Live dashboard.** ASCII charts of requests-per-second and p99 latency redraw every second. A live SLO badge turns red the moment your thresholds break.
- **Phase timings.** Every request records DNS, TCP connect, TLS handshake, time-to-first-byte, and transfer. The post-test report tells you which phase to tune.
- **Plain-English report.** Rule-based — no language model, no randomness, fully reproducible. Same data in, same words out.
- **Cloud cost projection.** Editable infrastructure config; pricing data hardcoded from the public AWS / GCP / Azure pricing pages. Seven optimization rules with dollar-valued recommendations.
- **Saved history and comparison.** SQLite, no daemon. Diff any two runs to spot regressions caused by a deploy.
- **HTML and Slack export.** A standalone dark-themed HTML file with embedded SVG charts, plus a Slack-ready markdown summary including the cost teaser.
- **Mouse and keyboard.** Click badges to cycle modes, click buttons to start or save, scroll the curl pane with the wheel — or stay on the keyboard if you prefer.
- **Quality-of-life keys.** `Esc` and `Backspace` mean "go back" on every screen. `Q` and `Ctrl+C` mean "quit". No memorising.
- **Structured logging.** Slog-based, written to a file (so it doesn't fight the TUI for the terminal).
- **One binary.** Pure Go, no CGO, no external dependencies at runtime. Ships as Linux / macOS / Windows on amd64 and arm64.

---

## Installation

### Pre-built binaries
Download from the [Releases](https://github.com/gauravpatil97886/fluxprobe/releases) page.

### Go install
```bash
go install github.com/gauravpatil97886/fluxprobe@latest
```

### Docker
```bash
docker run --rm -it -v fluxprobe:/data ghcr.io/gauravpatil97886/fluxprobe:latest
```

Or with the included `docker-compose.yml`:
```bash
docker compose run --rm fluxprobe
```

### Build from source
```bash
git clone https://github.com/gauravpatil97886/fluxprobe.git
cd fluxprobe
go build -o fluxprobe ./
./fluxprobe run
```

---

## Quick start

```bash
# open the setup TUI
fluxprobe run

# pre-fill from a URL
fluxprobe run --url https://api.example.com/health

# pre-fill from a curl command
fluxprobe run --curl "curl -X POST -H 'Authorization: Bearer X' -d '{\"q\":1}' https://api.example.com/v1/q"

# load a saved profile
fluxprobe run --profile my-api

# browse history
fluxprobe history

# open a saved report by id
fluxprobe report 9b1f37a8

# compare two saved runs side by side
fluxprobe compare <id-a> <id-b>

# manage profiles
fluxprobe profiles list
fluxprobe profiles delete my-api
```

A typical first run: paste a curl, press Tab to parse it, set Concurrency to 10 and Duration to 15, set p99 SLO to 800ms, press F5.

### Try it without a real backend

The repo includes a dummy API you can load-test in 30 seconds — no real service required. See [examples/README.md](examples/README.md):

```bash
# terminal 1: start the dummy backend
go run ./examples/dummy-api

# terminal 2: load test it
fluxprobe run --url 'http://localhost:8080/slow?ms=150'
```

---

## Keyboard reference

| Screen      | Keys |
|-------------|------|
| **Setup**   | `Tab` parse / next field · `Shift+Tab` previous · `F5` or `Enter` start · `Ctrl+S` save profile · `Ctrl+M` cycle mode · `Ctrl+N` cycle connection · `Ctrl+V` toggle variance · `Ctrl+H` history · `Ctrl+C` quit |
| **Dashboard** | `Q` quit · `Esc` / `Backspace` stop and back to setup · `P` early stop · `H` toggle charts |
| **Report**  | `S` save · `C` open cost projection · `B` / `Esc` / `Backspace` back · `H` history · `↑` `↓` scroll · `Q` quit |
| **Cost**    | `Tab` next field · `←` / `→` change value · `R` recalculate · `E` export HTML · `Esc` / `Backspace` back · `Q` quit |
| **History** | `Enter` open · `D` delete · `Space` select · `C` compare two selected · `B` / `Esc` / `Backspace` back · `Q` quit |
| **Compare** | `B` / `Esc` / `Backspace` back · `H` history · `Q` quit |

Mouse: click the Mode badge to cycle modes, click the Conn badge to cycle connection mode, click `START LOAD TEST` and `SAVE PROFILE`, scroll the curl textarea with the wheel.

---

## Cost projection at a glance

After every test, the report shows a teaser like this:

```
8. Cost projection
Monthly at current load:  $596/mo
At 2x traffic:            $1,058/mo
Primary cost driver:      Data Transfer (56%)
Potential savings:        $474/mo
                          press C for full cost breakdown
```

Pressing `C` opens the dedicated cost screen: an editable infrastructure config (provider, instance tier and count, database tier and storage, load balancer type, CDN and cache toggles), a four-column projection table at 1× / 2× / 5× / 10× traffic, an inline bar chart of cost composition, prioritized optimization suggestions with dollar values, and an HTML export.

The pricing tables are hardcoded from the public AWS, GCP, and Azure pricing pages. There are no live pricing API calls. The snapshot date is documented at the top of [internal/cost/pricing.go](internal/cost/pricing.go).

---

## Service Level Objectives

You can define any subset of three SLOs on the setup screen:

- **Maximum p99 latency** in milliseconds
- **Maximum error rate** as a percentage
- **Minimum throughput** in requests per second

If any threshold is breached during the run, the live dashboard turns red and the final report verdict says `FAILED`. In **stress-sweep mode** the engine stops the test automatically as soon as any SLO breaks or the error rate climbs above five percent — so finding your endpoint's capacity ceiling is a single keypress, not a guessing game.

---

## Configuration

| Variable | Effect |
|---|---|
| `FLUXPROBE_DB` | SQLite database path (default `~/.fluxprobe/fluxprobe.db`) |
| `FLUXPROBE_LOG` | Log file path (default `$XDG_STATE_HOME/fluxprobe/fluxprobe.log` or `~/.fluxprobe/fluxprobe.log`) |
| `FLUXPROBE_LOG_LEVEL` | `debug` / `info` / `warn` / `error` (default `info`) |
| `FLUXPROBE_EXPORT_DIR` | Where the cost screen writes HTML reports (default OS temp dir) |

The persistent flag `--db` overrides `FLUXPROBE_DB`.

---

## Architecture

```
fluxprobe/
├── cmd/                    cobra CLI entry points
├── internal/
│   ├── engine/             load engine, curl parser, http timing, anomaly detection
│   ├── report/             rule-based plain-English report and SLO evaluation
│   ├── cost/               cost projection, hardcoded pricing, optimizations
│   ├── store/              SQLite persistence for runs and profiles
│   ├── export/             HTML and Slack-markdown export
│   ├── logging/            slog setup
│   └── tui/                bubbletea screens (setup, dashboard, report, cost, history, compare)
└── main.go
```

For a code-level walkthrough — concurrency model, message flow, schema, design decisions — see [SYSTEM_DESIGN.md](SYSTEM_DESIGN.md).

---

## Development

```bash
go vet ./...
go build ./...
go test ./...
```

Go 1.22 or newer is required. The module path is `github.com/gauravpatil97886/fluxprobe`. Builds are pure Go (no CGO), so cross-compilation needs no extra toolchain.

A multi-stage `Dockerfile` produces a static binary on Alpine; `docker-compose.yml` mounts a volume at `/data` so the SQLite history persists across containers.

---

## Roadmap ideas

These are intentionally listed as ideas, not promises:

- gRPC and WebSocket transports
- Distributed multi-machine workers with a coordinator
- Configurable cost-pricing overlays for self-hosted clusters
- A no-tty mode that prints a JSON report for CI gating
- Built-in scenario scripting for multi-step user journeys

PRs that match the spirit of the project are welcome.

---

## Contributing

Open an issue first for anything substantial so the design can be discussed before code is written. Keep dependencies lean — anything that can be done with the current set (stdlib, bubbletea, lipgloss, asciigraph, hdrhistogram, sqlite, cobra) should be.

---

## Author

Created and maintained by **Gaurav Patil**.

---

## License

MIT — see [LICENSE](LICENSE). © 2025 Gaurav Patil and contributors.
