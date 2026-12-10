package ws

import (
	"context"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/gui"
	"github.com/spf13/cobra"
)

var (
	guiConfigFile string
	guiNoBrowser  bool
)

var guiCmd = &cobra.Command{
	Use:   "gui",
	Short: "Web GUI for managing environments and secrets",
	Long: `Launch a local web GUI for creating, reading, updating, and deleting secrets.

The server listens on 127.0.0.1 only (default port 11911) and opens your default browser.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := projectFiles(guiConfigFile)
		if err != nil {
			return err
		}
		return gui.Run(context.Background(), gui.Options{
			Files:     files,
			NoBrowser: guiNoBrowser,
		})
	},
}

func init() {
	guiCmd.Flags().StringVarP(&guiConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	guiCmd.Flags().BoolVar(&guiNoBrowser, "no-browser", false, "Do not open the default browser")
	addMergeUpwardsFlag(guiCmd)
	rootCmd.AddCommand(guiCmd)
}
