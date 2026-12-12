package test

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
)

type (
	Pipe struct {
		Runner string `validate:"omitempty,oneof=cargo nextest"`
		JUnit  string
		Args   string
	}

	Runner string
)

const (
	RunnerCargo   Runner = "cargo"
	RunnerNextest Runner = "nextest"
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
				test(tl).Job(),
			)
		})
}
