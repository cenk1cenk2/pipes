package build

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryBuild = "Build"
)

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category: CategoryBuild,
		Name:     "rust.build.profile",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_BUILD_PROFILE"),
		),
		Usage:       "Cargo profile to build with.",
		Required:    false,
		Value:       "release",
		Destination: &P.Profile,
	},

	&cli.StringSliceFlag{
		Category: CategoryBuild,
		Name:     "rust.build.packages",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_BUILD_PACKAGES"),
		),
		Usage:       "Packages of the workspace to build. Leave empty to build the default members of the workspace.",
		Required:    false,
		Value:       []string{},
		Destination: &P.Packages,
	},

	&cli.StringSliceFlag{
		Category: CategoryBuild,
		Name:     "rust.build.binaries",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_BUILD_BINARIES"),
		),
		Usage:       "Binaries to build. Leave empty to build every binary of the selected packages.",
		Required:    false,
		Value:       []string{},
		Destination: &P.Binaries,
	},

	&cli.StringFlag{
		Category: CategoryBuild,
		Name:     "rust.build.args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_BUILD_ARGS"),
		),
		Usage:       "Arguments to append to the build command.",
		Required:    false,
		Value:       "",
		Destination: &P.Args,
	},

	&cli.StringFlag{
		Category: CategoryBuild,
		Name:     "rust.build.output",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_BUILD_OUTPUT"),
		),
		Usage:       "Directory the built binaries are copied to, relative to the working directory.",
		Required:    false,
		Value:       "dist",
		Destination: &P.Output,
	},
}
