package login

import (
	"github.com/urfave/cli/v3"
	"gitlab.kilic.dev/devops/pipes/internal/flags"
)

//revive:disable:line-length-limit

const (
	CategoryLogin = "Login"
)

var Flags = []cli.Flag{
	flags.JSONFlag(&P.Registries, &cli.StringFlag{
		Category: CategoryLogin,
		Name:     "rust.login",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_LOGIN"),
		),
		Usage:    "Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. format(json([]struct{ token: string, registry?: string, index?: string }))",
		Required: false,
		Value:    "",
	}),
}
