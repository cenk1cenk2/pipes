package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

					for _, executable := range executables {
						t.Log.Info(fmt.Sprintf("Built binary: %s", executable))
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

func selection() ([]string, error) {
	args, err := shell.Split(P.Args)
	if err != nil {
		return nil, err
	}

	return append([]string{"--profile", P.Profile}, target.Selection(args, "--profile")...), nil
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
