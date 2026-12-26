package iac

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"text/template"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
)

//go:embed assets/deploy.md.gotmpl
var deployTemplate string

//go:embed assets/reply.md.gotmpl
var replyTemplate string

// What the deploy table of the note an apply leaves renders, with the job cells already
// written as links.
type deployView struct {
	Title     string
	Status    string
	Finished  string
	Branch    string
	Labels    Labels
	Target    string
	PlanJob   string
	DeployJob string
	Pipeline  string
	Commit    string
}

// The plan of the default branch goes on the merge requests merged into its commit, with
// the job that deploys it, since their own report was planned against the state before
// every other merge and drift in the meantime. Its branch and jobs join the metadata of
// the plan under one heading, so the note names every field once.
func (s gitLabSender) planned(report Report, note string, deploy *clientgitlab.Job) reportView {
	// the job knows what the plan it reads may not.
	metadata, own := &report.Metadata, s.src.Metadata
	report.Labels.Target = cmp.Or(report.Labels.Target, s.src.Labels.Target)
	metadata.Target = cmp.Or(metadata.Target, own.Target)
	metadata.PipelineId = cmp.Or(metadata.PipelineId, own.PipelineId)
	metadata.PipelineUrl = cmp.Or(metadata.PipelineUrl, own.PipelineUrl)
	metadata.CommitSha = cmp.Or(metadata.CommitSha, own.CommitSha)
	metadata.CommitShortSha = cmp.Or(metadata.CommitShortSha, own.CommitShortSha)

	view := newNoteView(report, note, s.src.commit())
	view.Branch = s.src.MergeRequest.DefaultBranch
	view.Deploy = &deployRows{
		PlanJob:   s.src.job(),
		DeployJob: s.src.other(deploy),
	}
	if view.TimeLabel == "" {
		view.TimeLabel, view.Metadata.PlanTime = report.Metadata.planTimestamp()
	}

	return view
}

// reply tells the outcome of an attempt under the plan it applied, and rewrites the root
// of the plan with it. A merge request whose plan left no discussion gets a note of its
// own, which a retried deploy replaces.
func (s gitLabSender) reply(ctx context.Context, t *Task, message Message) error {
	config := s.src.MergeRequest
	view := s.src.deployment(message)
	view.Title = message.subject(s.src.Labels)
	if s.src.Metadata.PipelineUrl == "" {
		view.Pipeline = ""
	}
	body, err := InlineTemplate(replyTemplate, view)
	if err != nil {
		return err
	}

	// the root of a plan keeps the counts alone, since its reply has the whole plan.
	var errs []error
	var root string
	if len(message.parents.Discussions) > 0 {
		if root, err = s.applied(t, message, true); err != nil {
			errs = append(errs, err)
		}
	}
	var orphans []int64
	for _, mergeRequest := range message.MergeRequests {
		discussion, ok := message.parents.Discussions[mergeRequest.IID]
		if !ok {
			orphans = append(orphans, mergeRequest.IID)

			continue
		}

		config.MergeRequestIid = mergeRequest.IID
		thread := gitlab.NewPlanDiscussion(s.client, config)
		if root != "" {
			errs = append(errs, thread.UpdateDeployment(ctx, discussion, s.src.Metadata.PipelineId, "", root))
		}
		if _, err := thread.Reply(ctx, discussion, body); err != nil {
			errs = append(errs, err)

			continue
		}

		t.Log.Info(fmt.Sprintf("Replied to the deploy plan: %s!%d -> %s", config.ProjectId, mergeRequest.IID, discussion))
	}

	if len(orphans) > 0 {
		note, err := s.applied(t, message, false)
		if err == nil {
			config.Identifier = s.src.identifier(":deploy")
			err = s.upsert(ctx, t, config, orphans, note)
		}
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (s gitLabSender) applied(t *Task, message Message, countsOnly bool) (string, error) {
	table, err := InlineTemplate(deployTemplate, s.src.deployment(message), template.FuncMap{"cell": cell})
	if err != nil {
		return "", err
	}

	if message.Report == nil {
		return table, nil
	}

	view := newReportView(*message.Report, DiffUnified)
	view.Brief = true
	view.CountsOnly = countsOnly
	brief, err := renderReport(view)
	if err != nil {
		t.Log.Warn(fmt.Sprintf("Reporting the deploy without its summary, since the plan does not render: %s", err))

		return table, nil
	}

	return table + "\n" + brief, nil
}

func (s *Source) deployment(message Message) deployView {
	_, status := message.outcome()
	view := deployView{
		Title:     message.Title,
		Status:    status,
		Finished:  message.finished(),
		Branch:    s.MergeRequest.DefaultBranch,
		Labels:    s.Labels,
		Target:    s.Metadata.Target,
		PlanJob:   s.other(message.otherJob),
		DeployJob: s.job(),
		Commit:    s.commit(),
	}
	if s.Metadata.PipelineId != "" || s.Metadata.PipelineUrl != "" {
		view.Pipeline = s.pipeline()
	}

	return view
}

// The note the report goes into, which is one per merge request for each identifier.
func (s *Source) identifier(suffix string) string {
	return gitlab.ResolveReportIdentifier(s.MergeRequest.Identifier, s.Metadata.JobName, s.Discriminators()...) + suffix
}

func (s *Source) commit() string {
	return cmp.Or(s.Metadata.CommitShortSha, s.Metadata.CommitSha)
}

func (s *Source) job() string {
	name := "This job"
	if s.Metadata.JobName != "" {
		name = code(s.Metadata.JobName)
	}

	return link(name, s.Metadata.JobUrl)
}

// The other job of the pipeline the note links to, or the pipeline when it was not found.
func (s *Source) other(job *clientgitlab.Job) string {
	if job == nil {
		return "In " + s.pipeline()
	}

	return link(code(job.Name), job.WebURL)
}

func (s *Source) pipeline() string {
	name := "the pipeline"
	if s.Metadata.PipelineId != "" {
		name = "pipeline #" + s.Metadata.PipelineId
	}

	return link(name, s.Metadata.PipelineUrl)
}

func code(value string) string {
	return "`" + value + "`"
}

func link(text string, url string) string {
	if url == "" {
		return text
	}

	return fmt.Sprintf("[%s](%s)", text, url)
}
