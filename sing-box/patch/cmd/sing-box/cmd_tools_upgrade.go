//go:build with_tools_upgrade

package main

import (
	"context"
	"fmt"
	"os"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/selfupgrade"
	"github.com/spf13/cobra"
)

var upgradeOptions selfupgrade.Options

var commandToolsUpgrade = &cobra.Command{
	Use:                   "upgrade [-f] [--alpha] [--beta] [-R <repo>] [--github-token <token>]",
	Short:                 "Upgrade sing-box to latest version",
	DisableFlagsInUseLine: true,
	Run:                   runToolsUpgrade,
}

func init() {
	flags := commandToolsUpgrade.Flags()
	flags.BoolVarP(&upgradeOptions.Force, "force", "f", false, "force upgrade even if version is latest")
	flags.BoolVar(&upgradeOptions.Alpha, "alpha", false, "allow upgrading to alpha (and beta/release) versions")
	flags.BoolVar(&upgradeOptions.Beta, "beta", false, "allow upgrading to beta (and release) versions")
	flags.StringVarP(&upgradeOptions.Repo, "repo", "R", selfupgrade.DefaultRepo, "GitHub repository to check releases from")
	flags.StringVar(&upgradeOptions.Token, "github-token", "", "GitHub token for API authentication (env: GITHUB_TOKEN)")

	commandTools.AddCommand(commandToolsUpgrade)
}

func runToolsUpgrade(_ *cobra.Command, _ []string) {
	opts := upgradeOptions
	if opts.CurrentVersion == "" {
		opts.CurrentVersion = C.Version
	}
	if err := selfupgrade.Run(context.Background(), opts); err != nil {
		fmt.Fprintf(os.Stderr, "upgrade error: %v\n", err)
		os.Exit(1)
	}
}
