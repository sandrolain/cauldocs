package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	flagConfig string
	flagModel  string
	flagDebug  bool
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:          "cauldocs",
	Short:        "Agentic documentation manager powered by GitHub Copilot",
	Long:         "cauldocs (cauldron + docs) helps you maintain project documentation.",
	SilenceUsage: true,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&flagConfig, "config", "c", "", "path to .cauldocs.yaml (auto-detected by default)")
	rootCmd.PersistentFlags().StringVarP(&flagModel, "model", "m", "", "override model specified in config")
	rootCmd.PersistentFlags().BoolVarP(&flagDebug, "debug", "d", false, "enable verbose debug logging")

	rootCmd.AddCommand(mixCmd)
	rootCmd.AddCommand(auditCmd)
	rootCmd.AddCommand(viewCmd)
	rootCmd.AddCommand(configCmd)
	rootCmd.AddCommand(cleanCmd)
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(statusCmd)
}
