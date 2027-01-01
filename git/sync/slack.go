package sync

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/report/patch"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

// slackOutput posts one message for all of the merge requests, which names the files
// but never what changed in them.
type slackOutput struct{}

func (o slackOutput) Accepts() bool {
	config := P.SlackReport

	return config.Configured() && config.PipelineSource == "push" && config.RefProtected &&
		P.Refs.Branch == P.Project.DefaultBranch &&
		P.MergeRequestReport.ProjectId != "" && P.MergeRequestReport.Token != ""
}

// The sync is published by now, so a message that does not go through never fails it.
func (o slackOutput) Send(ctx context.Context, t *Task, mergeRequests []*clientgitlab.BasicMergeRequest) error {
	adapter, err := newSlack(P.SlackReport)
	if err == nil {
		_, err = adapter.Send(ctx, o.message(mergeRequests))
	}
	if err != nil {
		t.Log.Warn(fmt.Sprintf("Can not report the sync to Slack: %s", err))

		return nil
	}

	t.Log.Info("Posted the sync to Slack.")

	return nil
}

func (o slackOutput) message(mergeRequests []*clientgitlab.BasicMergeRequest) slack.Message {
	metadata := P.ReportMetadata
	message := slack.Message{
		Title:          "Git sync · " + P.Project.Path,
		Context:        fmt.Sprintf("Branch: %s · Target: %s@%s", P.Project.DefaultBranch, P.Target.Project, P.Target.Branch),
		ResourcesLabel: "Files",
	}
	if metadata.CommitShortSha != "" {
		message.Context += " · Commit: " + metadata.CommitShortSha
	}
	if P.SlackReport.ProjectUrl != "" {
		message.Links = append(message.Links, slack.Link{Label: "Repository", URL: P.SlackReport.ProjectUrl})
	}
	for _, mergeRequest := range mergeRequests {
		message.Links = append(message.Links, slack.Link{Label: fmt.Sprintf("Merged !%d %s", mergeRequest.IID, mergeRequest.Title), URL: mergeRequest.WebURL})
	}
	if metadata.PipelineUrl != "" {
		message.Pipeline = slack.Link{Label: "Pipeline", URL: metadata.PipelineUrl}
	}
	if metadata.JobUrl != "" {
		message.Job = slack.Link{Label: cmp.Or(metadata.JobName, "Job"), URL: metadata.JobUrl}
	}
	if C.MergeRequest != nil {
		message.MergeRequest = slack.Link{Label: fmt.Sprintf("Sync !%d", C.MergeRequest.MergeRequestIid), URL: C.MergeRequest.WebUrl}
	}

	if C.Diff == "" {
		message.Note = "No changes."

		// the merge of the sync merge request is what completes the sync, as an apply does
		// for a plan.
		if slices.ContainsFunc(mergeRequests, func(mergeRequest *clientgitlab.BasicMergeRequest) bool { return mergeRequest.SourceBranch == P.Branch }) {
			message.Title = "Git sync merged · " + P.Project.Path
			message.Note = "The target matches what the job generates."
			message.Succeeded = true
		}

		return message
	}

	files := map[string][]string{}
	for _, file := range patch.Split(C.Diff) {
		action, name := patch.Action(file), patch.Filename(file)
		if _, rename, ok := strings.Cut(file, "\nrename from "); ok {
			previous, _, _ := strings.Cut(rename, "\n")
			name += " (moved from " + previous + ")"
		}
		files[action] = append(files[action], name)
	}

	var counts []string
	for _, action := range []string{patch.ActionCreate, patch.ActionUpdate, patch.ActionDelete} {
		if len(files[action]) == 0 {
			continue
		}

		counts = append(counts, fmt.Sprintf("%s: %d", action, len(files[action])))
		if P.SlackReport.HasApp() {
			message.Changes = append(message.Changes, slack.ChangeGroup{Action: action, Names: files[action]})
		}
	}
	message.Resources = strings.Join(counts, ", ")
	message.Destructive = len(files[patch.ActionDelete]) > 0

	return message
}
