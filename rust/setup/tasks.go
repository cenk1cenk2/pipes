package setup

import (
	"context"
	"fmt"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
)

func initialize(tl *TaskList) *Task {
	return tl.CreateTask("init").
		Set(func(_ context.Context, t *Task) error {
			C.Cwd = P.Cwd

			t.Log.Debug(fmt.Sprintf("Working directory: %s", C.Cwd))

			return nil
		})
}

// rustup picks the toolchain from a rust-toolchain file above the directory it runs
// in, so the versions are asked from the project to report the toolchain it builds with.
func version(tl *TaskList) *Task {
	return tl.CreateTask("version").
		Set(func(_ context.Context, t *Task) error {
			for _, exe := range []string{"rustc", "cargo"} {
				var output string

				t.CreateCommand(exe, "--version").
					SetLogLevel(LogLevelDebug, LogLevelDebug, LogLevelDebug).
					SetDir(C.Cwd).
					CaptureOutput(&output).
					ShouldRunAfter(func(_ context.Context, c *Command) error {
						c.Log.Info(fmt.Sprintf("%s version: %s", exe, output))

						return nil
					}).
					AddSelfToTheTask()
			}

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

// cargo resolves a relative home and target directory against the directory it runs
// in, which differs between the project and the job root, so both are pinned absolute.
func env(tl *TaskList) *Task {
	return tl.CreateTask("env").
		Set(func(_ context.Context, t *Task) error {
			for _, dir := range []struct{ env, path string }{
				{"CARGO_HOME", P.Cache},
				{"CARGO_TARGET_DIR", P.TargetDir},
			} {
				if dir.path == "" {
					continue
				}

				abs, err := filepath.Abs(dir.path)
				if err != nil {
					return fmt.Errorf("Cannot get absolute path of %s: %s -> %w", dir.env, dir.path, err)
				}

				C.Env[dir.env] = abs
			}

			return nil
		})
}
