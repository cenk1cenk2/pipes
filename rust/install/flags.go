package install

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryInstall = "Install"
)

var Flags = []cli.Flag{
	&cli.BoolFlag{
		Category: CategoryInstall,
		Name:     "rust.install.locked",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_INSTALL_LOCKED"),
		),
		Usage:       "Fail when the lockfile is out of date with the manifests. Otherwise cargo updates the lockfile while it fetches.",
		Required:    false,
		Value:       true,
		Destination: &P.Locked,
	},

	&cli.StringFlag{
		Category: CategoryInstall,
		Name:     "rust.install.args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_INSTALL_ARGS"),
		),
		Usage:       "Arguments to append to the fetch command.",
		Required:    false,
		Value:       "",
		Destination: &P.Args,
	},
}
