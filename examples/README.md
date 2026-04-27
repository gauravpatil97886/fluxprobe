# Examples

A tiny self-contained dummy API you can load-test with FluxProbe in 30 seconds — no real backend required.

## Start the dummy API

```bash
go run ./examples/dummy-api
# listening on http://localhost:8080
```

Endpoints:

| Endpoint | Behavior |
|---|---|
| `GET /health` | Returns 200 immediately. Fast happy path. |
| `GET /slow?ms=200` | Sleeps `ms` milliseconds, then returns 200. Use to test latency SLOs. |
| `GET /flaky?error_rate=0.05` | Returns HTTP 500 with the given probability. Use to test error SLOs. |
| `GET /payload?kb=4` | Returns a body of about `kb` kilobytes. Use to test data-transfer cost. |
| `POST /echo` | Echoes the request body back as JSON. |

## Run FluxProbe against it

In another terminal:

```bash
# fastest possible test — pre-fill the URL
fluxprobe run --url http://localhost:8080/health

# test latency by hitting the slow endpoint
fluxprobe run --url 'http://localhost:8080/slow?ms=150'

# test error handling
fluxprobe run --url 'http://localhost:8080/flaky?error_rate=0.10'

# test data-transfer cost projection (4 KB responses)
fluxprobe run --url 'http://localhost:8080/payload?kb=4'

# pre-fill from a curl
fluxprobe run --curl "curl -X POST -H 'Content-Type: application/json' -d '{\"name\":\"flux\"}' http://localhost:8080/echo"
```

Suggested first-run settings on the TUI:

- Concurrency: `20`
- Duration: `15` seconds
- Ramp-up: `3` seconds
- Max p99 (ms): `300`
- Max errors (%): `1`

Then press **F5** to launch.

## Recording a demo

The repository ships a [VHS](https://github.com/charmbracelet/vhs) tape at [docs/demo.tape](../docs/demo.tape) that drives FluxProbe against this dummy API and renders an animated GIF. Regenerate the gif with:

```bash
go install github.com/charmbracelet/vhs@latest

# in one terminal
go run ./examples/dummy-api

# in another
vhs docs/demo.tape
# produces docs/demo.gif
```
