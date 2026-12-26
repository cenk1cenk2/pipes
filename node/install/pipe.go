package install

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
)

type (
	Install struct {
		Cwd         string `validate:"dir"`
		UseLockFile bool
		Args        string
		Cache       bool
		// CorepackHome is where corepack keeps its versions, empty when the job sets none.
		CorepackHome string
	}

	Pipe struct {
		Install
	}
)

var TL = TaskList{}

var P = &Pipe{}

func New(p *Plumber) *TaskList {
	return TL.New(p).
		SetRuntimeDepth(3).
		ShouldRunBefore(func(_ context.Context, tl *TaskList) error {
			return p.Validate(P)
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				clean(tl).Job(),
				install(tl).Job(),
				prune(tl).Job(),
			)
		})
}
