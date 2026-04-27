package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

var profilesCmd = &cobra.Command{
	Use:   "profiles",
	Short: "Manage saved test profiles",
}

var profilesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List saved profiles",
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		names, err := db.ListProfiles(context.Background())
		if err != nil {
			return fmt.Errorf("list profiles: %w", err)
		}
		if len(names) == 0 {
			fmt.Println("(no profiles saved)")
			return nil
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	},
}

var profilesDeleteCmd = &cobra.Command{
	Use:   "delete <name>",
	Short: "Delete a saved profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := store.Open(dbPath)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		if err := db.DeleteProfile(context.Background(), args[0]); err != nil {
			return fmt.Errorf("delete profile: %w", err)
		}
		fmt.Println("deleted:", args[0])
		return nil
	},
}

func init() {
	profilesCmd.AddCommand(profilesListCmd)
	profilesCmd.AddCommand(profilesDeleteCmd)
	rootCmd.AddCommand(profilesCmd)
}
