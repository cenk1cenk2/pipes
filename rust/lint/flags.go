package lint

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryLint = "Lint"
)

var Flags = []cli.Flag{
	&cli.BoolFlag{
		Category: CategoryLint,
		Name:     "rust.lint.format",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_LINT_FORMAT"),
		),
		Usage:       "Check the formatting of every package with rustfmt before running clippy.",
		Required:    false,
		Value:       true,
		Destination: &P.Format,
	},

	&cli.StringFlag{
		Category: CategoryLint,
		Name:     "rust.lint.args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_LINT_ARGS"),
		),
		Usage:       "Arguments to append to the clippy command, which select what cargo checks.",
		Required:    false,
		Value:       "--workspace --all-targets",
		Destination: &P.Args,
	},

	&cli.StringFlag{
		Category: CategoryLint,
		Name:     "rust.lint.clippy-args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_LINT_CLIPPY_ARGS"),
		),
		Usage:       "Arguments to pass to clippy itself after the separator, which set the lint levels.",
		Required:    false,
		Value:       "-D warnings",
		Destination: &P.ClippyArgs,
	},
}
