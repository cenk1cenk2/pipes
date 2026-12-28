package build

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/rust/target"
)

type (
	Pipe struct {
		Profile  string `validate:"required"`
		Packages []string
		Binaries []string
		Args     string
		Output   string `validate:"required"`
	}

	Ctx struct {
		// Executables are the binaries cargo reported for the build, wherever the
		// profile, the target and the target directory placed them.
		Executables []string
	}
)

var TL = TaskList{}

var P = &Pipe{}
var C = &Ctx{}

func New(p *Plumber) *TaskList {
	return TL.New(p).
		SetRuntimeDepth(3).
		ShouldRunBefore(func(_ context.Context, tl *TaskList) error {
			return p.Validate(P)
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				target.Reset(tl).Job(),
				// Cleaning after the build removes the binaries from the target directory.
				target.Clean(tl, selection).Job(),
				build(tl).Job(),
				target.Record(tl).Job(),
				output(tl).Job(),
			)
		})
}
