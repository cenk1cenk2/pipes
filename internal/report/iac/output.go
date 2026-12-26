package iac

import (
	"cmp"
	"context"
	_ "embed"
	"strings"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

//go:embed assets/title.gotmpl
var titleTemplate string

func (m Message) subject(labels Labels) string {
	if m.Kind == ApplyMessage {
		outcome, _ := m.outcome()

		return labels.Apply + " " + outcome
	}

	return strings.TrimSuffix(cmp.Or(m.Report.Title, "Plan"), " report")
}

func (s *Source) reportTitle(message Message) (string, error) {
	return InlineTemplate(titleTemplate, struct {
		Title   string
		Project string
	}{
		Title:   message.subject(s.Labels),
		Project: cmp.Or(s.Slack.ProjectPath, s.MergeRequest.ProjectId),
	})
}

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
	Kind  MessageKind
	Title string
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

type sender interface {
	Send(ctx context.Context, t *Task, message Message) error
}

// A place that shows what a report job tells.
type Destination interface {
	sender
	// decides on the configuration alone, so a job that nobody reports to never reads
	// its plan.
	Accepts(kind MessageKind) bool
}
