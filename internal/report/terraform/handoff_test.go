package terraform_test

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Report handoff", func() {
	const (
		thread = "1503435956.000247"
		failed = "Failed, so the plan may be applied only in part."
	)

	var (
		posted        *slackMessages
		client        *deployReports
		cwd           string
		path          string
		gitLabClients int
		slackClients  int
	)

	BeforeEach(func() {
		posted = newSlackMessages(thread)
		client = newDeployReports(&clientgitlab.BasicMergeRequest{IID: 5, State: "merged", TargetBranch: "main"})
		cwd = tests.TempDir()
		path = filepath.Join(cwd, "plan.json.report.json")
		gitLabClients, slackClients = 0, 0
	})

	source := func(job string) terraform.Source {
		return terraform.Source{
			Read: func(_ context.Context, _ *Task) (terraform.Report, error) {
				return terraform.Report{
					Title:   "Pulumi preview report",
					Actions: []terraform.Action{{Action: "create", Resources: []terraform.Resource{{Name: "planned-resource"}}}},
				}, nil
			},
			PlanOutput: "plan.json",
			Cwd:        cwd,
			MergeRequest: gitlab.MergeRequestReportConfig{
				Enabled:       true,
				Token:         "glpat-secret",
				ProjectId:     "group/project",
				Branch:        "main",
				DefaultBranch: "main",
			},
			Slack: slack.Config{Enabled: true, Token: "xoxb-secret", Channel: "C1", PipelineSource: "push", RefProtected: true},
			GitLabAdapter: func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) {
				gitLabClients++

				return client, nil
			},
			SlackAdapter: func(_ slack.Config) (slack.Adapter, error) {
				slackClients++

				return posted, nil
			},
			Discriminators: func() []string { return []string{"production"} },
			Labels:         terraform.Labels{Target: "Stack", Apply: "Pulumi up"},
			Metadata: terraform.Metadata{
				Target:     "production",
				JobName:    job,
				JobUrl:     "https://gitlab.test/-/jobs/" + job,
				PipelineId: "42",
				CommitSha:  "abc",
			},
		}
	}

	plan := func(src terraform.Source) {
		GinkgoHelper()
		reporting := terraform.NewReporting(src)

		Expect(terraform.ReportTask(NewTaskList(tests.NewPlumber().Plumber), &reporting).Run(context.Background())).To(Succeed())
	}

	// forgets what the plan posted, so a spec reads the replies of the apply alone.
	apply := func(src terraform.Source, result error) {
		GinkgoHelper()
		posted.messages, client.commits = nil, nil
		clear(client.bodies)
		gitLabClients, slackClients = 0, 0
		reporting := terraform.NewReporting(src)
		applies := 0

		err := reporting.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error {
			applies++

			return result
		})

		if result == nil {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(BeIdenticalTo(result))
		}
		Expect(applies).To(Equal(1))
	}

	DescribeTable(
		"replies under the plan of the other job on both outputs",
		func(result error, note string, outcome string) {
			plan(source("plan"))
			apply(source("deploy"), result)

			Expect(posted.messages).To(HaveLen(1))
			finished := regexp.MustCompile(`\d{8} \d{2}:\d{2}:\d{2} UTC`).FindString(posted.messages[0].Note)
			Expect(time.Parse("20060102 15:04:05 UTC", finished)).To(BeTemporally("~", time.Now(), time.Minute))
			told := fmt.Sprintf("%s Finished at %s.", note, finished)

			Expect(client.replies).To(Equal([]deployReply{{
				MergeRequest: 5,
				Discussion:   fmt.Sprintf("%040x", 5),
				Body: fmt.Sprintf(
					"**Pulumi up %s on `main` for `production`**\n\n%s Job: [`deploy`](https://gitlab.test/-/jobs/deploy)",
					outcome, told,
				),
			}}))
			Expect(posted.messages).To(Equal([]slack.Message{{
				Title:    fmt.Sprintf("Pulumi up %s · group/project", outcome),
				Context:  "Branch: main · Stack: production",
				Note:     told,
				Job:      slack.Link{Label: "deploy", URL: "https://gitlab.test/-/jobs/deploy"},
				ThreadTS: thread,
				Failed:   result != nil,
			}}))
			Expect(client.bodies).To(BeEmpty())
			Expect(client.commits).To(Equal([]string{"abc"}))
			Expect(gitLabClients).To(Equal(1))
			Expect(slackClients).To(Equal(1))
		},
		Entry("once it applied", nil, "Applied.", "succeeded"),
		Entry("once it failed", errors.New("secret failure"), failed, "failed"),
	)

	It("replies under the preview once the plan after the merge took its place", func() {
		preview := source("plan")
		preview.MergeRequest.MergeRequestIid = 5
		preview.MergeRequest.Branch = "feature"
		reporting := terraform.NewReporting(preview)
		Expect(terraform.ReportTask(NewTaskList(tests.NewPlumber().Plumber), &reporting).Run(context.Background())).To(Succeed())
		Expect(client.bodies[5]).To(HavePrefix("## Pulumi preview report"))
		Expect(path).NotTo(BeAnExistingFile())

		plan(source("plan"))
		Expect(client.bodies[5]).To(HavePrefix("## Pulumi up planned on `main`"))
		apply(source("deploy"), nil)

		Expect(client.notes[5]).To(HaveLen(1))
		Expect(client.replies).To(ConsistOf(HaveField("Discussion", fmt.Sprintf("%040x", client.notes[5][0].ID))))
	})

	It("leaves a reply for every attempt", func() {
		plan(source("plan"))

		apply(source("deploy"), errors.New("apply failed"))
		Expect(posted.messages).To(ConsistOf(HaveField("Failed", true)))

		apply(source("deploy"), nil)
		Expect(posted.messages).To(ConsistOf(HaveField("Failed", false)))

		Expect(client.replies).To(HaveExactElements(
			HaveField("Body", ContainSubstring("failed")),
			HaveField("Body", ContainSubstring("succeeded")),
		))
	})

	It("replies on every merge request but once on Slack", func() {
		client.merged = append(client.merged, &clientgitlab.BasicMergeRequest{IID: 6, State: "merged", TargetBranch: "main"})

		plan(source("plan"))
		apply(source("deploy"), nil)

		Expect(client.replies).To(ConsistOf(
			And(HaveField("MergeRequest", int64(5)), HaveField("Discussion", fmt.Sprintf("%040x", 5))),
			And(HaveField("MergeRequest", int64(6)), HaveField("Discussion", fmt.Sprintf("%040x", 6))),
		))
		Expect(posted.messages).To(HaveLen(1))
	})

	It("tells the merge requests GitLab names, whatever the handoff does", func() {
		plan(source("plan"))
		client.merged[0].IID = 6
		apply(source("deploy"), nil)

		Expect(client.replies).To(BeEmpty())
		Expect(client.bodies).To(HaveLen(1))
		Expect(client.bodies).To(HaveKeyWithValue(int64(6), ContainSubstring("| Status | Applied |")))
	})

	It("replies on Slack without the GitLab notes", func() {
		planned, deployed := source("plan"), source("deploy")
		planned.MergeRequest.Enabled, deployed.MergeRequest.Enabled = false, false

		plan(planned)
		apply(deployed, nil)

		Expect(client.notes).To(BeEmpty())
		Expect(client.replies).To(BeEmpty())
		Expect(posted.messages).To(ConsistOf(HaveField("ThreadTS", thread)))
		Expect(gitLabClients).To(Equal(1))
		Expect(client.commits).To(HaveLen(1))
	})

	It("replies in GitLab alone when the plan went through a webhook", func() {
		posted.thread = ""
		webhook := slack.Config{Enabled: true, WebhookUrl: "https://hooks.slack.test/services/secret", PipelineSource: "push", RefProtected: true}
		planned, deployed := source("plan"), source("deploy")
		planned.Slack, deployed.Slack = webhook, webhook

		plan(planned)
		Expect(posted.messages).To(HaveLen(1))
		apply(deployed, nil)

		Expect(client.replies).To(HaveLen(1))
		Expect(slackClients).To(BeZero())
	})

	DescribeTable(
		"stays off Slack on an apply that may not post there",
		func(change func(config *slack.Config)) {
			deployed := source("deploy")
			change(&deployed.Slack)

			plan(source("plan"))
			apply(deployed, nil)

			Expect(client.replies).To(HaveLen(1))
			Expect(slackClients).To(BeZero())
		},
		Entry("turned off", func(config *slack.Config) { config.Enabled = false }),
		Entry("another channel", func(config *slack.Config) { config.Channel = "C2" }),
		Entry("an unprotected branch", func(config *slack.Config) { config.RefProtected = false }),
		Entry("a scheduled pipeline", func(config *slack.Config) { config.PipelineSource = "schedule" }),
	)

	DescribeTable(
		"falls back to the note of the deploy when the handoff is not the one of the run",
		func(change func(src *terraform.Source)) {
			deployed := source("deploy")

			plan(source("plan"))
			change(&deployed)
			apply(deployed, errors.New("apply failed"))

			Expect(client.replies).To(BeEmpty())
			Expect(client.bodies).To(HaveLen(1))
			Expect(client.bodies[5]).To(ContainSubstring("| Status | " + strings.TrimSuffix(failed, ".") + " |"))
			Expect(slackClients).To(BeZero())
		},
		Entry("another project", func(src *terraform.Source) { src.MergeRequest.ProjectId = "group/other" }),
		Entry("another pipeline", func(src *terraform.Source) { src.Metadata.PipelineId = "43" }),
		Entry("another commit", func(src *terraform.Source) { src.Metadata.CommitSha = "def" }),
		Entry("another target", func(src *terraform.Source) { src.Metadata.Target = "staging" }),
		Entry("no saved plan", func(src *terraform.Source) { src.PlanOutput = "" }),
		Entry("no handoff", func(_ *terraform.Source) { Expect(os.Remove(path)).To(Succeed()) }),
	)

	DescribeTable(
		"falls back to the note of the deploy when the handoff was tampered with",
		func(change func(body string) string) {
			plan(source("plan"))
			body, err := os.ReadFile(path)
			Expect(err).NotTo(HaveOccurred())
			changed := change(string(body))
			Expect(changed).NotTo(Equal(string(body)))
			Expect(os.WriteFile(path, []byte(changed), 0o600)).To(Succeed())

			apply(source("deploy"), nil)

			Expect(client.replies).To(BeEmpty())
			Expect(client.bodies).To(HaveLen(1))
			Expect(slackClients).To(BeZero())
		},
		Entry("not JSON", func(_ string) string { return "{" }),
		Entry("a discussion that is a path", func(body string) string {
			return strings.Replace(body, fmt.Sprintf("%040x", 5), "../../notes", 1)
		}),
		Entry("a merge request that is none", func(body string) string { return strings.Replace(body, `"5":`, `"-5":`, 1) }),
		Entry("a thread that is no timestamp", func(body string) string { return strings.Replace(body, thread, "latest", 1) }),
		Entry("a thread without its channel", func(body string) string { return strings.Replace(body, `"C1"`, `""`, 1) }),
		Entry("more than a handoff holds", func(body string) string { return body + strings.Repeat(" ", 1<<16) }),
	)

	It("does not read a handoff through a symlink", func() {
		plan(source("plan"))
		target := filepath.Join(cwd, "elsewhere.json")
		Expect(os.Rename(path, target)).To(Succeed())
		Expect(os.Symlink(target, path)).To(Succeed())

		apply(source("deploy"), nil)

		Expect(client.replies).To(BeEmpty())
		Expect(slackClients).To(BeZero())
	})

	It("replaces a symlink and leaves what it points at alone", func() {
		target := filepath.Join(cwd, "elsewhere.json")
		Expect(os.WriteFile(target, []byte("kept"), 0o600)).To(Succeed())
		Expect(os.Symlink(target, path)).To(Succeed())

		plan(source("plan"))
		apply(source("deploy"), nil)

		Expect(os.ReadFile(target)).To(BeEquivalentTo("kept"))
		Expect(client.replies).To(HaveLen(1))
	})

	It("holds the run and what to reply under alone", func() {
		plan(source("plan"))

		body, err := os.ReadFile(path)
		Expect(err).NotTo(HaveOccurred())
		var held map[string]any
		Expect(json.Unmarshal(body, &held)).To(Succeed())
		Expect(held).To(Equal(map[string]any{
			"run":         map[string]any{"project": "group/project", "pipeline": "42", "commit": "abc", "target": "production"},
			"discussions": map[string]any{"5": fmt.Sprintf("%040x", 5)},
			"slack":       map[string]any{"channel": "C1", "thread": thread},
		}))
	})

	It("drops the handoff of an earlier attempt once nobody is told of the plan", func() {
		plan(source("plan"))
		Expect(path).To(BeARegularFile())

		client.merged = nil
		plan(source("plan"))

		Expect(path).NotTo(BeAnExistingFile())
	})

	It("keeps a plan that was told but could not leave its handoff", func() {
		src := source("plan")
		src.Cwd = filepath.Join(cwd, "missing")

		plan(src)

		Expect(client.bodies).To(HaveLen(1))
		Expect(posted.messages).To(HaveLen(1))
	})

	It("replies on Slack when GitLab refuses the reply", func() {
		plan(source("plan"))
		client.noteErr = errors.New("gitlab is down")
		apply(source("deploy"), errors.New("apply failed"))

		Expect(client.replies).To(BeEmpty())
		Expect(posted.messages).To(ConsistOf(HaveField("ThreadTS", thread)))
	})

	It("replies in GitLab when Slack refuses the reply", func() {
		plan(source("plan"))
		posted.err = errors.New("slack is down")
		apply(source("deploy"), errors.New("apply failed"))

		Expect(client.replies).To(HaveLen(1))
	})
})
