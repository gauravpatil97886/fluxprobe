# FluxProbe

> Created by **Gaurav Patil**.

A terminal-native HTTP load tester with a colorful TUI. Paste a curl command, hit Tab, run a load test, watch live charts, and read a plain-English report when it finishes — including a full **cost projection** for AWS / GCP / Azure based on the observed traffic.

[![CI](https://github.com/gauravpatil97886/fluxprobe/actions/workflows/ci.yml/badge.svg)](https://github.com/gauravpatil97886/fluxprobe/actions/workflows/ci.yml)
![License](https://img.shields.io/badge/license-MIT-green)
![Go](https://img.shields.io/badge/go-1.22%2B-blue)

> _demo gif placeholder — `./docs/demo.gif`_

## Features

- **Paste-and-go**: parses real `curl` commands (`-X`, `-H`, `-d`, `-u`, `-b`, `-F`, `--compressed`, `-k`, …) and raw HTTP requests.
- **Live TUI dashboard**: ASCII charts of RPS and p99 latency, live percentile stats, anomaly detection, SLO indicator.
- **Phase timings**: DNS, TCP, TLS, TTFB, content transfer captured per request via `httptrace`.
- **Load profiles**: `constant`, stress `sweep`, `spike`, and long-running `soak`.
- **HDR histograms** for accurate p50/p95/p99/p99.9 across millions of requests.
- **Coordinated-omission correction** so a slow worker doesn't hide tail latency.
- **Plain-English report**: rule-based summary, recommendations, anomaly timeline, error breakdown, SLO verdict.
- **Cost projection**: estimate monthly/yearly cost on AWS/GCP/Azure at current and 2×/5×/10× traffic, with optimization suggestions.
- **History & compare**: SQLite-backed run history, side-by-side baseline comparison.
- **Profiles**: save and reuse named test configurations.
- **HTML export**: standalone, dark-themed HTML report including the cost section.
- **Slack-ready summary**: copy-pasteable markdown summary with cost teaser.
- **Structured logs** to `~/.fluxprobe/fluxprobe.log` (slog text handler, JSON-friendly).

## Install

### Binary releases

Download from [Releases](https://github.com/gauravpatil97886/fluxprobe/releases) — Linux / macOS / Windows, amd64 + arm64.

### Go

```bash
go install github.com/gauravpatil97886/fluxprobe@latest
```

### Docker

```bash
docker run --rm -it -v fluxprobe:/data ghcr.io/gauravpatil97886/fluxprobe:latest
```

Or with `docker-compose.yml`:

```bash
docker compose run --rm fluxprobe
```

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

# open a saved report
fluxprobe report 9b1f37a8-...

# compare two saved runs
fluxprobe compare <id-a> <id-b>

# manage profiles
fluxprobe profiles list
fluxprobe profiles delete my-api
```

## TUI keys

| Screen      | Keys                                                                  |
|-------------|-----------------------------------------------------------------------|
| Setup       | Tab parse / next, Shift+Tab prev, Ctrl+M cycle mode, Ctrl+N cycle conn, Ctrl+V toggle variance, Ctrl+S save profile, F5 / Enter start, Ctrl+H history, Ctrl+C quit |
| Dashboard   | Q quit, P stop early, H toggle charts                                  |
| Report      | S save, C cost projection, B back, H history, ↑↓ scroll, Q quit        |
| Cost        | Tab next field, ←/→ change value, R recalculate, E export HTML, Q back |
| History     | Enter open, D delete, Space select, C compare two selected, B back     |
| Compare     | B back, H history, Q quit                                              |

## Cost projection

After every test, the report shows a teaser:

```
8. Cost projection
Monthly at current load:  $596/mo
At 2× traffic:            $1,058/mo
Primary cost driver:      Data Transfer (56%)
Potential savings:        $474/mo
                          press C for full cost breakdown
```

Press **C** for the full screen: editable infra config (provider/instance/DB/LB/CDN/cache), 4-column table at 1×/2×/5×/10× traffic, an inline bar chart of cost composition, prioritized optimization suggestions with dollar values, and an HTML export (E key).

Pricing is hardcoded from public AWS / GCP / Azure pricing pages (Q1 2025 snapshot) — no external API calls.

## SLOs

Define any subset on the setup screen:

- Max p99 latency (ms)
- Max error rate (%)
- Min throughput (req/s)

Live dashboard turns red the moment any SLO is breached. Stress sweeps stop automatically at SLO breach or >5% errors so you find the capacity ceiling without wrecking the target.

## Logging

By default writes to `$XDG_STATE_HOME/fluxprobe/fluxprobe.log` (or `~/.fluxprobe/fluxprobe.log`). Override with:

- `FLUXPROBE_LOG=/path/to.log`
- `FLUXPROBE_LOG_LEVEL=debug|info|warn|error`

Storage location: `~/.fluxprobe/fluxprobe.db` (override with `FLUXPROBE_DB`).

## Architecture

```
fluxprobe/
├── cmd/                    cobra CLI commands
├── internal/
│   ├── engine/             load engine, curl parser, http timing, anomaly detection
│   ├── report/             rule-based plain-english report generator + SLO eval
│   ├── cost/               cost projection (models, hardcoded pricing, projector, optimizer)
│   ├── store/              sqlite persistence (runs + profiles)
│   ├── export/             HTML and Slack-markdown export
│   ├── logging/            slog setup
│   └── tui/                bubbletea screens (setup, dashboard, report, history, compare, cost)
└── main.go
```

## Development

```bash
go vet ./...
go build ./...
go test ./...
```

The Go module path is `github.com/gauravpatil97886/fluxprobe`. Replace it before forking if you publish under a different namespace.

## Contributing

PRs welcome. For significant changes please open an issue first to discuss the approach. Keep dependencies minimal — anything we can build with stdlib + bubbletea + lipgloss + asciigraph + hdrhistogram + sqlite + cobra/viper, we should.

## Author

Created and maintained by **Gaurav Patil**.

## License

MIT — see [LICENSE](LICENSE). © 2025 Gaurav Patil and contributors.
