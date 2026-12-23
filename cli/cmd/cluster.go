package cmd

import (
	"github.com/this-is-tobi/ohmlab/cli/cmd/cluster"
)

func init() {
	rootCmd.AddCommand(cluster.Cmd)
}
