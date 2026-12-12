package login

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
)

type (
	Pipe struct {
		Registries []Registry `validate:"dive"`
	}

	Registry struct {
		Token    string `json:"token"              validate:"required"`
		Registry string `json:"registry,omitempty" validate:"required_with=Index"`
		Index    string `json:"index,omitempty"`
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
				login(tl).Job(),
			)
		})
}
