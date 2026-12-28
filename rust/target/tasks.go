package target

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

const (
	// marker is the file in the target directory that holds its size after the build that
	// started it from scratch.
	marker = ".pipe-rust-size"

	// growth is how many times its recorded size the target directory reaches before it
	// starts over.
	growth = 1.5
)

// TODO: @cenk1cenk2 replace Reset and Clean with the garbage collection of cargo once it removes the unused units of a target directory, https://github.com/rust-lang/cargo/issues/17889, which builds on https://github.com/rust-lang/cargo/pull/17524. The cache has to carry the usage records of cargo then.

// Reset empties the target directory once it has outgrown the size of a clean build, since
// cargo has no command that removes only the dependencies a build no longer uses. A
// directory without a recorded size starts over as well.
func Reset(tl *TaskList) *Task {
	return tl.CreateTask("reset").
		ShouldDisable(func(_ *Task) bool {
			return setup.C.Env["CARGO_TARGET_DIR"] == ""
		}).
		Set(func(_ context.Context, t *Task) error {
			dir := setup.C.Env["CARGO_TARGET_DIR"]

			current, err := size(dir)
			if err != nil {
				t.Log.Warn(fmt.Sprintf("Skipping the target directory reset, since its size can not be read: %s", err))

				return nil
			}

			recorded := int64(0)
			if content, err := os.ReadFile(filepath.Join(dir, marker)); err == nil {
				recorded, _ = strconv.ParseInt(strings.TrimSpace(string(content)), 10, 64)
			}

			if float64(current) <= growth*float64(recorded) {
				return nil
			}

			t.Log.Info(fmt.Sprintf("Target directory starts over: %d bytes, %d bytes after its last clean build", current, recorded))

			t.CreateCommand("cargo", "clean").
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDefault).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				SetIgnoreError().
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

// Clean removes the units of the project itself, which a fresh checkout makes cargo compile
// again anyway. cargo cleans a single profile, so the arguments have to select what was built.
func Clean(tl *TaskList, args func() ([]string, error)) *Task {
	return tl.CreateTask("clean").
		ShouldDisable(func(_ *Task) bool {
			return setup.C.Env["CARGO_TARGET_DIR"] == ""
		}).
		Set(func(_ context.Context, t *Task) error {
			selection, err := args()
			if err != nil {
				return err
			}

			t.CreateCommand("cargo", "clean", "--workspace").
				Set(func(_ context.Context, c *Command) error {
					c.AppendArgs(selection...)

					return nil
				}).
				SetLogLevel(LogLevelDefault, LogLevelDefault, LogLevelDefault).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				SetIgnoreError().
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

// Record writes the size Reset compares against, once per clean build. It has to run after
// cargo compiled, since the size of an empty directory makes every later run start over.
func Record(tl *TaskList) *Task {
	return tl.CreateTask("record").
		ShouldDisable(func(_ *Task) bool {
			return setup.C.Env["CARGO_TARGET_DIR"] == ""
		}).
		Set(func(_ context.Context, t *Task) error {
			file := filepath.Join(setup.C.Env["CARGO_TARGET_DIR"], marker)

			if _, err := os.Stat(file); err == nil {
				return nil
			}

			current, err := size(filepath.Dir(file))
			if err == nil {
				err = os.WriteFile(file, []byte(strconv.FormatInt(current, 10)), 0o600)
			}

			if err != nil {
				t.Log.Warn(fmt.Sprintf("Can not record the size of the target directory: %s", err))
			}

			return nil
		})
}

// Selection returns the arguments of a build that select what it compiles, in the way cargo
// clean spells them. The flag of the profile differs between the commands. cargo clean
// resolves the workspace too, so without the lockfile flags it updates a stale lockfile and
// a locked build after it passes.
func Selection(args []string, profile string) []string {
	selection := []string{}

	for i, arg := range args {
		if arg == "--" {
			break
		}

		flag, value, inline := strings.Cut(arg, "=")

		switch flag {
		case "--release", "-r":
			selection = append(selection, "--release")

			continue
		case "--locked", "--offline", "--frozen":
			selection = append(selection, flag)

			continue
		case profile:
			flag = "--profile"
		case "--target", "--manifest-path":
		default:
			continue
		}

		if !inline {
			if i+1 == len(args) {
				break
			}

			value = args[i+1]
		}

		selection = append(selection, flag, value)
	}

	return selection
}

func size(dir string) (int64, error) {
	var total int64

	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		total += info.Size()

		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}

	return total, err
}
