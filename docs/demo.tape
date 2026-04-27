# FluxProbe demo recording — VHS script.
#
# Prerequisites:
#   1. Install vhs:    go install github.com/charmbracelet/vhs@latest
#   2. Build flux:     go build -o ./fluxprobe ./
#   3. Start dummy:    go run ./examples/dummy-api  (in another terminal)
#
# Render:
#   vhs docs/demo.tape
#
# Output:
#   docs/demo.gif

Output docs/demo.gif

Set Theme "Dracula"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 20
Set Framerate 30
Set TypingSpeed 35ms
Set PlaybackSpeed 1.0

# Open the setup TUI pre-filled with the dummy slow endpoint.
Type "./fluxprobe run --url 'http://localhost:8080/slow?ms=150'"
Sleep 600ms
Enter

Sleep 2s

# Move out of the curl textarea, into the form.
Tab
Sleep 600ms

# Concurrency: 20
Tab
Type "20"
Sleep 300ms

# Duration: 15
Tab
Type "15"
Sleep 300ms

# Ramp-up: 3
Tab
Type "3"
Sleep 300ms

# Timeout: 5000 (already default — skip).
Tab
Sleep 200ms

# Max p99 (ms): 300
Tab
Type "300"
Sleep 300ms

# Max errors (%): 1 (default — skip).
Tab
Sleep 200ms

# Pause for viewers to see the form filled in.
Sleep 1500ms

# Launch.
Key F5

# Watch the live dashboard run for ~16 seconds.
Sleep 16s

# Land on the report screen — let the viewer scan it.
Sleep 4s

# Open the cost projection screen.
Type "c"
Sleep 4s

# Cycle the provider field a couple of times to show it recompute.
Right
Sleep 1s
Right
Sleep 1s
Left
Sleep 1s
Left

# Show optimisations panel.
Sleep 3s

# Back to setup, then quit.
Escape
Sleep 1s
Type "q"
Sleep 600ms
