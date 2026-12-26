package terraform

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

type MessageKind int

const (
	// the plan of a pipeline that does not deploy, such as the one of a merge request.
	PlanMessage MessageKind = iota
	// the plan of the default branch, which its deploy job applies.
	DeployPlanMessage
	// the outcome of applying the plan of the default branch.
	ApplyMessage
)

// What a report job tells the places it reports to.
type Message struct {
	Kind MessageKind
	// nil when an apply could not read the plan it applied.
	Report *Report
	// whether the apply failed, which only an ApplyMessage tells.
	Failed bool
	// when the apply ended, which only an ApplyMessage tells.
	Finished time.Time
	// the merge requests the message is about, which only the destinations that report
	// on merge requests are told.
	MergeRequests []*clientgitlab.BasicMergeRequest

	// what a plan was told under, filled by the destinations of the plan and read by the
	// ones of its apply.
	parents  *handoff
	otherJob *clientgitlab.Job
}

func (m Message) outcome() (string, string) {
	if m.Failed {
		return "failed", "Failed, so the plan may be applied only in part"
	}

	return "succeeded", "Applied"
}

func (m Message) finished() string {
	return m.Finished.UTC().Format(timestampLayout)
}

// Sender formats the messages of a run on its own terms, over a transport that is ready.
type Sender interface {
	Send(ctx context.Context, t *Task, message Message) error
}

// A place that shows what a report job tells.
type Destination interface {
	Sender
	// decides on the configuration alone, so a job that nobody reports to never reads
	// its plan.
	Accepts(kind MessageKind) bool
}

// A destination that reports on merge requests, whose transport is only made once there
// is one to report on.
type mergeRequestOutput interface {
	Accepts(kind MessageKind) bool
	// says whether the message has anywhere to go, which the outcome of an apply only
	// has where its plan was told.
	Reaches(message Message) bool
	Prepare(client gitlab.ReportAdapter) (Sender, error)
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
	if message.Kind != PlanMessage {
		name := config.DeployJob
		if message.Kind == ApplyMessage {
			name = config.PlanJob
		}
		message.otherJob, err = d.src.pipelineJob(ctx, t, client, name)
		if err != nil {
			t.Log.Warn(fmt.Sprintf("Could not link job %s: %s", name, err))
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

func (o gitLabOutput) Prepare(client gitlab.ReportAdapter) (Sender, error) {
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
	report.Title = s.src.reportTitle(report.Title)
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

		discussion, err := gitlab.UpsertPlanDiscussion(ctx, s.client, config, body, pipeline)
		if err != nil {
			return err
		}
		if details != "" {
			plan := gitlab.PlanReply("Deployment plan", mergeRequest.TargetBranch, details)
			note, err := gitlab.ReplyPlanDiscussion(ctx, s.client, config, discussion, plan)
			if err != nil {
				return err
			}

			// The reply is already there, so a missing link must not cost the apply its parent.
			view.Deploy.NoteID = note
			linked, err := renderReport(view)
			if err == nil {
				err = gitlab.UpdateDeployment(ctx, s.client, config, discussion, pipeline, body, linked)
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

		result, err := gitlab.UpsertMergeRequestReport(ctx, s.client, config, body)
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

type slackOutput struct {
	src *Source
}

// A merge runs a push pipeline of the protected default branch, but so does a direct
// push, which only the merge requests merged into the commit tell apart. A child
// pipeline of that push pipeline is told the same way, once GitLab confirms its parent.
func (o slackOutput) Accepts(kind MessageKind) bool {
	config := o.src.Slack

	// a webhook has no way to reply, so it is only ever told of the plan.
	replies := kind == ApplyMessage && config.Token != "" && config.Channel != ""

	return (kind == DeployPlanMessage || replies) && config.Configured() &&
		(config.PipelineSource == "push" || o.child()) && config.RefProtected &&
		o.src.MergeRequest.ProjectId != "" && o.src.MergeRequest.Token != "" && o.src.Metadata.CommitSha != ""
}

// child says whether the runner names a child pipeline and its parent, which the
// sender still has GitLab confirm before it posts.
func (o slackOutput) child() bool {
	return o.src.Slack.PipelineSource == string(clientgitlab.PipelineSourceParentPipeline) &&
		o.src.Slack.ParentPipelineId != "" && o.src.Metadata.PipelineId != ""
}

func (o slackOutput) Reaches(message Message) bool {
	return message.Kind != ApplyMessage || message.parents.Slack.Channel == o.src.Slack.Channel
}

func (o slackOutput) Prepare(client gitlab.ReportAdapter) (Sender, error) {
	adapter, err := o.src.SlackAdapter(o.src.Slack)
	if err != nil {
		return nil, fmt.Errorf("prepare the Slack report: %w", err)
	}

	return slackSender{src: o.src, adapter: adapter, client: client, child: o.child()}, nil
}

type slackSender struct {
	src     *Source
	adapter slack.Adapter
	// asks GitLab for the lineage of a child pipeline.
	client gitlab.ReportAdapter
	child  bool
}

func (s slackSender) Send(ctx context.Context, t *Task, message Message) error {
	if s.child {
		// a variable can be passed on by any trigger job, so only GitLab tells whether
		// the push pipeline of the default branch triggered this one on its commit.
		parent, parentErr := strconv.ParseInt(s.src.Slack.ParentPipelineId, 10, 64)
		child, childErr := strconv.ParseInt(s.src.Metadata.PipelineId, 10, 64)

		err := gitlab.ErrPipelineLineage
		if parentErr == nil && childErr == nil {
			err = gitlab.VerifyChildOfPush(
				ctx, s.client, s.src.MergeRequest.ProjectId, parent, child,
				s.src.Metadata.CommitSha, s.src.MergeRequest.DefaultBranch,
			)
		}

		if errors.Is(err, gitlab.ErrPipelineLineage) {
			t.Log.Warn(fmt.Sprintf("Skipping the Slack report, since GitLab does not confirm the parent pipeline: %s", err))

			return nil
		} else if err != nil {
			return fmt.Errorf("confirm the parent pipeline of the Slack report: %w", err)
		}
	}

	if message.Kind == ApplyMessage {
		outcome, _ := message.outcome()
		title := s.src.Labels.Apply + " " + outcome
		root := s.src.slackMessage(title, message.MergeRequests)
		root.UpdateTS = message.parents.Slack.Thread
		root.Failed, root.Succeeded = message.Failed, !message.Failed
		if message.Failed {
			root.Note = "Deployment failed. Changes may be partially applied."
		}
		reply := root
		reply.ThreadTS, reply.UpdateTS = root.UpdateTS, ""
		if message.Report != nil {
			plan, _ := s.src.slackPlan(*message.Report, message.MergeRequests)
			root.Resources, root.Components = plan.Resources, plan.Components
			if message.Report.Metadata.PlanTime != "" {
				root.Context = plan.Context
			}
		}
		finished := " · Finished at " + message.finished()
		root.Context += finished
		reply.Context += finished
		if job := message.otherJob; job != nil && job.WebURL != "" {
			root.DeployJob = root.Job
			root.Job = slack.Link{Label: job.Name, URL: job.WebURL}
		}
		_, updateErr := s.adapter.Send(ctx, root)
		_, replyErr := s.adapter.Send(ctx, reply)

		return errors.Join(updateErr, replyErr)
	}

	plan, planTime := s.src.slackPlan(*message.Report, message.MergeRequests)
	if job := message.otherJob; job != nil && job.WebURL != "" {
		plan.DeployJob = slack.Link{Label: job.Name, URL: job.WebURL}
	}
	thread, err := s.adapter.Send(ctx, plan)
	if err != nil {
		return fmt.Errorf("post the plan summary to Slack: %w", err)
	}

	if thread != "" {
		message.parents.Slack = handoffSlack{Channel: s.src.Slack.Channel, Thread: thread}
		reply := plan
		reply.Title = strings.TrimSuffix(cmp.Or(message.Report.Title, "Plan"), " report") + " recorded"
		reply.Context, reply.ThreadTS = planTime, thread
		if _, err := s.adapter.Send(ctx, reply); err != nil {
			t.Log.Warn(fmt.Sprintf("Could not post the plan event in the Slack thread: %s", err))
		}
	}

	t.Log.Info("Posted the plan summary to Slack.")

	return nil
}

func (s *Source) reportTitle(title string) string {
	title = strings.TrimSuffix(cmp.Or(title, "Plan"), " report")
	if project := cmp.Or(s.Slack.ProjectPath, s.MergeRequest.ProjectId); project != "" {
		return title + " · " + project
	}

	return title
}

func (s *Source) slackMessage(title string, mergeRequests []*clientgitlab.BasicMergeRequest) slack.Message {
	metadata := s.Metadata
	message := slack.Message{
		Title:   s.reportTitle(title),
		Context: "Branch: " + s.MergeRequest.DefaultBranch,
	}
	if metadata.Target != "" {
		message.Context += " · " + cmp.Or(s.Labels.Target, "Target") + ": " + metadata.Target
	}
	if metadata.CommitShortSha != "" {
		message.Context += " · Commit: " + metadata.CommitShortSha
	}
	if s.Slack.ProjectUrl != "" {
		message.Links = append(message.Links, slack.Link{Label: "Repository", URL: s.Slack.ProjectUrl})
	}
	if metadata.PipelineUrl != "" {
		message.Pipeline = slack.Link{Label: "Pipeline", URL: metadata.PipelineUrl}
	}
	for _, mr := range mergeRequests {
		if mr.WebURL != "" {
			message.Links = append(message.Links, slack.Link{Label: fmt.Sprintf("Merged !%d %s", mr.IID, mr.Title), URL: mr.WebURL})
		}
	}
	if metadata.JobUrl != "" {
		message.Job = slack.Link{Label: cmp.Or(metadata.JobName, "Job"), URL: metadata.JobUrl}
	}

	return message
}

func (s *Source) slackPlan(report Report, mergeRequests []*clientgitlab.BasicMergeRequest) (slack.Message, string) {
	message := s.slackMessage(report.Title, mergeRequests)

	var resources, components []string
	for _, action := range report.Actions {
		physical, groups := splitComponents(action.Resources)
		if len(physical) > 0 {
			resources = append(resources, fmt.Sprintf("%s: %d", action.Action, len(physical)))
			if s.Slack.Token != "" && s.Slack.Channel != "" {
				group := slack.ChangeGroup{Action: action.Action}
				for _, resource := range physical {
					name := resource.Name
					if resource.PreviousName != "" {
						name += " (moved from " + resource.PreviousName + ")"
					}
					if resource.Imported && action.Action != "import" {
						name += " (import)"
					}
					if resource.ReplacementOrder != "" {
						name += " (" + resource.ReplacementOrder + ")"
					}
					if resource.Retained {
						name += " (retained)"
					}
					group.Names = append(group.Names, name)
				}
				message.Changes = append(message.Changes, group)
			}
		}
		if len(groups) > 0 {
			components = append(components, fmt.Sprintf("%s: %d", action.Action, len(groups)))
		}

		switch action.Action {
		case "delete", "replace", "delete-replaced":
			message.Destructive = message.Destructive || slices.ContainsFunc(physical, func(resource Resource) bool { return !resource.Retained })
		}
	}
	message.Resources = strings.Join(resources, ", ")
	message.Components = strings.Join(components, ", ")

	label, stamp := report.Metadata.planTimestamp()
	planTime := "Planned at " + stamp
	if label == "Report time" {
		planTime = "Reported at " + stamp
	}
	message.Context += " · " + planTime

	if report.HasOutputs() && !report.HasResources() {
		message.Note = "Only outputs changed."
	} else if !report.HasResources() {
		message.Note = "No changes."
	}

	return message, planTime
}
