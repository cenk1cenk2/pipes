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
		Usage:       `Test runner for the test command. nextest runs every test in a process of its own and writes the JUnit report, but skips the doctests, which only the cargo runner runs. format(enum("cargo", "nextest"))`,
		Required:    false,
		Value:       string(RunnerNextest),
		Destination: &P.Runner,
	},

	&cli.StringFlag{
		Category: CategoryTest,
		Name:     "rust.test.junit",
		Sources: cli.NewValueSourceChain(
			cli.EnvVar("RUST_TEST_JUNIT"),
		),
		Usage:       "JUnit report the nextest runner writes, relative to the working directory. A JUnit path in the nextest configuration of the project takes precedence. Leave empty to skip the JUnit report.",
		Required:    false,
		Value:       "junit.xml",
		Destination: &P.JUnit,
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
