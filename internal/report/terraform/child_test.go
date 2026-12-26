package terraform_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Child pipeline report", func() {
	const thread = "1503435956.000247"

	var (
		posted  *slackMessages
		client  *deployReports
		cwd     string
		trigger *clientgitlab.Bridge
		// the trigger jobs of the parent by page, the last of which has no next page.
		pages     [][]*clientgitlab.Bridge
		listed    []int64
		bridgeErr error
	)

	BeforeEach(func() {
		posted = newSlackMessages(thread)
		client = newDeployReports(&clientgitlab.BasicMergeRequest{IID: 5, State: "merged", TargetBranch: "main"})
		cwd = tests.TempDir()
		listed, bridgeErr = nil, nil

		// the push pipeline 41 of the merge commit started the child pipeline 42.
		trigger = &clientgitlab.Bridge{
			Name:               "infrastructure",
			Pipeline:           clientgitlab.PipelineInfo{ID: 41, ProjectID: 7, Source: "push", Ref: "main", SHA: "abc"},
			DownstreamPipeline: &clientgitlab.PipelineInfo{ID: 42, ProjectID: 7, Source: "parent_pipeline", Ref: "main", SHA: "abc"},
		}
		pages = [][]*clientgitlab.Bridge{{{Name: "lint", Pipeline: trigger.Pipeline}}, {trigger}}

		client.EXPECT().
			ListPipelineBridges(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				pipeline int64,
				opts *clientgitlab.ListJobsOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.Bridge, *clientgitlab.Response, error) {
				listed = append(listed, pipeline)
				if bridgeErr != nil || len(pages) == 0 {
					return nil, nil, bridgeErr
				}

				response := &clientgitlab.Response{}
				if int(opts.Page) < len(pages) {
					response.NextPage = opts.Page + 1
				}

				return pages[opts.Page-1], response, nil
			}).
			Maybe()
	})

	source := func(job string) terraform.Source {
		return terraform.Source{
			Read: func(_ context.Context, _ *Task) (terraform.Report, error) {
				return terraform.Report{Actions: []terraform.Action{{Action: "create", Resources: []terraform.Resource{{Name: "planned"}}}}}, nil
			},
			PlanOutput: "plan.json",
			Cwd:        cwd,
			MergeRequest: gitlab.MergeRequestReportConfig{
				Enabled: true, Token: "glpat-secret", ProjectId: "group/project", Branch: "main", DefaultBranch: "main",
			},
			Slack: slack.Config{
				Enabled: true, Token: "xoxb-secret", Channel: "C1", RefProtected: true,
				PipelineSource: "parent_pipeline", ParentPipelineId: "41",
			},
			GitLabAdapter:  func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) { return client, nil },
			SlackAdapter:   func(_ slack.Config) (slack.Adapter, error) { return posted, nil },
			Discriminators: func() []string { return []string{"production"} },
			Labels:         terraform.Labels{Apply: "Pulumi up"},
			Metadata:       terraform.Metadata{Target: "production", JobName: job, PipelineId: "42", CommitSha: "abc"},
		}
	}

	plan := func(src terraform.Source) error {
		reporting := terraform.NewReporting(src)

		return terraform.ReportTask(NewTaskList(tests.NewPlumber().Plumber), &reporting).Run(context.Background())
	}

	apply := func() {
		GinkgoHelper()
		posted.messages, listed, client.replies = nil, nil, nil
		reporting := terraform.NewReporting(source("deploy"))

		Expect(reporting.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error { return nil })).To(Succeed())
	}

	It("posts the plan and replies under it once a trigger job of the push pipeline confirms the child", func() {
		Expect(plan(source("plan"))).To(Succeed())

		Expect(posted.messages).To(HaveExactElements(HaveField("ThreadTS", ""), HaveField("ThreadTS", thread)))
		Expect(listed).To(Equal([]int64{41, 41}), "pages through the trigger jobs of the parent")
		Expect(client.bodies).To(HaveKey(int64(5)))

		apply()

		Expect(posted.messages).To(ConsistOf(HaveField("UpdateTS", thread), HaveField("ThreadTS", thread)))
		Expect(listed).To(Equal([]int64{41, 41}))
		Expect(client.replies).To(HaveLen(1))
	})

	DescribeTable(
		"keeps the plan in GitLab and its handoff when GitLab does not confirm the parent",
		func(change func(src *terraform.Source)) {
			src := source("plan")
			change(&src)

			Expect(plan(src)).To(Succeed())

			Expect(posted.messages).To(BeEmpty())
			Expect(client.bodies).To(HaveKey(int64(5)))
			Expect(os.ReadFile(filepath.Join(cwd, "plan.json.report.json"))).To(SatisfyAll(
				ContainSubstring(`"discussions"`),
				Not(ContainSubstring(`"slack"`)),
			))

			apply()

			Expect(posted.messages).To(BeEmpty())
			Expect(client.replies).To(HaveLen(1))
		},
		Entry("a scheduled parent", func(_ *terraform.Source) { trigger.Pipeline.Source = "schedule" }),
		Entry("a parent run from the web", func(_ *terraform.Source) { trigger.Pipeline.Source = "web" }),
		Entry("a merge request parent", func(_ *terraform.Source) { trigger.Pipeline.Source = "merge_request_event" }),
		Entry("a parent that is a child itself", func(_ *terraform.Source) { trigger.Pipeline.Source = "parent_pipeline" }),
		Entry("a parent of another branch", func(_ *terraform.Source) { trigger.Pipeline.Ref = "feature" }),
		Entry("a parent of another commit", func(_ *terraform.Source) { trigger.Pipeline.SHA = "def" }),
		Entry("another parent", func(_ *terraform.Source) { trigger.Pipeline.ID = 40 }),
		Entry("a trigger job of a tag", func(_ *terraform.Source) { trigger.Tag = true }),
		Entry("a child of another project", func(_ *terraform.Source) { trigger.DownstreamPipeline.ProjectID = 8 }),
		Entry("another child", func(_ *terraform.Source) { trigger.DownstreamPipeline.ID = 43 }),
		Entry("a multi-project downstream", func(_ *terraform.Source) { trigger.DownstreamPipeline.Source = "pipeline" }),
		Entry("a child of another commit", func(_ *terraform.Source) { trigger.DownstreamPipeline.SHA = "def" }),
		Entry("a child of another branch", func(_ *terraform.Source) { trigger.DownstreamPipeline.Ref = "feature" }),
		Entry("a parent that started no child", func(_ *terraform.Source) { pages = nil }),
		Entry("a parent named as its own child", func(src *terraform.Source) { src.Slack.ParentPipelineId = "42" }),
		Entry("a parent id that is not a number", func(src *terraform.Source) { src.Slack.ParentPipelineId = "41; drop" }),
	)

	DescribeTable(
		"never asks for the lineage of a child that is not told of",
		func(change func(src *terraform.Source)) {
			src := source("plan")
			change(&src)

			Expect(plan(src)).To(Succeed())

			Expect(posted.messages).To(BeEmpty())
			Expect(listed).To(BeEmpty())
		},
		Entry("a direct push", func(_ *terraform.Source) { client.merged = nil }),
		Entry("a child without its parent", func(src *terraform.Source) { src.Slack.ParentPipelineId = "" }),
		Entry("a child without its own pipeline", func(src *terraform.Source) { src.Metadata.PipelineId = "" }),
		Entry("an unprotected branch", func(src *terraform.Source) { src.Slack.RefProtected = false }),
		Entry("a scheduled pipeline that names a parent", func(src *terraform.Source) { src.Slack.PipelineSource = "schedule" }),
	)

	It("posts for a push pipeline without asking for a parent", func() {
		src := source("plan")
		src.Slack.PipelineSource, src.Slack.ParentPipelineId = "push", ""

		Expect(plan(src)).To(Succeed())

		Expect(posted.messages).To(HaveLen(2))
		Expect(listed).To(BeEmpty())
	})

	It("fails the plan when GitLab can not be asked about the parent", func() {
		bridgeErr = fmt.Errorf("gitlab is down")

		Expect(plan(source("plan"))).To(MatchError(ContainSubstring("gitlab is down")))
		Expect(posted.messages).To(BeEmpty())
	})
})
