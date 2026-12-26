package terraform

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"text/template"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
)

//go:embed assets/deploy.md.gotmpl
var deployTemplate string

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
func (s gitLabSender) planned(ctx context.Context, t *Task, report Report, note string) (string, error) {
	deploy, err := s.pipelineJob(ctx, t, s.src.MergeRequest.DeployJob)
	if err != nil {
		return "", err
	}

	// the job knows what the plan it reads may not.
	metadata, own := &report.Metadata, s.src.Metadata
	report.Labels.Target = cmp.Or(report.Labels.Target, s.src.Labels.Target)
	metadata.Target = cmp.Or(metadata.Target, own.Target)
	metadata.PipelineId = cmp.Or(metadata.PipelineId, own.PipelineId)
	metadata.PipelineUrl = cmp.Or(metadata.PipelineUrl, own.PipelineUrl)
	metadata.CommitSha = cmp.Or(metadata.CommitSha, own.CommitSha)
	metadata.CommitShortSha = cmp.Or(metadata.CommitShortSha, own.CommitShortSha)

	view := newNoteView(report, note, s.src.commit())
	view.Title = s.src.deployTitle("planned")
	// the plan outlives the deploy, so it never claims where the deploy stands.
	view.Deploy = &deployRows{
		Status:    "Plan generated. Deploy results appear in this thread.",
		Branch:    s.src.MergeRequest.DefaultBranch,
		PlanJob:   s.src.job(),
		DeployJob: s.src.other(deploy),
	}
	if view.TimeLabel == "" {
		view.TimeLabel, view.Metadata.PlanTime = report.Metadata.planTimestamp()
	}

	return renderReport(view)
}

// reply tells the outcome of an attempt under the plan it applied. A merge request whose
// plan left no discussion gets a note of its own, which a retried deploy replaces.
func (s gitLabSender) reply(ctx context.Context, t *Task, message Message) error {
	config := s.src.MergeRequest
	outcome, status := message.outcome()
	body := fmt.Sprintf(
		"**%s %s on %s%s**\n\n%s. Finished at %s. Job: %s",
		s.src.Labels.Apply, outcome, code(config.DefaultBranch), s.src.target(), status, message.finished(), s.src.job(),
	)

	var errs []error
	var orphans []int64
	for _, mergeRequest := range message.MergeRequests {
		discussion, ok := message.parents.Discussions[mergeRequest.IID]
		if !ok {
			orphans = append(orphans, mergeRequest.IID)

			continue
		}

		config.MergeRequestIid = mergeRequest.IID
		if err := gitlab.ReplyDeployResult(ctx, s.client, config, discussion, body); err != nil {
			errs = append(errs, err)

			continue
		}

		t.Log.Info(fmt.Sprintf("Replied to the deploy plan: %s!%d -> %s", config.ProjectId, mergeRequest.IID, discussion))
	}

	if len(orphans) > 0 {
		note, err := s.applied(ctx, t, message)
		if err == nil {
			config.Identifier = s.src.identifier(":deploy")
			err = s.upsert(ctx, t, config, orphans, note)
		}
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (s gitLabSender) applied(ctx context.Context, t *Task, message Message) (string, error) {
	plan, err := s.pipelineJob(ctx, t, s.src.MergeRequest.PlanJob)
	if err != nil {
		return "", err
	}

	outcome, status := message.outcome()

	table, err := s.src.deployTable(outcome, status, message.finished(), s.src.other(plan), s.src.job())
	if err != nil {
		return "", err
	}

	if message.Report == nil {
		return table, nil
	}

	brief, err := RenderBrief(*message.Report)
	if err != nil {
		t.Log.Warn(fmt.Sprintf("Reporting the deploy without its summary, since the plan does not render: %s", err))

		return table, nil
	}

	return table + "\n" + brief, nil
}

// The other job of the pipeline the note links to, found by its name, since the plan
// and the deploy do not know of each other otherwise. Nil leaves the note pointing at
// the pipeline instead.
func (s gitLabSender) pipelineJob(ctx context.Context, t *Task, name string) (*clientgitlab.Job, error) {
	metadata := s.src.Metadata
	if name == "" || metadata.PipelineId == "" {
		return nil, nil
	}

	pipeline, err := strconv.ParseInt(metadata.PipelineId, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("Can not parse the pipeline id: %s -> %w", metadata.PipelineId, err)
	}

	for page := int64(1); page != 0; {
		jobs, response, err := s.client.ListPipelineJobs(
			s.src.MergeRequest.ProjectId,
			pipeline,
			&clientgitlab.ListJobsOptions{ListOptions: clientgitlab.ListOptions{Page: page, PerPage: 100}},
			clientgitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, fmt.Errorf("list GitLab jobs of the pipeline %d: %w", pipeline, err)
		}

		for _, job := range jobs {
			if job.Name == name {
				return job, nil
			}
		}

		page = 0
		if response != nil {
			page = response.NextPage
		}
	}

	t.Log.Warn(fmt.Sprintf("Linking the pipeline instead, since it has no job named: %s", name))

	return nil, nil
}

func (s *Source) deployTable(outcome string, status string, finished string, planJob string, deployJob string) (string, error) {
	view := deployView{
		Title:     s.deployTitle(outcome),
		Status:    status,
		Finished:  finished,
		Branch:    s.MergeRequest.DefaultBranch,
		Labels:    s.Labels,
		Target:    s.Metadata.Target,
		PlanJob:   planJob,
		DeployJob: deployJob,
		Commit:    s.commit(),
	}
	if s.Metadata.PipelineId != "" || s.Metadata.PipelineUrl != "" {
		view.Pipeline = s.pipeline()
	}

	return InlineTemplate(deployTemplate, view, template.FuncMap{"cell": cell})
}

func (s *Source) deployTitle(outcome string) string {
	return fmt.Sprintf("%s %s on %s%s", s.Labels.Apply, outcome, code(s.MergeRequest.DefaultBranch), s.target())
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

// The stack or state the plan is for, which tells the notes of several apart.
func (s *Source) target() string {
	if s.Metadata.Target == "" {
		return ""
	}

	return " for " + code(s.Metadata.Target)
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
