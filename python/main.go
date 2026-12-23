package main

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/python/build"
	"gitlab.kilic.dev/devops/pipes/python/install"
	"gitlab.kilic.dev/devops/pipes/python/lint"
	"gitlab.kilic.dev/devops/pipes/python/publish"
	"gitlab.kilic.dev/devops/pipes/python/run"
	"gitlab.kilic.dev/devops/pipes/python/setup"
	"gitlab.kilic.dev/devops/pipes/python/test"
)

var version = "latest"

func main() {
	NewPlumber(func(p *Plumber) *cli.Command {
		return &cli.Command{
			Name:        "pipe-python",
			Version:     version,
			Description: "Pipe for installing, checking, building and publishing Python projects with uv on CI/CD.",
			Commands: []*cli.Command{
				{
					Name:        "install",
					Description: "Install the locked dependencies of the project.",
					Flags:       CombineFlags(setup.Flags, install.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							install.New(p),
						))
					},
				},
				{
					Name:        "lint",
					Description: "Run the lint commands inside the installed environment.",
					Flags:       CombineFlags(setup.Flags, lint.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							lint.New(p),
						))
					},
				},
				{
					Name:        "test",
					Description: "Run the test commands inside the installed environment.",
					Flags:       CombineFlags(setup.Flags, test.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							test.New(p),
						))
					},
				},
				{
					Name:        "build",
					Description: "Build the source distribution and the wheel of the project.",
					Flags:       CombineFlags(setup.Flags, build.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							build.New(p),
						))
					},
				},
				{
					Name: "publish",
					Description: "Build fresh distributions and publish them with uv. The distribution version must match the PEP 440 form of CI_COMMIT_TAG (1.2.3, v1.2.3 or package@1.2.3). " +
						"Numbered alpha, beta and rc prereleases use a, b and rc respectively, so v1.0.0-beta.1 requires 1.0.0b1. " +
						"Set UV_PUBLISH_TOKEN in the environment. Set UV_PUBLISH_INDEX for a configured index or UV_PUBLISH_URL for an upload endpoint. Otherwise uv publishes to PyPI.",
					Flags: CombineFlags(setup.Flags, publish.Flags),
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							publish.New(p),
						))
					},
				},
				{
					Name:        "run",
					Description: "Run a command inside the installed environment.",
					Flags:       setup.Flags,
					Arguments:   run.Arguments,
					Action: func(_ context.Context, _ *cli.Command) error {
						return p.RunJobs(CombineTaskLists(
							setup.New(p),
							run.New(p),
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
