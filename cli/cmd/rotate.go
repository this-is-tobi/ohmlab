package cmd

import (
	"github.com/this-is-tobi/ohmlab/cli/cmd/rotate"
)

func init() {
	rootCmd.AddCommand(rotate.Cmd)
}
