package registry

import (
	"slices"

	"github.com/urfave/cli/v3"
	"gitlab.kilic.dev/devops/pipes/internal/flags"
)

//revive:disable:line-length-limit

// Options is what a pipe builds the flags of its container registry login onto.
type Options struct {
	Category string
	// Alias is the pipe specific variable, read before the shared one when a pipe has one.
	Alias       string
	Destination *[]LoginEntry
}

func NewFlags(opts Options) []cli.Flag {
	envs := []string{"CONTAINER_LOGIN"}
	if opts.Alias != "" {
		envs = slices.Insert(envs, 0, opts.Alias)
	}

	return []cli.Flag{
		flags.YAMLFlag(opts.Destination, &cli.StringFlag{
			Category: opts.Category,
			Name:     "container.login",
			Sources:  cli.EnvVars(envs...),
			Usage:    "Container registries to login to. format(yaml([]struct{ uri: string, username: string, password: string }))",
			Required: false,
		}),
	}
}
