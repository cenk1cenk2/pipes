package test

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategoryTest = "Test"
)

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category: CategoryTest,
		Name:     "rust.test.runner",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_TEST_RUNNER"),
		),
		Usage:       `Test runner for the test command. nextest runs every test in a process of its own, but skips the doctests. format(enum("cargo", "nextest"))`,
		Required:    false,
		Value:       string(RunnerCargo),
		Destination: &P.Runner,
	},

	&cli.StringFlag{
		Category: CategoryTest,
		Name:     "rust.test.args",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_TEST_ARGS"),
		),
		Usage:       "Arguments to append to the test command.",
		Required:    false,
		Value:       "--workspace",
		Destination: &P.Args,
	},
}
