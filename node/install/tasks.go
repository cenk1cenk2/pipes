package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/node"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/node/setup"
)

func clean(tl *TaskList) *Task {
	return tl.CreateTask("clean").
		ShouldDisable(func(_ *Task) bool {
			return !P.Install.Cache
		}).
		Set(func(_ context.Context, t *Task) error {
			for name := range node.PackageManagers {
				if name == setup.NodeCtx.PackageManager.Exe {
					continue
				}

				cacheDir := filepath.Join(P.Install.Cwd, "."+name)

				if _, err := os.Lstat(cacheDir); err == nil {
					if err := os.RemoveAll(cacheDir); err != nil {
						return fmt.Errorf("Cannot remove the package cache: %s -> %w", cacheDir, err)
					}

					t.Log.Info(fmt.Sprintf("Removed the package cache of an unused package manager: %s", name))
				}

				if dir, ok := corepack(name); ok {
					if err := os.RemoveAll(dir); err != nil {
						return fmt.Errorf("Cannot remove the corepack versions: %s -> %w", dir, err)
					}

					t.Log.Info(fmt.Sprintf("Removed the corepack versions of an unused package manager: %s", name))
				}
			}

			return nil
		})
}

// Returns the directory corepack keeps the versions of the package manager in, which is
// only ever a real directory below an explicit COREPACK_HOME.
func corepack(name string) (string, bool) {
	home := os.Getenv("COREPACK_HOME")
	if home == "" {
		return "", false
	}

	dir := filepath.Join(home, "v1", name)

	for _, dir := range []string{filepath.Clean(home), filepath.Join(home, "v1"), dir} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return "", false
		}
	}

	return dir, true
}

func install(tl *TaskList) *Task {
	return tl.CreateTask("install").
		Set(func(_ context.Context, t *Task) error {
			packageManager := setup.NodeCtx.PackageManager

			t.CreateCommand(
				packageManager.Exe,
			).
				Set(func(_ context.Context, c *Command) error {
					if P.Install.UseLockFile {
						c.AppendArgs(packageManager.Commands.InstallWithLock...)

						t.Log.Info("Using lockfile for installation.")
					} else {
						c.AppendArgs(packageManager.Commands.Install...)

						t.Log.Info("Installing dependencies without a lockfile.")
					}

					args, err := shell.Split(P.Install.Args)
					if err != nil {
						return err
					}

					c.AppendArgs(args...)

					if P.Install.Cache {
						cacheDir := fmt.Sprintf(".%s", packageManager.Exe)
						t.Log.Info(fmt.Sprintf("Setting up cache: %s", cacheDir))

						c.AppendArgs(packageManager.Commands.Cache...)
						c.AppendArgs(cacheDir)
					}

					c.SetDir(P.Install.Cwd)

					c.AppendDirectEnvironment(os.Environ()...)

					return nil
				}).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

// pnpm keeps every version it ever fetched in its store, so the cached store only
// stays the size of the project when it drops what nothing references anymore. Corepack
// keeps every version of the package manager in the same way.
func prune(tl *TaskList) *Task {
	return tl.CreateTask("prune").
		ShouldDisable(func(_ *Task) bool {
			return !P.Install.Cache
		}).
		Set(func(_ context.Context, t *Task) error {
			exe := setup.NodeCtx.PackageManager.Exe

			if exe == "pnpm" {
				t.CreateCommand(
					"pnpm",
					"store",
					"prune",
					"--store-dir",
					".pnpm",
				).
					SetDir(P.Install.Cwd).
					AppendDirectEnvironment(os.Environ()...).
					AddSelfToTheTask()
			}

			cacheDir, ok := corepack(exe)
			if !ok {
				return nil
			}

			var version string

			t.CreateCommand(exe, "--version").
				SetDir(P.Install.Cwd).
				AppendDirectEnvironment(os.Environ()...).
				SetLogLevel(LogLevelDebug, LogLevelDebug, LogLevelDebug).
				SetIgnoreError().
				CaptureStdout(&version).
				ShouldRunAfter(func(_ context.Context, c *Command) error {
					version = strings.TrimSpace(version)
					if c.HasFailed() {
						return nil
					}

					entries, err := os.ReadDir(cacheDir)
					if err != nil {
						return nil
					}

					matched := false
					for _, entry := range entries {
						if entry.IsDir() && entry.Name() == version {
							matched = true
							break
						}
					}
					if !matched {
						return nil
					}

					var removed []string
					for _, entry := range entries {
						if !entry.IsDir() || entry.Name() == version {
							continue
						}

						if err := os.RemoveAll(filepath.Join(cacheDir, entry.Name())); err != nil {
							return err
						}

						removed = append(removed, entry.Name())
					}
					if len(removed) > 0 {
						t.Log.Info(fmt.Sprintf("Pruned corepack %s versions: %s", exe, strings.Join(removed, ", ")))
					}

					return nil
				}).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}
