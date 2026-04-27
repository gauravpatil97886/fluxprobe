# Documentation assets

| File | Purpose |
|---|---|
| `demo.tape` | [VHS](https://github.com/charmbracelet/vhs) script that drives FluxProbe against the dummy API and produces an animated GIF. |
| `demo.gif` | The recorded demo, embedded in the main README. Regenerate with `vhs docs/demo.tape`. |

## Recording the demo

```bash
# 1. Install vhs (one-time)
go install github.com/charmbracelet/vhs@latest

# 2. Build the binary
go build -o ./fluxprobe ./

# 3. Start the dummy API in another terminal
go run ./examples/dummy-api

# 4. Render
vhs docs/demo.tape
# → produces docs/demo.gif
```

The tape opens the setup TUI pre-filled with the dummy-API slow endpoint, fills in concurrency/duration/SLO fields, runs the test for 15 seconds, lands on the report, opens the cost projection screen, cycles the provider, and quits.

If you change FluxProbe's UI layout or default key behaviour, edit `demo.tape` and re-render so the gif stays in sync with the code.
