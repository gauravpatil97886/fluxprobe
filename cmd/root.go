// Package cmd wires up the cobra CLI.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/gauravpatil97886/fluxprobe/internal/logging"
)

var (
	dbPath string
)

// Version is set at build time via -ldflags "-X github.com/gauravpatil97886/fluxprobe/cmd.Version=...".
var Version = "dev"

var rootCmd = &cobra.Command{
	Use:   "fluxprobe",
	Short: "FluxProbe — terminal load testing with a colorful TUI",
	Long: `FluxProbe is a terminal-native load testing tool with a colorful TUI.
It parses curl commands, runs HTTP load tests, captures DNS/TLS/TTFB phase
timings, evaluates user-defined SLOs, stores history in SQLite, and produces
a plain-English report at the end of every run.`,
	Version:       Version,
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if _, err := logging.Init(); err != nil {
			fmt.Fprintf(os.Stderr, "fluxprobe: failed to initialize logging: %v\n", err)
		}
		return nil
	},
	PersistentPostRun: func(cmd *cobra.Command, args []string) {
		logging.Close()
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		// Default behavior: open the run TUI.
		return runCmd.RunE(cmd, args)
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&dbPath, "db", "", "path to SQLite database (default ~/.fluxprobe/fluxprobe.db)")
}

// Execute runs the root command.
func Execute() error { return rootCmd.Execute() }
