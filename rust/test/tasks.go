package test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/rust/target"
)

func test(tl *TaskList) *Task {
	return tl.CreateTask("test").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand("cargo").
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDebug).
				Set(func(_ context.Context, c *Command) error {
					switch Runner(P.Runner) {
					case RunnerCargo:
						c.AppendArgs("test")
					case RunnerNextest:
						fallthrough
					default:
						c.AppendArgs("nextest", "run")

						if P.JUnit != "" {
							config, err := junit()
							if err != nil {
								return err
							}

							c.AppendArgs("--tool-config-file", "pipe-rust:"+config)
						}
					}

					args, err := shell.Split(P.Args)
					if err != nil {
						return err
					}

					c.AppendArgs(args...)

					return nil
				}).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

// nextest has a profile of its own, so it takes the one of cargo under another name.
func selection() ([]string, error) {
	args, err := shell.Split(P.Args)
	if err != nil {
		return nil, err
	}

	if Runner(P.Runner) == RunnerCargo {
		return target.Selection(args, "--profile"), nil
	}

	return target.Selection(args, "--cargo-profile"), nil
}

// nextest reads the JUnit path only from a configuration file, so the pipe writes one
// as a tool configuration, which the nextest configuration of the project overrides.
// nextest resolves a relative path against the directory of the profile in the target
// directory, so the report is pinned absolute.
func junit() (string, error) {
	path, err := filepath.Abs(filepath.Join(setup.C.Cwd, P.JUnit))
	if err != nil {
		return "", fmt.Errorf("Cannot get absolute path of the JUnit report: %s -> %w", P.JUnit, err)
	}

	file, err := os.CreateTemp("", "pipe-rust-nextest-*.toml")
	if err != nil {
		return "", fmt.Errorf("Cannot create the nextest configuration: %w", err)
	}

	if err := file.Close(); err != nil {
		return "", fmt.Errorf("Cannot create the nextest configuration: %s -> %w", file.Name(), err)
	}

	if err := os.WriteFile(file.Name(), fmt.Appendf(nil, "[profile.default.junit]\npath = %q\n", path), 0o600); err != nil {
		return "", fmt.Errorf("Cannot write the nextest configuration: %s -> %w", file.Name(), err)
	}

	return file.Name(), nil
}
