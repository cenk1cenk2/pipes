package test

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

func test(tl *TaskList) *Task {
	return tl.CreateTask("test").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand("cargo").
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDebug).
				Set(func(_ context.Context, c *Command) error {
					switch Runner(P.Runner) {
					case RunnerNextest:
						c.AppendArgs("nextest", "run")
					case RunnerCargo:
						fallthrough
					default:
						c.AppendArgs("test")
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
