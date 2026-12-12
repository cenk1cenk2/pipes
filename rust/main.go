package main

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/build"
	"gitlab.kilic.dev/devops/pipes/rust/install"
	"gitlab.kilic.dev/devops/pipes/rust/lint"
	"gitlab.kilic.dev/devops/pipes/rust/login"
	"gitlab.kilic.dev/devops/pipes/rust/publish"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/rust/test"
)

var version = "latest"

func main() {
	NewPlumber(func(p *Plumber) *cli.Command {
		return &cli.Command{
			Name:        "pipe-rust",
			Version:     version,
			Description: "Pipe for fetching, checking, testing and building Rust projects with cargo on CI/CD.",
			Commands: []*cli.Command{
				{
					Name:        "install",
					Description: "Fetch the locked dependencies of the project.",
					Flags:       CombineFlags(setup.Flags, login.Flags, install.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							login.New(p),
							install.New(p),
						))
					},
				},
				{
					Name:        "lint",
					Description: "Check the formatting and run clippy on the project.",
					Flags:       CombineFlags(setup.Flags, login.Flags, lint.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							login.New(p),
							lint.New(p),
						))
					},
				},
				{
					Name:        "test",
					Description: "Run the tests of the project with cargo or nextest.",
					Flags:       CombineFlags(setup.Flags, login.Flags, test.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							login.New(p),
							test.New(p),
						))
					},
				},
				{
					Name:        "build",
					Description: "Build the binaries of the project and copy them into the output directory.",
					Flags:       CombineFlags(setup.Flags, login.Flags, build.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							login.New(p),
							build.New(p),
						))
					},
				},

				{
					Name:        "publish",
					Description: "Publish the packages of the project to a cargo registry.",
					Flags:       CombineFlags(setup.Flags, login.Flags, publish.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							login.New(p),
							publish.New(p),
						))
					},
				},

				DocsCommand(p),
			},
		}
	}).
		SetDocumentationOptions(DocumentationOptions{
			ExcludeFlags: true,
		}).
		Run()
}
