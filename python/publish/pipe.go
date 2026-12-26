package publish

import (
	. "github.com/cenk1cenk2/plumber/v7"
)

type Pipe struct {
	Package string
	DryRun  bool
	Tag     string
}

var P = &Pipe{}

func New(p *Plumber) *TaskList {
	tl := &TaskList{}

	return tl.New(p).
		SetRuntimeDepth(3).
		Set(func(tl *TaskList) Job {
			return JobSequence(publish(tl).Job())
		})
}
