//go:build with_tools_generate

package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/sagernet/sing-box/experimental/configgen"
	"github.com/spf13/cobra"
)

var commandToolsGenerate = &cobra.Command{
	Use:   "generate <config> [<config> ...]",
	Short: "Generate sing-box configs from templates and subscriptions",
	Args:  cobra.MinimumNArgs(1),
	Run:   runToolsGenerate,
}

func init() {
	commandTools.AddCommand(commandToolsGenerate)
}

func runToolsGenerate(_ *cobra.Command, args []string) {
	errs := make([]error, len(args))
	var wg sync.WaitGroup
	for i, configPath := range args {
		wg.Go(func() {
			_, errs[i] = configgen.GenerateFile(context.Background(), configPath)
		})
	}
	wg.Wait()

	failed := false
	for i, err := range errs {
		if err != nil {
			fmt.Fprintf(os.Stderr, "generate %s: %v\n", args[i], err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}
