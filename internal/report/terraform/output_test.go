package terraform

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

type slackMessages struct {
	texts []string
}

func (f *slackMessages) Post(_ context.Context, text string) error {
	f.texts = append(f.texts, text)

	return nil
}

type recordedMessages struct {
	messages []Message
}

func (f *recordedMessages) Accepts(*Source, MessageKind) bool {
	return true
}

func (f *recordedMessages) Send(_ context.Context, _ *Task, _ *Source, message Message) error {
	f.messages = append(f.messages, message)

	return nil
}

var _ = ginkgo.Describe("Report destinations", func() {
	var (
		posted *slackMessages
		notes  *deployNotes
		reads  int
	)

	merge := gitlab.MergeRequestReportConfig{Enabled: true, ProjectId: "group/project", MergeRequestIid: 3}
	webhook := slack.Config{Enabled: true, WebhookUrl: "https://hooks.slack.test/services/secret"}

	ginkgo.BeforeEach(func() {
		posted = &slackMessages{}
		notes = &deployNotes{bodies: map[int64]string{}}
		reads = 0
	})

	source := func(merge gitlab.MergeRequestReportConfig, config slack.Config, extra ...Destination) *Source {
		return &Source{
			Read: func(_ context.Context, _ *Task) (Report, error) {
				reads++

				return Report{
					Title: "Pulumi preview report",
					Actions: []Action{
						{Action: "create", Resources: []Resource{
							{Name: "team/<!channel> (kilic:gitlab:Project/project-7)", Id: "urn:component", Component: true},
							{Name: "gitlab:index/projectHook:ProjectHook/hook", Id: "urn:hook", Changes: []Change{{Name: "token", Action: ChangeCreate, After: "[secret]"}}},
						}},
						{Action: "delete", Resources: []Resource{{Name: "gitlab:index/project:Project/legacy", Id: "urn:legacy"}}},
					},
				}, nil
			},
			MergeRequest:   merge,
			Notes:          func(_ gitlab.MergeRequestReportConfig) (gitlab.NotesAdapter, error) { return notes, nil },
			Discriminators: func() []string { return []string{"production"} },
			Metadata: Metadata{
				Target:  "production",
				JobName: "preview",
				JobUrl:  "https://gitlab.test/-/jobs/1?a=1&b=2",
			},
			Destinations: append([]Destination{
				GitLabDestination{},
				SlackDestination{Config: config, Posters: func(_ slack.Config) (slack.Poster, error) { return posted, nil }},
			}, extra...),
		}
	}

	// Both tasks run in a pipeline, but only one should send the plan.
	report := func(src *Source) error {
		tl := NewTaskList(tests.NewPlumber().Plumber)
		if err := MergeRequestReportTask(tl, src).Run(context.Background()); err != nil {
			return err
		}

		return DeployReportTask(tl, src).Run(context.Background())
	}

	ginkgo.It("posts the counts to Slack alone, without a resource, a value or the webhook", func() {
		Expect(report(source(gitlab.MergeRequestReportConfig{}, webhook))).To(Succeed())

		Expect(posted.texts).To(Equal([]string{
			"*Pulumi preview report for `production`*\n" +
				"Resources: create: 1, delete: 1\nComponents: create: 1\n" +
				"<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open the job>",
		}))
		Expect(notes.bodies).To(BeEmpty())
	})

	ginkgo.It("reports imports even when the widget counts no creates, updates or deletes", func() {
		src := source(gitlab.MergeRequestReportConfig{}, webhook)
		src.Read = func(_ context.Context, _ *Task) (Report, error) {
			return Report{Actions: []Action{{Action: "import", Resources: []Resource{{Name: "private"}}}}}, nil
		}

		Expect(report(src)).To(Succeed())
		Expect(posted.texts).To(ConsistOf(ContainSubstring("Resources: import: 1")))
	})

	ginkgo.DescribeTable(
		"posts the full merge request note regardless of Slack configuration",
		func(config slack.Config, posts int) {
			Expect(report(source(merge, config))).To(Succeed())

			Expect(notes.bodies).To(HaveKey(int64(3)))
			Expect(notes.bodies[3]).To(ContainSubstring("[secret]"))
			Expect(notes.bodies[3]).To(ContainSubstring("[1 component]"))
			Expect(posted.texts).To(HaveLen(posts))
		},
		ginkgo.Entry("GitLab alone", slack.Config{}, 0),
		ginkgo.Entry("GitLab and Slack", webhook, 1),
	)

	ginkgo.DescribeTable(
		"skips the task when no destination accepts the plan",
		func(config slack.Config) {
			task := MergeRequestReportTask(NewTaskList(tests.NewPlumber().Plumber), source(gitlab.MergeRequestReportConfig{}, config))

			Expect(task.IsDisabled()).To(BeTrue())
		},
		ginkgo.Entry("Slack turned off", slack.Config{WebhookUrl: webhook.WebhookUrl}),
		ginkgo.Entry("no webhook to post with", slack.Config{Enabled: true}),
		ginkgo.Entry("an app token without its channel", slack.Config{Enabled: true, Token: "xoxb-1"}),
	)

	ginkgo.It("reads the merge request plan once and sends it to each destination once", func() {
		extra := &recordedMessages{}

		Expect(report(source(merge, webhook, extra))).To(Succeed())

		Expect(reads).To(Equal(1))
		Expect(notes.bodies).To(HaveLen(1))
		Expect(posted.texts).To(HaveLen(1))
		Expect(extra.messages).To(HaveLen(1))
		Expect(extra.messages[0].Kind).To(Equal(PlanMessage))
		Expect(extra.messages[0].Report.Actions).To(HaveLen(2))
	})

	ginkgo.It("sends the default branch plan as a deploy plan without GitLab", func() {
		extra := &recordedMessages{}
		branch := gitlab.MergeRequestReportConfig{Branch: "main", DefaultBranch: "main"}

		Expect(report(source(branch, webhook, extra))).To(Succeed())

		Expect(reads).To(Equal(1))
		Expect(notes.bodies).To(BeEmpty())
		Expect(posted.texts).To(ConsistOf(HavePrefix("*Pulumi preview report for `production` on the default branch*\n")))
		Expect(extra.messages).To(HaveLen(1))
		Expect(extra.messages[0].Kind).To(Equal(DeployPlanMessage))
	})
})
