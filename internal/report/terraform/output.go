package terraform

import (
	"cmp"
	"context"
	"fmt"
	"strings"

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
)

// What a report job tells the places it reports to.
type Message struct {
	Kind   MessageKind
	Report Report
}

// A place that shows what a report job tells. Each one formats every kind of message on
// its own, and says which kinds it leaves out.
type Destination interface {
	// says whether the output shows the kind of message, so a job that nobody
	// reports to never reads its plan.
	Accepts(kind MessageKind) bool
	Send(ctx context.Context, t *Task, message Message) error
}

func (s *Source) outputs() []Destination {
	return []Destination{gitlabOutput{s}, slackOutput{s}}
}

func (s *Source) accepts(kind MessageKind) bool {
	for _, output := range s.outputs() {
		if output.Accepts(kind) {
			return true
		}
	}

	return false
}

// send reads the plan and hands it to one output after the other, and stops at the
// first that fails.
func (s *Source) send(ctx context.Context, t *Task, kind MessageKind) error {
	report, err := s.read(ctx, t)
	if err != nil {
		return err
	}

	message := Message{Kind: kind, Report: report}
	for _, output := range s.outputs() {
		if !output.Accepts(kind) {
			continue
		}

		if err := output.Send(ctx, t, message); err != nil {
			return err
		}
	}

	return nil
}

// The merge request notes, with the whole report.
type gitlabOutput struct {
	src *Source
}

func (o gitlabOutput) Accepts(kind MessageKind) bool {
	switch kind {
	case PlanMessage:
		return o.src.MergeRequest.Enabled && o.src.MergeRequest.MergeRequestIid != 0
	case DeployPlanMessage:
		return o.src.deploying()
	}

	return false
}

func (o gitlabOutput) Send(ctx context.Context, t *Task, message Message) error {
	src := o.src

	switch message.Kind {
	case PlanMessage:
		config := src.MergeRequest
		config.Identifier = src.identifier("")
		config.LegacyIdentifiers = []string{src.Metadata.JobName}

		body, err := RenderNote(message.Report, config.Identifier, src.commit())
		if err != nil {
			return err
		}

		notes, err := src.Notes(config)
		if err != nil {
			return err
		}

		result, err := gitlab.UpsertMergeRequestReport(ctx, notes, config, body)
		if err != nil {
			return err
		}

		t.Log.Info(fmt.Sprintf("Merge request report note %s: %d (identifier: %s)",
			result.Action(),
			result.NoteId,
			result.Identifier),
		)

		return nil
	case DeployPlanMessage:
		mergeRequests, err := src.mergeRequests()
		if err != nil {
			return err
		}

		deploy, err := src.pipelineJob(ctx, t, mergeRequests, src.MergeRequest.DeployJob)
		if err != nil {
			return err
		}

		table, err := src.deployTable("ready", "Waiting for the deploy job to run", src.job(), src.other(deploy))
		if err != nil {
			return err
		}

		body, err := RenderNote(message.Report, src.identifier(":deploy-planned"), src.commit())
		if err != nil {
			return err
		}

		return src.announce(ctx, t, mergeRequests, table+"\n"+body, ":deploy-planned")
	}

	return nil
}

// A channel that is told the counts of a plan and where its job is, but never a
// resource or a value, since a channel reaches people the project may not.
type slackOutput struct {
	src *Source
}

func (o slackOutput) Accepts(MessageKind) bool {
	return o.src.Slack.Enabled
}

func (o slackOutput) Send(ctx context.Context, t *Task, message Message) error {
	if o.src.SlackPosters == nil {
		return fmt.Errorf("the Slack report of this pipe can not post")
	}

	poster, err := o.src.SlackPosters(o.src.Slack)
	if err != nil {
		return err
	}

	if err := poster.Post(ctx, o.src.slackText(message)); err != nil {
		return fmt.Errorf("post the plan summary to Slack: %w", err)
	}

	t.Log.Info("Posted the plan summary to Slack.")

	return nil
}

func (s *Source) slackText(message Message) string {
	report := message.Report
	title := cmp.Or(report.Title, "Plan report")
	if s.Metadata.Target != "" {
		title += fmt.Sprintf(" for `%s`", strings.ReplaceAll(s.Metadata.Target, "`", "'"))
	}
	if message.Kind == DeployPlanMessage {
		title += " on the default branch"
	}

	var resources, components []string
	for _, action := range report.Actions {
		physical, groups := splitComponents(action.Resources)
		if len(physical) > 0 {
			resources = append(resources, fmt.Sprintf("%s: %d", slack.Escape(action.Action), len(physical)))
		}
		if len(groups) > 0 {
			components = append(components, fmt.Sprintf("%s: %d", slack.Escape(action.Action), len(groups)))
		}
	}

	lines := []string{"*" + slack.Escape(title) + "*"}
	if len(resources) > 0 {
		lines = append(lines, "Resources: "+strings.Join(resources, ", "))
	}
	if len(components) > 0 {
		lines = append(lines, "Components: "+strings.Join(components, ", "))
	}
	if !report.HasResources() {
		if report.HasOutputs() {
			lines = append(lines, "Only outputs changed.")
		} else {
			lines = append(lines, "No changes.")
		}
	}
	if s.Metadata.JobUrl != "" {
		lines = append(lines, slack.Link(s.Metadata.JobUrl, "Open the job"))
	} else if s.Metadata.PipelineUrl != "" {
		lines = append(lines, slack.Link(s.Metadata.PipelineUrl, "Open the pipeline"))
	}

	return strings.Join(lines, "\n")
}
