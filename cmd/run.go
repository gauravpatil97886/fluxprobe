package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
	"github.com/gauravpatil97886/fluxprobe/internal/tui"
)

var (
	runFlagURL     string
	runFlagCurl    string
	runFlagProfile string
)

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Open the setup TUI and start a load test",
	Long:  `Open the FluxProbe setup screen. Optionally pre-fill the request from a URL, a curl command, or a saved profile.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()

		var prefill *engine.Config
		switch {
		case runFlagProfile != "":
			cfg, err := db.LoadProfile(cmd.Context(), runFlagProfile)
			if err != nil {
				return fmt.Errorf("load profile %q: %w", runFlagProfile, err)
			}
			prefill = cfg
			logging.L().Info("loaded profile", "name", runFlagProfile)
		case runFlagCurl != "":
			req, err := engine.ParseAny(runFlagCurl)
			if err != nil {
				return fmt.Errorf("parse curl: %w", err)
			}
			prefill = &engine.Config{Request: req}
		case runFlagURL != "":
			prefill = &engine.Config{
				Request: &engine.Request{
					Method:  "GET",
					URL:     runFlagURL,
					Headers: map[string]string{},
				},
			}
		}

		app := tui.NewApp(tui.AppOpts{DB: db, StartAt: "setup", PrefillCfg: prefill})
		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		return app.Run(ctx)
	},
}

func init() {
	runCmd.Flags().StringVar(&runFlagURL, "url", "", "pre-fill URL")
	runCmd.Flags().StringVar(&runFlagCurl, "curl", "", "pre-fill from a curl command")
	runCmd.Flags().StringVar(&runFlagProfile, "profile", "", "load a saved profile")
	rootCmd.AddCommand(runCmd)
}
