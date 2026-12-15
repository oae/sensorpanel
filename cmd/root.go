// Package cmd implements the CLI commands for sensorpanel.
package cmd

import (
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "sensorpanel",
	Short: "Drive USB LCD sensor panels",
	Long: `sensorpanel is a CLI tool for driving USB LCD sensor panels.

These displays (often sold as AIDA64-compatible) can be used as sensor panels
to show system metrics like CPU, GPU, RAM, and network stats.

Supported:
  - AX206/QTKeJi displays (480x320, RGB565)
  - Thermalright Trofeo Vision LY displays (1920x462, JPEG over USB bulk)
  - unrecognized devices fall back to a generic profile (QTKeJi protocol, 480x320)

Before first use, run 'sensorpanel device select' to choose your display.`,
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	// Global flags can be added here
	// rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file")
}
