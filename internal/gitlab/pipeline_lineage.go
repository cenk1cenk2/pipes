package gitlab

import (
	"context"
	"errors"
	"fmt"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

// ErrPipelineLineage is what a child pipeline fails with when GitLab does not tell it
// apart as one a push pipeline of the branch triggered on the same commit.
var ErrPipelineLineage = errors.New("the pipeline is not a child of a push pipeline of the branch")

// The trigger jobs of a pipeline, which name both the pipeline they ran in and the one
// they started. The signature mirrors clientgitlab.JobsService exactly.
type BridgesAdapter interface {
	ListPipelineBridges(
		pid any,
		pipelineID int64,
		opts *clientgitlab.ListJobsOptions,
		options ...clientgitlab.RequestOptionFunc,
	) ([]*clientgitlab.Bridge, *clientgitlab.Response, error)
}

// VerifyChildOfPush asks GitLab rather than the variables of the job whether a trigger
// job of a push pipeline of the branch started the child pipeline, both on the commit.
// The variables only name the pipelines to look up: a parent id any job can pass on is
// never trusted on its own.
func VerifyChildOfPush(
	ctx context.Context,
	bridges BridgesAdapter,
	project string,
	parent int64,
	child int64,
	sha string,
	branch string,
) error {
	if parent <= 0 || child <= 0 || parent == child || sha == "" || branch == "" {
		return fmt.Errorf("%w: the parent, the child, the commit and the branch are all needed", ErrPipelineLineage)
	}

	on := func(pipeline *clientgitlab.PipelineInfo, id int64, source clientgitlab.PipelineSource) bool {
		return pipeline != nil && pipeline.ID == id && pipeline.Source == string(source) &&
			pipeline.SHA == sha && pipeline.Ref == branch
	}

	for page := int64(1); page != 0; {
		listed, response, err := bridges.ListPipelineBridges(
			project,
			parent,
			&clientgitlab.ListJobsOptions{ListOptions: clientgitlab.ListOptions{Page: page, PerPage: 100}},
			clientgitlab.WithContext(ctx),
		)
		if err != nil {
			return fmt.Errorf("list GitLab trigger jobs of the pipeline %d: %w", parent, err)
		}

		for _, bridge := range listed {
			if bridge != nil && !bridge.Tag &&
				on(&bridge.Pipeline, parent, clientgitlab.PipelineSourcePush) &&
				on(bridge.DownstreamPipeline, child, clientgitlab.PipelineSourceParentPipeline) &&
				bridge.DownstreamPipeline.ProjectID == bridge.Pipeline.ProjectID {
				return nil
			}
		}

		page = 0
		if response != nil {
			page = response.NextPage
		}
	}

	return fmt.Errorf("%w: no trigger job of the push pipeline %d started the pipeline %d on the commit", ErrPipelineLineage, parent, child)
}
