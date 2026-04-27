package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gauravpatil97886/fluxprobe/internal/store"
	"github.com/gauravpatil97886/fluxprobe/internal/tui"
)

var compareCmd = &cobra.Command{
	Use:   "compare <run-id-a> <run-id-b>",
	Short: "Compare two saved runs side-by-side",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		app := tui.NewApp(tui.AppOpts{
			DB:       db,
			StartAt:  "compare",
			CompareA: args[0],
			CompareB: args[1],
		})
		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		return app.Run(ctx)
	},
}

func init() {
	rootCmd.AddCommand(compareCmd)
}
