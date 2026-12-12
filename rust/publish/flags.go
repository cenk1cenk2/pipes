package publish

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryPublish = "Publish"
)

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category: CategoryPublish,
		Name:     "rust.publish.registry",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_PUBLISH_REGISTRY"),
		),
		Usage:       "Name of the registry to publish to. Leave empty to publish to the registry each manifest names, or to crates.io.",
		Required:    false,
		Value:       "",
		Destination: &P.Registry,
	},

	&cli.StringSliceFlag{
		Category: CategoryPublish,
		Name:     "rust.publish.packages",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_PUBLISH_PACKAGES"),
		),
		Usage:       "Packages of the workspace to publish. Leave empty to publish every member of the workspace that allows it.",
		Required:    false,
		Value:       []string{},
		Destination: &P.Packages,
	},

	&cli.BoolFlag{
		Category: CategoryPublish,
		Name:     "rust.publish.dry-run",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_PUBLISH_DRY_RUN"),
		),
		Usage:       "Run every check of the publish without uploading anything.",
		Required:    false,
		Value:       false,
		Destination: &P.DryRun,
	},

	&cli.StringFlag{
		Category: CategoryPublish,
		Name:     "rust.publish.args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_PUBLISH_ARGS"),
		),
		Usage:       "Arguments to append to the publish command.",
		Required:    false,
		Value:       "--locked",
		Destination: &P.Args,
	},
}
