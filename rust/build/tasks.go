package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/rust/target"
)

// The messages cargo writes to stdout are what tell where it put the binaries, so the
// diagnostics are rendered to stderr for the log instead.
func build(tl *TaskList) *Task {
	return tl.CreateTask("build").
		Set(func(_ context.Context, t *Task) error {
			var stdout string

			t.CreateCommand(
				"cargo",
				"build",
				"--profile",
				P.Profile,
				"--message-format=json-render-diagnostics",
			).
				SetLogLevel(LogLevelDebug, LogLevelDefault, LogLevelDefault).
				Set(func(_ context.Context, c *Command) error {
					for _, pkg := range P.Packages {
						c.AppendArgs("--package", pkg)
					}

					for _, bin := range P.Binaries {
						c.AppendArgs("--bin", bin)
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
				CaptureStdout(&stdout).
				ShouldRunAfter(func(_ context.Context, _ *Command) error {
					executables, err := executables(stdout)
					if err != nil {
						return err
					}

					if len(executables) == 0 {
						return fmt.Errorf("Can not find any binaries in the build of the project.")
					}

					C.Executables = executables

					return nil
				}).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

func selection() ([]string, error) {
	args, err := shell.Split(P.Args)
	if err != nil {
		return nil, err
	}

	return append([]string{"--profile", P.Profile}, target.Selection(args, "--profile")...), nil
}

func output(tl *TaskList) *Task {
	return tl.CreateTask("output").
		Set(func(_ context.Context, t *Task) error {
			dir := P.Output
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(setup.C.Cwd, dir)
			}

			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("Can not create the output directory: %s -> %w", dir, err)
			}

			for _, executable := range C.Executables {
				destination := filepath.Join(dir, filepath.Base(executable))

				if err := copyExecutable(executable, destination); err != nil {
					return err
				}

				t.Log.Info(fmt.Sprintf("Built binary: %s -> %s", executable, destination))
			}

			return nil
		})
}

// Only the binary targets count, since a build that also compiles the tests reports
// their harnesses as executables too.
func executables(stdout string) ([]string, error) {
	type message struct {
		Reason string `json:"reason"`
		Target struct {
			Kind []string `json:"kind"`
		} `json:"target"`
		Executable string `json:"executable"`
	}

	found := []string{}

	decoder := json.NewDecoder(strings.NewReader(stdout))

	for {
		var m message

		if err := decoder.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("Can not parse the build messages of cargo: %w", err)
		}

		if m.Reason != "compiler-artifact" || m.Executable == "" || !slices.Contains(m.Target.Kind, "bin") {
			continue
		}

		found = append(found, m.Executable)
	}

	return found, nil
}

func copyExecutable(source string, destination string) error {
	src, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("Can not open the built binary: %s -> %w", source, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("Can not create the binary in the output directory: %s -> %w", destination, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("Can not copy the built binary: %s -> %s: %w", source, destination, err)
	}

	return dst.Close()
}
