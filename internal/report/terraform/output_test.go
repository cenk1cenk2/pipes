package terraform_test

import (
	"context"
	"fmt"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	mockslack "gitlab.kilic.dev/devops/pipes/internal/test/mocks/slack"
	mockterraform "gitlab.kilic.dev/devops/pipes/internal/test/mocks/terraform"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

// records what Slack is told through the generated mock.
type slackMessages struct {
	*mockslack.MockAdapter

	messages []slack.Message
	// what Slack tells of the message it posted, which is empty for a webhook.
	thread string
	err    error
}

func newSlackMessages(thread string) *slackMessages {
	f := &slackMessages{MockAdapter: mockslack.NewMockAdapter(GinkgoT()), thread: thread}

	f.EXPECT().
		Send(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, message slack.Message) (string, error) {
			f.messages = append(f.messages, message)

			return f.thread, f.err
		}).
		Maybe()

	return f
}

// a destination that accepts every message and records what it is told through the
// generated mock.
type recordedMessages struct {
	*mockterraform.MockDestination

	messages []terraform.Message
}

func newRecordedMessages() *recordedMessages {
	f := &recordedMessages{MockDestination: mockterraform.NewMockDestination(GinkgoT())}

	f.EXPECT().Accepts(mock.Anything).Return(true).Maybe()
	f.EXPECT().
		Send(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ *Task, message terraform.Message) error {
			f.messages = append(f.messages, message)

			return nil
		}).
		Maybe()

	return f
}

var _ = Describe("Report destinations", func() {
	var (
		posted        *slackMessages
		client        *deployReports
		reads         int
		gitLabClients int
		slackClients  int
	)

	merge := gitlab.MergeRequestReportConfig{Enabled: true, ProjectId: "group/project", MergeRequestIid: 3}
	branch := gitlab.MergeRequestReportConfig{Branch: "main", DefaultBranch: "main", ProjectId: "group/project", Token: "fixture"}
	bot := slack.Config{Enabled: true, Token: "xoxb-1", Channel: "C1", PipelineSource: "push", RefProtected: true}
	webhook := slack.Config{Enabled: true, WebhookUrl: "https://hooks.slack.test/services/secret", PipelineSource: "push", RefProtected: true}

	BeforeEach(func() {
		posted = newSlackMessages("")
		client = newDeployReports(&clientgitlab.BasicMergeRequest{IID: 3, State: "merged", TargetBranch: "main"})
		reads, gitLabClients, slackClients = 0, 0, 0
	})

	source := func(merge gitlab.MergeRequestReportConfig, config slack.Config) terraform.Source {
		return terraform.Source{
			Read: func(_ context.Context, _ *Task) (terraform.Report, error) {
				reads++

				return terraform.Report{
					Title:    "Pulumi preview report",
					Metadata: terraform.Metadata{PlanTime: "2026-05-31T14:00:00+02:00"},
					Actions: []terraform.Action{
						{Action: "create", Resources: []terraform.Resource{
							{Name: "team/<!channel> (kilic:gitlab:Project/project-7)", Id: "urn:component", Component: true},
							{
								Name:    "gitlab:index/projectHook:ProjectHook/hook",
								Id:      "urn:hook",
								Changes: []terraform.Change{{Name: "token", Action: terraform.ChangeCreate, After: "[secret]"}},
							},
						}},
						{Action: "delete", Resources: []terraform.Resource{{Name: "gitlab:index/project:Project/legacy", Id: "urn:legacy"}}},
					},
				}, nil
			},
			MergeRequest: merge,
			Slack:        config,
			GitLabAdapter: func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) {
				gitLabClients++

				return client, nil
			},
			SlackAdapter: func(_ slack.Config) (slack.Adapter, error) {
				slackClients++

				return posted, nil
			},
			Discriminators: func() []string { return []string{"production"} },
			Metadata: terraform.Metadata{
				CommitSha:  "abc",
				Target:     "production",
				PipelineId: "42",
				JobName:    "preview",
				JobUrl:     "https://gitlab.test/-/jobs/1?a=1&b=2",
			},
		}
	}

	report := func(src terraform.Source, destinations ...terraform.Destination) error {
		reporting := terraform.NewReporting(src, destinations...)

		return terraform.ReportTask(NewTaskList(tests.NewPlumber().Plumber), &reporting).Run(context.Background())
	}

	DescribeTable(
		"shows physical resource names only with the bot and never sends property values",
		func(config slack.Config) {
			src := source(branch, config)
			src.Slack.ProjectPath = "infra/nested/project"
			src.Slack.ProjectUrl = "https://gitlab.test/infra/nested/project"
			src.Metadata.CommitShortSha = "abc"
			src.Metadata.PipelineUrl = "https://gitlab.test/-/pipelines/42"
			src.Labels.Target = "Stack"
			client.merged[0].WebURL = "https://gitlab.test/infra/nested/project/-/merge_requests/3"
			client.merged[0].Title = "Group projects"
			Expect(report(src)).To(Succeed())

			var changes []slack.ChangeGroup
			if config.Token != "" {
				changes = []slack.ChangeGroup{
					{Action: "create", Names: []string{"gitlab:index/projectHook:ProjectHook/hook"}},
					{Action: "delete", Names: []string{"gitlab:index/project:Project/legacy"}},
				}
			}
			Expect(posted.messages).To(Equal([]slack.Message{{
				Title:      "Pulumi preview · infra/nested/project",
				Context:    "Branch: main · Stack: production · Commit: abc · Planned at 20260531 12:00:00 UTC",
				Resources:  "create: 1, delete: 1",
				Components: "create: 1",
				Changes:    changes,
				Pipeline:   slack.Link{Label: "Pipeline", URL: "https://gitlab.test/-/pipelines/42"},
				Links: []slack.Link{
					{Label: "Repository", URL: "https://gitlab.test/infra/nested/project"},
					{Label: "Merged !3 Group projects", URL: "https://gitlab.test/infra/nested/project/-/merge_requests/3"},
				},
				Job:         slack.Link{Label: "preview", URL: "https://gitlab.test/-/jobs/1?a=1&b=2"},
				Destructive: true,
			}}))
			Expect(client.bodies).To(BeEmpty())
			Expect(client.listings).To(BeZero())
		},
		Entry("through a webhook", webhook),
		Entry("through a bot", bot),
	)

	DescribeTable(
		"tells Slack what the plan amounts to",
		func(action terraform.Action, expected slack.Message) {
			src := source(branch, bot)
			src.Metadata = terraform.Metadata{CommitSha: "abc"}
			src.Read = func(_ context.Context, _ *Task) (terraform.Report, error) {
				return terraform.Report{
					Metadata: terraform.Metadata{PlanTime: "2026-05-31T12:00:00Z"},
					Actions:  []terraform.Action{action},
				}, nil
			}
			expected.Title = "Plan · group/project"
			expected.Context = "Branch: main · Planned at 20260531 12:00:00 UTC"

			Expect(report(src)).To(Succeed())
			Expect(posted.messages).To(Equal([]slack.Message{expected}))
		},
		Entry("no changes", terraform.Action{}, slack.Message{Note: "No changes."}),
		Entry("outputs alone", terraform.Action{Action: "update", Outputs: []terraform.Output{{Name: "private"}}}, slack.Message{Note: "Only outputs changed."}),
		Entry("an import", terraform.Action{Action: "import", Resources: []terraform.Resource{{Name: "bucket"}}},
			slack.Message{Resources: "import: 1", Changes: []slack.ChangeGroup{{Action: "import", Names: []string{"bucket"}}}}),
		Entry(
			"an imported update without the import ID",
			terraform.Action{Action: "update", Resources: []terraform.Resource{{Name: "bucket", Imported: true, Detail: "imported from private-id"}}},
			slack.Message{Resources: "update: 1", Changes: []slack.ChangeGroup{{Action: "update", Names: []string{"bucket (import)"}}}},
		),
		Entry(
			"a moved replacement",
			terraform.Action{Action: "replace", Resources: []terraform.Resource{{Name: "bucket", PreviousName: "old", ReplacementOrder: "destroy before create"}}},
			slack.Message{
				Resources:   "replace: 1",
				Destructive: true,
				Changes:     []slack.ChangeGroup{{Action: "replace", Names: []string{"bucket (moved from old) (destroy before create)"}}},
			},
		),
		Entry(
			"a replacement",
			terraform.Action{Action: "replace", Resources: []terraform.Resource{{Name: "private"}}},
			slack.Message{Resources: "replace: 1", Destructive: true, Changes: []slack.ChangeGroup{{Action: "replace", Names: []string{"private"}}}},
		),
		Entry("a delete that keeps the resource", terraform.Action{Action: "delete", Resources: []terraform.Resource{{Name: "logs", Retained: true}}},
			slack.Message{Resources: "delete: 1", Changes: []slack.ChangeGroup{{Action: "delete", Names: []string{"logs (retained)"}}}}),
		Entry("a component deleted alone", terraform.Action{Action: "delete", Resources: []terraform.Resource{{Component: true}}}, slack.Message{Components: "delete: 1"}),
	)

	It("links the pipeline once the job has no URL", func() {
		src := source(branch, bot)
		src.Metadata.JobUrl = ""
		src.Metadata.PipelineUrl = "https://gitlab.test/-/pipelines/42"

		Expect(report(src)).To(Succeed())
		Expect(posted.messages).To(ConsistOf(HaveField("Pipeline", slack.Link{Label: "Pipeline", URL: "https://gitlab.test/-/pipelines/42"})))
	})

	It("links the matching deploy job from the plan even with GitLab notes disabled", func() {
		posted.thread = "123.456"
		src := source(branch, bot)
		src.MergeRequest.DeployJob = "tf-deploy"
		client.jobs = []*clientgitlab.Job{{Name: "deploy", WebURL: "https://gitlab.test/jobs/2"}, {Name: "tf-deploy", WebURL: "https://gitlab.test/jobs/3"}}
		Expect(report(src)).To(Succeed())
		Expect(posted.messages).To(HaveLen(2))
		Expect(posted.messages[0].DeployJob).To(Equal(slack.Link{Label: "tf-deploy", URL: "https://gitlab.test/jobs/3"}))
		Expect(posted.messages[1].ThreadTS).To(Equal(posted.thread))
		Expect(posted.messages[1].Title).To(Equal("Pulumi preview recorded"))
		Expect(posted.messages[1].Changes).To(HaveLen(2))
		Expect(posted.messages[1].Changes).To(Equal(posted.messages[0].Changes))
		Expect(posted.messages[1].Context).To(Equal("Planned at 20260531 12:00:00 UTC"))
		Expect(posted.messages[1].Job).To(Equal(posted.messages[0].Job))
		Expect(posted.messages[1].DeployJob).To(Equal(posted.messages[0].DeployJob))
		Expect(fmt.Sprint(posted.messages[1])).NotTo(ContainSubstring("[secret]"))
	})

	DescribeTable(
		"keeps merge request previews in GitLab only",
		func(config slack.Config) {
			extra := newRecordedMessages()

			Expect(report(source(merge, config), extra)).To(Succeed())

			Expect(reads).To(Equal(1))
			Expect(gitLabClients).To(Equal(1))
			Expect(client.commits).To(BeEmpty())
			Expect(client.bodies).To(HaveLen(1))
			Expect(client.bodies[3]).To(ContainSubstring("[secret]"))
			Expect(client.bodies[3]).To(ContainSubstring("[1 component]"))
			Expect(client.bodies[3]).NotTo(ContainSubstring("Deploy results"))
			Expect(client.bodies[3]).To(HaveSuffix("<!-- gitlab-pipes:mr-report:preview:production -->"))
			Expect(slackClients).To(BeZero())
			Expect(extra.messages).To(ConsistOf(HaveField("Kind", terraform.PlanMessage)))
		},
		Entry("without Slack", slack.Config{}),
		Entry("with a webhook", webhook),
		Entry("with a bot token and channel", bot),
	)

	DescribeTable(
		"reaches for neither the plan nor a client when no destination accepts the plan",
		func(change func(*gitlab.MergeRequestReportConfig, *slack.Config)) {
			merge, config := branch, bot
			change(&merge, &config)

			Expect(report(source(merge, config))).To(Succeed())

			Expect(reads).To(BeZero())
			Expect(gitLabClients).To(BeZero())
			Expect(slackClients).To(BeZero())
		},
		Entry("Slack turned off", func(_ *gitlab.MergeRequestReportConfig, config *slack.Config) { config.Enabled = false }),
		Entry("an app token without its channel", func(_ *gitlab.MergeRequestReportConfig, config *slack.Config) { config.Channel = "" }),
		Entry("unprotected branch", func(_ *gitlab.MergeRequestReportConfig, config *slack.Config) { config.RefProtected = false }),
		Entry("scheduled pipeline", func(_ *gitlab.MergeRequestReportConfig, config *slack.Config) { config.PipelineSource = "schedule" }),
		Entry("merge request pipeline without notes", func(merge *gitlab.MergeRequestReportConfig, _ *slack.Config) { merge.MergeRequestIid = 3 }),
		Entry("tag", func(merge *gitlab.MergeRequestReportConfig, _ *slack.Config) { merge.Branch = "" }),
		Entry("another branch", func(merge *gitlab.MergeRequestReportConfig, _ *slack.Config) { merge.Branch = "feature" }),
		Entry("missing GitLab credentials", func(merge *gitlab.MergeRequestReportConfig, _ *slack.Config) { merge.Token = "" }),
	)

	DescribeTable(
		"tells nobody about a commit that no merge request was merged with",
		func(change func()) {
			change()
			extra := newRecordedMessages()
			src := source(branch, bot)
			src.MergeRequest.Enabled = true
			src.MergeRequest.DeployJob = "deploy"

			Expect(report(src, extra)).To(Succeed())

			Expect(client.commits).To(Equal([]string{"abc"}))
			Expect(client.listings).To(BeZero())
			Expect(client.bodies).To(BeEmpty())
			Expect(slackClients).To(BeZero())
			Expect(extra.messages).To(ConsistOf(HaveField("Kind", terraform.DeployPlanMessage)))
		},
		Entry("direct push", func() { client.merged = nil }),
		Entry("another merge target", func() { client.merged[0].TargetBranch = "release" }),
		Entry("open merge request", func() { client.merged[0].State = "opened" }),
	)

	It("needs no client for a destination that does not report on merge requests", func() {
		extra := newRecordedMessages()

		Expect(report(source(branch, slack.Config{}), extra)).To(Succeed())

		Expect(gitLabClients).To(BeZero())
		Expect(extra.messages).To(ConsistOf(HaveField("Kind", terraform.DeployPlanMessage)))
	})

	It("posts one Slack summary alongside the plan on every merged merge request", func() {
		extra := newRecordedMessages()
		src := source(branch, bot)
		src.MergeRequest.Enabled = true
		client.merged = append(client.merged, &clientgitlab.BasicMergeRequest{IID: 5, State: "merged", TargetBranch: "main"})

		Expect(report(src, extra)).To(Succeed())

		Expect(reads).To(Equal(1))
		Expect(gitLabClients).To(Equal(1))
		Expect(slackClients).To(Equal(1))
		Expect(client.commits).To(Equal([]string{"abc"}))
		Expect(client.bodies).To(HaveLen(2))
		Expect(posted.messages).To(HaveLen(1))
		Expect(extra.messages).To(HaveLen(1))
	})

	It("leaves the plan in GitLab before it fails on a Slack configuration that is not usable", func() {
		src := source(branch, bot)
		src.MergeRequest.Enabled = true
		src.SlackAdapter = func(_ slack.Config) (slack.Adapter, error) { return nil, fmt.Errorf("no channel") }

		Expect(report(src)).To(MatchError(ContainSubstring("no channel")))
		Expect(client.bodies).To(HaveLen(1))
	})

	DescribeTable(
		"fails the plan and stops at the destination that fails",
		func(change func(*terraform.Source)) {
			extra := newRecordedMessages()
			src := source(branch, bot)
			change(&src)

			Expect(report(src, extra)).To(MatchError(ContainSubstring("is down")))
			Expect(extra.messages).To(BeEmpty())
		},
		Entry("the client", func(src *terraform.Source) {
			src.GitLabAdapter = func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) {
				return nil, fmt.Errorf("gitlab is down")
			}
		}),
		Entry("the lookup", func(_ *terraform.Source) { client.err = fmt.Errorf("gitlab is down") }),
		Entry("the post", func(_ *terraform.Source) { posted.err = fmt.Errorf("slack is down") }),
	)

	It("tells the other destinations of an apply but not Slack when the plan left nothing to reply under", func() {
		extra := newRecordedMessages()
		reporting := terraform.NewReporting(source(branch, bot), extra)
		var ended time.Time

		Expect(reporting.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error {
			ended = time.Now()

			return fmt.Errorf("apply failed")
		})).To(MatchError("apply failed"))

		Expect(gitLabClients).To(BeZero())
		Expect(slackClients).To(BeZero())
		Expect(extra.messages).To(ConsistOf(And(
			HaveField("Kind", terraform.ApplyMessage),
			HaveField("Failed", true),
			HaveField("Finished", BeTemporally(">=", ended)),
		)))
	})
})
