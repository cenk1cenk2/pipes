package iac_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/markdown"
	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

var _ = Describe("Plan report", func() {
	const heading = "Example · group/project"

	var (
		logged  *bytes.Buffer
		cwd     string
		summary string
		handoff string
		reads   int
		clients int
	)

	BeforeEach(func() {
		logged = &bytes.Buffer{}
		cwd = tests.TempDir()
		summary = filepath.Join(cwd, "summary.json")
		handoff = filepath.Join(cwd, "plan.json.report.json")
		reads, clients = 0, 0
	})

	// a pipeline of the default branch that is told what to report by each spec.
	source := func(log bool, output string) iac.Source {
		return iac.Source{
			Read: func(_ context.Context, _ *Task) (iac.Report, error) {
				reads++

				return iac.Report{
					Title:   "Example report",
					Actions: []iac.Action{{Action: "create", Resources: []iac.Resource{{Name: "example"}}}},
				}, nil
			},
			Summary:       iac.Summarize,
			SummaryOutput: output,
			PlanOutput:    "plan.json",
			Cwd:           cwd,
			Log:           iac.LogConfig{Enabled: log, Markdown: markdown.Config{NoColor: "1"}},
			MergeRequest: gitlab.MergeRequestReportConfig{
				Token:         "fixture",
				ProjectId:     "group/project",
				Branch:        "main",
				DefaultBranch: "main",
			},
			Metadata: iac.Metadata{PipelineId: "42", CommitSha: "abc"},
			GitLabAdapter: func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) {
				clients++

				return nil, fmt.Errorf("gitlab is down")
			},
			SlackAdapter: func(_ slack.Config) (slack.Adapter, error) {
				clients++

				return nil, fmt.Errorf("slack is down")
			},
			Discriminators: func() []string { return nil },
		}
	}

	tasks := func() *TaskList {
		app := tests.NewPlumber().Plumber
		app.SetLoggerOutput(logged)

		return NewTaskList(app)
	}

	report := func(src iac.Source, destinations ...iac.Destination) error {
		reporting := iac.NewReporting(src, destinations...)

		return iac.ReportTask(tasks(), &reporting).Run(context.Background())
	}

	DescribeTable(
		"tells the job log and the summary file on their own, without a client or a handoff",
		func(log bool, output string, expected int) {
			Expect(os.WriteFile(handoff, []byte("kept"), 0o600)).To(Succeed())

			Expect(report(source(log, output))).To(Succeed())

			Expect(reads).To(Equal(expected))
			Expect(strings.Count(logged.String(), heading)).To(Equal(map[bool]int{true: 1}[log]))
			if output == "" {
				Expect(summary).NotTo(BeAnExistingFile())
			} else {
				Expect(os.ReadFile(summary)).To(MatchJSON(`{"create": 1, "update": 0, "delete": 0}`))
			}
			Expect(clients).To(BeZero())
			Expect(os.ReadFile(handoff)).To(BeEquivalentTo("kept"))
		},
		Entry("neither", false, "", 0),
		Entry("the log alone", true, "", 1),
		Entry("the file alone", false, "summary.json", 1),
		Entry("both", true, "summary.json", 1),
	)

	It("shows the source branch and parent path in the job log without changing the shared plan", func() {
		src := source(true, "")
		src.MergeRequest.SourceBranch = "fix/branch-rules"
		src.MergeRequest.Branch = ""
		src.MergeRequest.MergeRequestIid = 5
		parents := []iac.Parent{{Key: "urn:pulumi:prod::infra::kilic:gitlab:Project::pipes", Name: "kilic:gitlab:Project/pipes"}}
		src.Read = func(_ context.Context, _ *Task) (iac.Report, error) {
			return iac.Report{Title: "Pulumi preview report", Actions: []iac.Action{{
				Action: "create", Resources: []iac.Resource{{
					Name:    "gitlab:index:BranchProtection/release",
					Id:      "urn:pulumi:prod::infra::kilic:gitlab:Project$gitlab:index:BranchProtection::release",
					Parents: parents,
				}},
			}}}, nil
		}

		Expect(report(src)).To(Succeed())
		Expect(logged.String()).To(And(
			ContainSubstring("fix/branch-rules"),
			ContainSubstring("Project/pipes / BranchProtection/release"),
			Not(ContainSubstring("urn:pulumi:")),
			Not(ContainSubstring("See the thread")),
		))
		Expect(parents[0].Name).To(Equal("kilic:gitlab:Project/pipes"))
	})

	It("writes the summary file to an absolute path as it is", func() {
		src := source(false, summary)
		src.Cwd = filepath.Join(cwd, "missing")

		Expect(report(src)).To(Succeed())

		Expect(summary).To(BeAnExistingFile())
	})

	It("tells every destination from one read, the job first", func() {
		told := newRecordedMessages()
		src := source(true, "summary.json")
		src.MergeRequest.Enabled = true

		Expect(report(src, told)).To(MatchError("gitlab is down"))

		Expect(reads).To(Equal(1))
		Expect(logged.String()).To(ContainSubstring(heading))
		Expect(summary).To(BeAnExistingFile())
		Expect(clients).To(Equal(1))
		Expect(told.messages).To(BeEmpty())
	})

	It("reaches for nothing remote once the summary file can not be written", func() {
		src := source(true, filepath.Join("missing", "summary.json"))
		src.MergeRequest.Enabled = true

		Expect(report(src)).To(MatchError(ContainSubstring("write plan summary")))

		Expect(logged.String()).To(ContainSubstring(heading))
		Expect(clients).To(BeZero())
	})

	It("tells nobody when the plan cannot be read", func() {
		told := newRecordedMessages()
		src := source(true, "summary.json")
		src.Read = func(_ context.Context, _ *Task) (iac.Report, error) {
			return iac.Report{}, fmt.Errorf("no plan")
		}

		Expect(report(src, told)).To(MatchError("no plan"))

		Expect(summary).NotTo(BeAnExistingFile())
		Expect(told.messages).To(BeEmpty())
	})

	DescribeTable(
		"leaves the job log and the summary file out of an apply",
		func(expected int) {
			destinations := []iac.Destination{}
			if expected > 0 {
				destinations = append(destinations, newRecordedMessages())
			}
			reporting := iac.NewReporting(source(true, "summary.json"), destinations...)

			Expect(reporting.Apply(context.Background(), tasks().CreateTask("apply"), func(_ context.Context) error {
				Expect(reads).To(Equal(expected))

				return nil
			})).To(Succeed())

			Expect(reads).To(Equal(expected))
			Expect(logged.String()).NotTo(ContainSubstring(heading))
			Expect(summary).NotTo(BeAnExistingFile())
		},
		Entry("that nobody is told of", 0),
		Entry("that another destination is told of", 1),
	)
})
