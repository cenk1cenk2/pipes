package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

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

// cargo keeps every crate and git repository it ever downloaded, so the cached home only
// stays the size of the project when the ones the lockfile left behind are dropped. The
// fetch unpacks what the lockfile names and the unpacked sources are not cached, so a
// download without its sources is stale.
func prune(tl *TaskList) *Task {
	return tl.CreateTask("prune").
		ShouldDisable(func(_ *Task) bool {
			return setup.C.Env["CARGO_HOME"] == ""
		}).
		Set(func(_ context.Context, t *Task) error {
			home := setup.C.Env["CARGO_HOME"]
			removed := 0

			for _, dir := range []struct{ downloads, pattern, sources string }{
				{filepath.Join(home, "registry", "cache"), filepath.Join("*", "*.crate"), filepath.Join(home, "registry", "src")},
				{filepath.Join(home, "git", "db"), "*", filepath.Join(home, "git", "checkouts")},
			} {
				downloads, err := filepath.Glob(filepath.Join(dir.downloads, dir.pattern))
				if err != nil {
					return fmt.Errorf("Cannot list the cached downloads: %s -> %w", dir.downloads, err)
				}

				for _, download := range downloads {
					source := filepath.Join(dir.sources, strings.TrimSuffix(strings.TrimPrefix(download, dir.downloads), ".crate"))

					if _, err := os.Stat(source); err == nil {
						continue
					} else if !errors.Is(err, fs.ErrNotExist) {
						return fmt.Errorf("Cannot stat the sources of the download: %s -> %w", source, err)
					}

					if err := os.RemoveAll(download); err != nil {
						return fmt.Errorf("Cannot remove the cached download: %s -> %w", download, err)
					}

					removed++
				}
			}

			t.Log.Info(fmt.Sprintf("Pruned downloads outside the lockfile: %d in %s", removed, home))

			return nil
		})
}
