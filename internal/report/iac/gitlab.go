package iac

import (
	"context"
	"fmt"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
)

// gitLabOutput leaves the whole report in the notes of the merge requests.
type gitLabOutput struct {
	src *Source
}

func (o gitLabOutput) Accepts(kind MessageKind) bool {
	config := o.src.MergeRequest
	if kind == PlanMessage {
		return config.Enabled && config.MergeRequestIid != 0
	}

	return config.Enabled && config.ProjectId != "" && o.src.Metadata.CommitSha != ""
}

func (o gitLabOutput) Reaches(Message) bool {
	return true
}

func (o gitLabOutput) Prepare(client gitlab.ReportAdapter) (sender, error) {
	return gitLabSender{src: o.src, client: client}, nil
}

type gitLabSender struct {
	src    *Source
	client gitlab.ReportAdapter
}

func (s gitLabSender) Send(ctx context.Context, t *Task, message Message) error {
	if message.Kind == ApplyMessage {
		return s.reply(ctx, t, message)
	}

	// the plan of the default branch takes the place of the preview it was merged with,
	// so both go by one identifier.
	config := s.src.MergeRequest
	config.Identifier = s.src.identifier("")
	config.LegacyIdentifiers = []string{s.src.identifier(":deploy-planned"), s.src.Metadata.JobName}

	var body, details, pipeline string
	var view reportView
	var err error
	report := *message.Report
	report.Title = message.Title
	if message.Kind == DeployPlanMessage {
		pipeline = s.src.Metadata.PipelineId
		view = s.planned(report, config.Identifier+":deploy:"+pipeline, message.otherJob)
		details, err = renderReport(view)
		if err != nil {
			return err
		}
		view.CountsOnly = true
		body, err = renderReport(view)
	} else {
		body, err = RenderNote(report, config.Identifier, s.src.commit())
	}
	if err != nil {
		return err
	}

	for _, mergeRequest := range message.MergeRequests {
		config.MergeRequestIid = mergeRequest.IID
		config.SourceBranch = mergeRequest.SourceBranch

		thread := gitlab.NewPlanDiscussion(s.client, config)
		discussion, err := thread.Upsert(ctx, body, pipeline)
		if err != nil {
			return err
		}
		if details != "" {
			plan := gitlab.PlanReply("Deployment plan", mergeRequest.TargetBranch, details)
			note, err := thread.Reply(ctx, discussion, plan)
			if err != nil {
				return err
			}

			// The reply is already there, so a missing link must not cost the apply its parent.
			view.Deploy.NoteID = note
			linked, err := renderReport(view)
			if err == nil {
				err = thread.UpdateDeployment(ctx, discussion, pipeline, body, linked)
			}
			if err != nil {
				t.Log.Warn(fmt.Sprintf("Could not link the deployment plan on %s!%d: %s", config.ProjectId, mergeRequest.IID, err))
			}
		}
		message.parents.Discussions[mergeRequest.IID] = discussion

		t.Log.Info(fmt.Sprintf("Plan discussion: %s!%d -> %s (identifier: %s)", config.ProjectId, mergeRequest.IID, discussion, config.Identifier))
	}

	return nil
}

func (s gitLabSender) upsert(ctx context.Context, t *Task, config gitlab.MergeRequestReportConfig, mergeRequests []int64, body string) error {
	for _, mergeRequest := range mergeRequests {
		config.MergeRequestIid = mergeRequest

		result, err := gitlab.NewReportNote(s.client, config).Upsert(ctx, body)
		if err != nil {
			return err
		}

		t.Log.Info(fmt.Sprintf("Merge request report note %s: %s!%d -> %d (identifier: %s)",
			result.Action(),
			config.ProjectId,
			mergeRequest,
			result.NoteId,
			result.Identifier),
		)
	}

	return nil
}
