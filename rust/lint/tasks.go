package lint

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

func format(tl *TaskList) *Task {
	return tl.CreateTask("format").
		ShouldDisable(func(_ *Task) bool {
			return !P.Format
		}).
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"cargo",
				"fmt",
				"--all",
				"--check",
			).
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDebug).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

func clippy(tl *TaskList) *Task {
	return tl.CreateTask("clippy").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"cargo",
				"clippy",
			).
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDebug).
				Set(func(_ context.Context, c *Command) error {
					args, err := shell.Split(P.Args)
					if err != nil {
						return err
					}

					c.AppendArgs(args...)

					lints, err := shell.Split(P.ClippyArgs)
					if err != nil {
						return err
					}

					if len(lints) > 0 {
						c.AppendArgs("--")
						c.AppendArgs(lints...)
					}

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
