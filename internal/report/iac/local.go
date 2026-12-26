package iac

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
)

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
	view.Title = message.Title
	view.Branch = d.src.MergeRequest.Branch
	if view.Branch == "" && d.src.MergeRequest.MergeRequestIid != 0 {
		view.Branch = d.src.MergeRequest.SourceBranch
	}
	view.shortenNames()
	body, err := renderReport(view)
	if err != nil {
		return err
	}

	return d.src.Log.Markdown.Log(t.Log, body)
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
