package iac

import (
	"context"
	"errors"
	"fmt"
	"slices"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
)

// A destination that reports on merge requests, whose transport is only made once there
// is one to report on.
type mergeRequestOutput interface {
	Accepts(kind MessageKind) bool
	// says whether the message has anywhere to go, which the outcome of an apply only
	// has where its plan was told.
	Reaches(message Message) bool
	Prepare(client gitlab.ReportAdapter) (sender, error)
}

// mergeRequestDestination shares one GitLab client and one lookup of the merge requests
// between its outputs, and tells none of them when there is no merge request.
type mergeRequestDestination struct {
	src     *Source
	outputs []mergeRequestOutput
}

func (d mergeRequestDestination) Accepts(kind MessageKind) bool {
	return slices.ContainsFunc(d.outputs, func(output mergeRequestOutput) bool { return output.Accepts(kind) })
}

func (d mergeRequestDestination) Send(ctx context.Context, t *Task, message Message) error {
	outputs := slices.DeleteFunc(slices.Clone(d.outputs), func(output mergeRequestOutput) bool {
		return !output.Accepts(message.Kind) || !output.Reaches(message)
	})
	if len(outputs) == 0 {
		return nil
	}

	config := d.src.MergeRequest

	client, err := d.src.GitLabAdapter(config)
	if err != nil {
		return err
	}

	if message.Kind == PlanMessage {
		message.MergeRequests = []*clientgitlab.BasicMergeRequest{{IID: config.MergeRequestIid}}
	} else {
		message.MergeRequests, err = gitlab.MergedMergeRequests(ctx, client, config.ProjectId, d.src.Metadata.CommitSha, config.DefaultBranch)
		if err != nil {
			return err
		}
	}

	if len(message.MergeRequests) == 0 {
		t.Log.Debug("Skipping the deploy report, since no merge request was merged into the commit.")

		return nil
	}
	var name string
	switch message.Kind {
	case DeployPlanMessage:
		name = config.DeployJob
	case ApplyMessage:
		name = config.PlanJob
	}
	if pipeline := d.src.Metadata.PipelineId; name != "" && pipeline != "" {
		message.otherJob, err = gitlab.PipelineJob(ctx, client, config.ProjectId, pipeline, name)
		if err != nil {
			t.Log.Warn(fmt.Sprintf("Could not link job %s: %s", name, err))
		} else if message.otherJob == nil {
			t.Log.Warn(fmt.Sprintf("Linking the pipeline instead, since it has no job named: %s", name))
		}
	}

	var errs []error
	for _, output := range outputs {
		sender, err := output.Prepare(client)
		if err == nil {
			err = sender.Send(ctx, t, message)
		}

		if err != nil {
			if message.Kind != ApplyMessage {
				return err
			}

			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}
