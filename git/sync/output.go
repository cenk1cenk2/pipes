package sync

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

// A place that is told where the sync of the merged merge requests went.
type output interface {
	// decides on the configuration alone, so nothing is looked up when nobody is told.
	Accepts() bool
	Send(ctx context.Context, t *Task, mergeRequests []*clientgitlab.BasicMergeRequest) error
}

var outputs = []output{gitLabOutput{}, slackOutput{}}
