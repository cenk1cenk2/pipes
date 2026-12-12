package setup

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategorySetup = "Setup"
)

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category:    CategorySetup,
		Name:        "rust.cwd",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("RUST_CWD")),
		Usage:       "Working directory of the cargo package or workspace.",
		Required:    false,
		Value:       ".",
		Destination: &P.Cwd,
	},

	&cli.StringFlag{
		Category:    CategorySetup,
		Name:        "rust.cache",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("RUST_CACHE")),
		Usage:       "Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults.",
		Required:    false,
		Value:       "./.cargo-home/",
		Destination: &P.Cache,
	},

	&cli.StringFlag{
		Category:    CategorySetup,
		Name:        "rust.target-dir",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("RUST_TARGET_DIR")),
		Usage:       "Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace.",
		Required:    false,
		Value:       "",
		Destination: &P.TargetDir,
	},
}
