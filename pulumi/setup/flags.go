package setup

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryPulumi = "Pulumi"
)

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category:    CategoryPulumi,
		Name:        "pulumi.cwd",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("PULUMI_CWD")),
		Usage:       "Working directory for pulumi commands.",
		Required:    false,
		Value:       ".",
		Destination: &P.Cwd,
	},

	// pulumi reads this itself, so it is hidden instead of offered as a setting.
	&cli.StringFlag{
		Category:    CategoryPulumi,
		Name:        "pulumi.home",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("PULUMI_HOME")),
		Usage:       "Pulumi home that holds the plugin cache, where the outdated plugins are pruned.",
		Required:    false,
		Hidden:      true,
		Value:       "",
		Destination: &P.Home,
	},
}
