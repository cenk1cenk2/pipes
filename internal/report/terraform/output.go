package terraform

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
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
	MergeRequests []int64

	// what a plan was told under, filled by the destinations of the plan and read by the
	// ones of its apply.
	parents *handoff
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
		message.MergeRequests = []int64{config.MergeRequestIid}
	} else {
		merged, err := gitlab.MergedMergeRequests(ctx, client, config.ProjectId, d.src.Metadata.CommitSha, config.DefaultBranch)
		if err != nil {
			return err
		}

		for _, mergeRequest := range merged {
			message.MergeRequests = append(message.MergeRequests, mergeRequest.IID)
		}
	}

	if len(message.MergeRequests) == 0 {
		t.Log.Debug("Skipping the deploy report, since no merge request was merged into the commit.")

		return nil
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

	var body string
	var err error
	if message.Kind == DeployPlanMessage {
		body, err = s.planned(ctx, t, *message.Report, config.Identifier)
	} else {
		body, err = RenderNote(*message.Report, config.Identifier, s.src.commit())
	}
	if err != nil {
		return err
	}

	for _, mergeRequest := range message.MergeRequests {
		config.MergeRequestIid = mergeRequest

		discussion, err := gitlab.UpsertPlanDiscussion(ctx, s.client, config, body)
		if err != nil {
			return err
		}
		message.parents.Discussions[mergeRequest] = discussion

		t.Log.Info(fmt.Sprintf("Plan discussion: %s!%d -> %s (identifier: %s)", config.ProjectId, mergeRequest, discussion, config.Identifier))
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

// slackOutput tells a channel the counts of a plan and where its job is, but never a
// resource or a value, since a channel reaches people the project may not.
type slackOutput struct {
	src *Source
}

// A merge runs a push pipeline of the protected default branch, but so does a direct
// push, which only the merge requests merged into the commit tell apart.
func (o slackOutput) Accepts(kind MessageKind) bool {
	config := o.src.Slack

	// a webhook has no way to reply, so it is only ever told of the plan.
	replies := kind == ApplyMessage && config.Token != "" && config.Channel != ""

	return (kind == DeployPlanMessage || replies) && config.Configured() &&
		config.PipelineSource == "push" && config.RefProtected &&
		o.src.MergeRequest.ProjectId != "" && o.src.MergeRequest.Token != "" && o.src.Metadata.CommitSha != ""
}

func (o slackOutput) Reaches(message Message) bool {
	return message.Kind != ApplyMessage || message.parents.Slack.Channel == o.src.Slack.Channel
}

func (o slackOutput) Prepare(gitlab.ReportAdapter) (Sender, error) {
	adapter, err := o.src.SlackAdapter(o.src.Slack)
	if err != nil {
		return nil, fmt.Errorf("prepare the Slack report: %w", err)
	}

	return slackSender{src: o.src, adapter: adapter}, nil
}

type slackSender struct {
	src     *Source
	adapter slack.Adapter
}

func (s slackSender) Send(ctx context.Context, t *Task, message Message) error {
	if message.Kind == ApplyMessage {
		outcome, status := message.outcome()
		reply := slackMessage(s.src.Metadata, s.src.Labels.Apply+" "+outcome)
		reply.Note = fmt.Sprintf("%s. Finished at %s.", status, message.finished())
		reply.Failed = message.Failed
		reply.ThreadTS = message.parents.Slack.Thread

		if _, err := s.adapter.Send(ctx, reply); err != nil {
			return fmt.Errorf("reply to the plan summary on Slack: %w", err)
		}

		t.Log.Info("Replied to the plan summary on Slack.")

		return nil
	}

	thread, err := s.adapter.Send(ctx, slackPlan(s.src.Metadata, *message.Report))
	if err != nil {
		return fmt.Errorf("post the plan summary to Slack: %w", err)
	}

	if thread != "" {
		message.parents.Slack = handoffSlack{Channel: s.src.Slack.Channel, Thread: thread}
	}

	t.Log.Info("Posted the plan summary to Slack.")

	return nil
}

func slackMessage(metadata Metadata, title string) slack.Message {
	message := slack.Message{Title: title}
	if metadata.Target != "" {
		message.Title += " for " + metadata.Target
	}
	message.Title += " on the default branch"

	if metadata.JobUrl != "" {
		message.LinkLabel, message.LinkURL = "Open the job", metadata.JobUrl
	} else if metadata.PipelineUrl != "" {
		message.LinkLabel, message.LinkURL = "Open the pipeline", metadata.PipelineUrl
	}

	return message
}

func slackPlan(metadata Metadata, report Report) slack.Message {
	message := slackMessage(metadata, cmp.Or(report.Title, "Plan report"))

	var resources, components []string
	for _, action := range report.Actions {
		physical, groups := splitComponents(action.Resources)
		if len(physical) > 0 {
			resources = append(resources, fmt.Sprintf("%s: %d", action.Action, len(physical)))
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
	message.Note = "Planned at " + stamp + "."
	if label == "Report time" {
		message.Note = "Reported at " + stamp + "."
	}

	if report.HasOutputs() && !report.HasResources() {
		message.Note = "Only outputs changed. " + message.Note
	} else if !report.HasResources() {
		message.Note = "No changes. " + message.Note
	}

	return message
}
