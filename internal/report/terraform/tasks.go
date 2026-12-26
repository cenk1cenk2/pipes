package terraform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/markdown"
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

// logDestination writes the report into the job log, which is what a pipeline is read
// with long before anyone opens the merge request the note goes on.
type logDestination struct {
	src *Source
}

func (d logDestination) Accepts(kind MessageKind) bool {
	return kind != ApplyMessage && d.src.Log.Enabled
}

func (d logDestination) Send(_ context.Context, t *Task, message Message) error {
	view := newReportView(*message.Report, DiffPlan)
	view.Log = true
	view.Title = d.src.reportTitle(view.Title)
	view.Branch = d.src.MergeRequest.Branch
	if view.Branch == "" && d.src.MergeRequest.MergeRequestIid != 0 {
		view.Branch = os.Getenv("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME")
	}
	view.shortenNames()
	body, err := renderReport(view)
	if err != nil {
		return err
	}

	return markdown.Log(t.Log, body)
}

// summaryDestination writes the counts of the plan into the file GitLab reads as the
// Terraform report of the job.
type summaryDestination struct {
	src *Source
}

func (d summaryDestination) Accepts(kind MessageKind) bool {
	return kind != ApplyMessage && d.src.SummaryOutput != ""
}

func (d summaryDestination) Send(_ context.Context, t *Task, message Message) error {
	output := d.src.SummaryOutput
	if !filepath.IsAbs(output) {
		output = filepath.Join(d.src.Cwd, output)
	}

	if err := os.WriteFile(output, []byte(RenderSummary(d.src.Summary(*message.Report))), 0o644); err != nil {
		return fmt.Errorf("write plan summary %s: %w", output, err)
	}

	t.Log.Info(fmt.Sprintf("Wrote plan summary: %s", output))

	return nil
}
