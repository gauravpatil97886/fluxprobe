package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gauravpatil97886/fluxprobe/internal/store"
	"github.com/gauravpatil97886/fluxprobe/internal/tui"
)

var historyCmd = &cobra.Command{
	Use:   "history",
	Short: "Browse saved test runs",
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		app := tui.NewApp(tui.AppOpts{DB: db, StartAt: "history"})
		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		return app.Run(ctx)
	},
}

var reportCmd = &cobra.Command{
	Use:   "report <run-id>",
	Short: "Open the report for a saved run",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		app := tui.NewApp(tui.AppOpts{DB: db, StartAt: "report", ReportID: args[0]})
		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		return app.Run(ctx)
	},
}

func init() {
	rootCmd.AddCommand(historyCmd)
	rootCmd.AddCommand(reportCmd)
}
