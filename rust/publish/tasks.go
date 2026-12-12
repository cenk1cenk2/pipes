package publish

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

// cargo publishes the selected members of a workspace in the order of their
// dependencies and skips the ones whose manifest sets publish to false.
func publish(tl *TaskList) *Task {
	return tl.CreateTask("publish").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"cargo",
				"publish",
			).
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDefault).
				Set(func(_ context.Context, c *Command) error {
					if len(P.Packages) == 0 {
						c.AppendArgs("--workspace")
					}

					for _, pkg := range P.Packages {
						c.AppendArgs("--package", pkg)
					}

					if P.Registry != "" {
						c.AppendArgs("--registry", P.Registry)
					}

					if P.DryRun {
						c.AppendArgs("--dry-run")

						t.Log.Info("Checking the packages without uploading them.")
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
