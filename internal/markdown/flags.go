package markdown

import "github.com/urfave/cli/v3"

type Config struct {
	ForceColor string
	NoColor    string
}

type Options struct {
	Destination *Config
}

func NewFlags(opts Options) []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:        "markdown.force-color",
			Sources:     cli.NewValueSourceChain(cli.EnvVar("CLICOLOR_FORCE")),
			Hidden:      true,
			Destination: &opts.Destination.ForceColor,
		},
		&cli.StringFlag{
			Name:        "markdown.no-color",
			Sources:     cli.NewValueSourceChain(cli.EnvVar("NO_COLOR")),
			Hidden:      true,
			Destination: &opts.Destination.NoColor,
		},
	}
}
