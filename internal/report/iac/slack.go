package iac

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

type slackOutput struct {
	src *Source
}

// A merge runs a push pipeline of the protected default branch, but so does a direct
// push, which only the merge requests merged into the commit tell apart. A child
// pipeline of that push pipeline is told the same way, once GitLab confirms its parent.
func (o slackOutput) Accepts(kind MessageKind) bool {
	config := o.src.Slack

	// a webhook has no way to reply, so it is only ever told of the plan.
	replies := kind == ApplyMessage && config.HasApp()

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

func (o slackOutput) Prepare(client gitlab.ReportAdapter) (sender, error) {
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
		root := s.src.slackMessage(message.Title, message.MergeRequests)
		root.UpdateTS = message.parents.Slack.Thread
		root.Failed, root.Succeeded = message.Failed, !message.Failed
		if message.Failed {
			root.Note = "Deployment failed. Changes may be partially applied."
		}
		reply := root
		reply.ThreadTS, reply.UpdateTS = root.UpdateTS, ""
		if message.Report != nil {
			plan, _ := s.src.slackPlan(message)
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

	plan, planTime := s.src.slackPlan(message)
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
		reply.Title = message.subject(s.src.Labels) + " recorded"
		reply.Context, reply.ThreadTS = planTime, thread
		if _, err := s.adapter.Send(ctx, reply); err != nil {
			t.Log.Warn(fmt.Sprintf("Could not post the plan event in the Slack thread: %s", err))
		}
	}

	t.Log.Info("Posted the plan summary to Slack.")

	return nil
}

func (s *Source) slackMessage(title string, mergeRequests []*clientgitlab.BasicMergeRequest) slack.Message {
	metadata := s.Metadata
	message := slack.Message{
		Title:   title,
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

func (s *Source) slackPlan(event Message) (slack.Message, string) {
	report := event.Report
	message := s.slackMessage(event.Title, event.MergeRequests)

	var resources, components []string
	for _, action := range report.Actions {
		physical, groups := splitComponents(action.Resources)
		if len(physical) > 0 {
			resources = append(resources, fmt.Sprintf("%s: %d", action.Action, len(physical)))
			if s.Slack.HasApp() {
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
