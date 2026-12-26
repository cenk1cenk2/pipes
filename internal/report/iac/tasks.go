package iac

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

// Everything a plan report needs that differs between the tools. Read reaches for the
// plan -- a command for one pipe, a file for the other -- so the task below keeps one
// shape.
type Source struct {
	Read          func(ctx context.Context, t *Task) (Report, error)
	Summary       func(Report) Summary
	SummaryOutput string
	// the saved plan, next to which a plan leaves what its apply replies under.
	PlanOutput   string
	Cwd          string
	MergeRequest gitlab.MergeRequestReportConfig
	Slack        slack.Config
	// called at most once per report, and only once something is about to be sent.
	GitLabAdapter func(config gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error)
	SlackAdapter  func(config slack.Config) (slack.Adapter, error)
	// names what this job reports on, so concurrent report jobs on one merge
	// request do not overwrite each other's note.
	Discriminators func() []string
	Metadata       Metadata
	// the deploy report on an apply may not read the plan, so it takes them from here.
	Labels Labels
	Log    LogConfig
}

// The kind of plan the pipeline tells, which only depends on where it runs.
func (s *Source) kind() MessageKind {
	config := s.MergeRequest
	if config.MergeRequestIid == 0 && config.Branch != "" && config.Branch == config.DefaultBranch {
		return DeployPlanMessage
	}

	return PlanMessage
}

// ReportTask reads the plan once and tells it to every destination that accepts it.
func ReportTask(tl *TaskList, r *Reporting) *Task {
	return tl.CreateTask("report").
		ShouldDisable(func(t *Task) bool {
			if !r.accepts(r.kind()) {
				t.Log.Debug("Skipping the plan report, since there is nowhere to report it to.")

				return true
			}

			return false
		}).
		Set(func(ctx context.Context, t *Task) error {
			return r.sendPlan(ctx, t, r.kind())
		})
}
