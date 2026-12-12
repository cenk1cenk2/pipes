package install

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

func fetch(tl *TaskList) *Task {
	return tl.CreateTask("fetch").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"cargo",
				"fetch",
			).
				Set(func(_ context.Context, c *Command) error {
					if P.Locked {
						c.AppendArgs("--locked")

						t.Log.Info("Fetching against a lockfile that has to be up to date.")
					} else {
						t.Log.Info("Fetching and updating the lockfile where it is out of date.")
					}

					if P.Args != "" {
						args, err := shell.Split(P.Args)
						if err != nil {
							return err
						}

						c.AppendArgs(args...)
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
