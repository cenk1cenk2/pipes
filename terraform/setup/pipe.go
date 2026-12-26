package setup

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
)

type (
	CiVariables struct {
		ProjectId string
		ApiUrl    string
	}

	Pipe struct {
		CiVariables
		Cwd      string `validate:"omitempty,dir"`
		LogLevel string `validate:"omitempty,oneof=trace debug info warn error"`
		// PluginCacheDir is the directory as configured, which Ctx.PluginCache resolves.
		PluginCacheDir string
	}

	// Ctx is what New resolves; the values only land once the setup task list has run,
	// so the pipe holds on to the same instance the steps read back.
	Ctx struct {
		Cwd     string
		Version string
		// PluginCache is the resolved plugin cache directory, empty when none is configured.
		PluginCache string
		Env         map[string]string
	}
)

var P = &Pipe{}
var C = &Ctx{Env: map[string]string{}}

func New(p *Plumber) *TaskList {
	tl := &TaskList{}

	return tl.New(p).
		SetRuntimeDepth(3).
		ShouldRunBefore(func(_ context.Context, _ *TaskList) error {
			return p.Validate(P)
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				initialize(tl).Job(),
				version(tl).Job(),
				environment(tl).Job(),
			)
		})
}
