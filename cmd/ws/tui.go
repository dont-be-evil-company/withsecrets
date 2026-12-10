package ws

import (
	"context"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/tui"
	"github.com/spf13/cobra"
)

var (
	tuiConfigFile string
)

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Interactive TUI for environments and secrets",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := projectFiles(tuiConfigFile)
		if err != nil {
			return err
		}
		return tui.Run(context.Background(), files)
	},
}

func init() {
	tuiCmd.Flags().StringVarP(&tuiConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	addMergeUpwardsFlag(tuiCmd)
	rootCmd.AddCommand(tuiCmd)
}
