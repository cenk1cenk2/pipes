package terraform_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	mockgitlab "gitlab.kilic.dev/devops/pipes/internal/test/mocks/gitlab"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

type deployReply struct {
	MergeRequest int64
	Discussion   string
	Body         string
}

// keeps the notes and the replies per merge request, so a spec reads what each one was
// told, and answers the merge requests of the commit and the jobs of the pipeline through
// the generated mock.
type deployReports struct {
	*mockgitlab.MockReportAdapter

	notes map[int64][]*clientgitlab.Note
	// the note written last on every merge request.
	bodies    map[int64]string
	replies   []deployReply
	merged    []*clientgitlab.BasicMergeRequest
	jobs      []*clientgitlab.Job
	commits   []string
	listings  int
	err       error
	noteErr   error
	updateErr error
}

func newDeployReports(merged ...*clientgitlab.BasicMergeRequest) *deployReports {
	f := &deployReports{
		MockReportAdapter: mockgitlab.NewMockReportAdapter(GinkgoT()),
		notes:             map[int64][]*clientgitlab.Note{},
		bodies:            map[int64]string{},
		merged:            merged,
	}

	f.EXPECT().
		ListMergeRequestDiscussions(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			mergeRequest int64,
			_ *clientgitlab.ListMergeRequestDiscussionsOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) ([]*clientgitlab.Discussion, *clientgitlab.Response, error) {
			discussions := []*clientgitlab.Discussion{}
			for _, note := range f.notes[mergeRequest] {
				discussions = append(discussions, &clientgitlab.Discussion{
					ID:             fmt.Sprintf("%040x", note.ID),
					IndividualNote: true,
					Notes:          []*clientgitlab.Note{note},
				})
			}

			return discussions, nil, nil
		}).
		Maybe()

	f.EXPECT().
		AddMergeRequestDiscussionNote(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			mergeRequest int64,
			discussion string,
			opt *clientgitlab.AddMergeRequestDiscussionNoteOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) (*clientgitlab.Note, *clientgitlab.Response, error) {
			if f.noteErr != nil {
				return nil, nil, f.noteErr
			}

			f.replies = append(f.replies, deployReply{MergeRequest: mergeRequest, Discussion: discussion, Body: *opt.Body})

			return &clientgitlab.Note{ID: 100 + int64(len(f.replies))}, nil, nil
		}).
		Maybe()

	f.EXPECT().
		ListMergeRequestNotes(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			mergeRequest int64,
			_ *clientgitlab.ListMergeRequestNotesOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) ([]*clientgitlab.Note, *clientgitlab.Response, error) {
			return f.notes[mergeRequest], nil, nil
		}).
		Maybe()

	f.EXPECT().
		CreateMergeRequestNote(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			mergeRequest int64,
			opt *clientgitlab.CreateMergeRequestNoteOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) (*clientgitlab.Note, *clientgitlab.Response, error) {
			if f.noteErr != nil {
				return nil, nil, f.noteErr
			}

			// the first note of a merge request goes by its iid.
			note := &clientgitlab.Note{ID: mergeRequest + 1000*int64(len(f.notes[mergeRequest])), Body: *opt.Body}
			f.notes[mergeRequest] = append(f.notes[mergeRequest], note)
			f.bodies[mergeRequest] = note.Body

			return note, nil, nil
		}).
		Maybe()

	f.EXPECT().
		UpdateMergeRequestNote(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			mergeRequest int64,
			id int64,
			opt *clientgitlab.UpdateMergeRequestNoteOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) (*clientgitlab.Note, *clientgitlab.Response, error) {
			if f.updateErr != nil {
				return nil, nil, f.updateErr
			}

			index := slices.IndexFunc(f.notes[mergeRequest], func(note *clientgitlab.Note) bool { return note.ID == id })
			Expect(index).To(BeNumerically(">=", 0), "only a listed note can be updated")

			note := f.notes[mergeRequest][index]
			note.Body = *opt.Body
			f.bodies[mergeRequest] = note.Body

			return note, nil, nil
		}).
		Maybe()

	f.EXPECT().
		ListMergeRequestsByCommit(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			sha string,
			_ ...clientgitlab.RequestOptionFunc,
		) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
			f.commits = append(f.commits, sha)

			return f.merged, &clientgitlab.Response{}, f.err
		}).
		Maybe()

	f.EXPECT().
		ListPipelineJobs(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ any,
			_ int64,
			_ *clientgitlab.ListJobsOptions,
			_ ...clientgitlab.RequestOptionFunc,
		) ([]*clientgitlab.Job, *clientgitlab.Response, error) {
			f.listings++

			return f.jobs, &clientgitlab.Response{}, nil
		}).
		Maybe()

	return f
}

var _ = Describe("Deploy report", func() {
	var client *deployReports

	BeforeEach(func() {
		// only the one merged into the default branch brought the commit in.
		client = newDeployReports(
			&clientgitlab.BasicMergeRequest{IID: 5, State: "merged", SourceBranch: "feature", TargetBranch: "main"},
			&clientgitlab.BasicMergeRequest{IID: 8, State: "merged", SourceBranch: "feature", TargetBranch: "next"},
			&clientgitlab.BasicMergeRequest{IID: 9, State: "opened", SourceBranch: "other", TargetBranch: "main"},
		)
		client.jobs = []*clientgitlab.Job{
			{Name: "plan", WebURL: "https://gitlab.test/-/jobs/1"},
			{Name: "deploy", WebURL: "https://gitlab.test/-/jobs/2"},
		}
	})

	source := func(job string) terraform.Source {
		return terraform.Source{
			Read: func(_ context.Context, _ *Task) (terraform.Report, error) {
				return terraform.Report{
					Title:  "Pulumi preview report",
					Labels: terraform.Labels{Outputs: "Output properties"},
					Actions: []terraform.Action{
						{Action: "create", Resources: []terraform.Resource{{
							Name:    "aws:s3/bucket:Bucket/logs",
							Changes: []terraform.Change{{Name: "bucket", Action: terraform.ChangeCreate, After: `"logs"`}},
						}}},
						{Action: "delete", Resources: []terraform.Resource{{Name: "gitlab:index/project:Project/legacy", Detail: "retain on delete"}}},
					},
				}, nil
			},
			MergeRequest: gitlab.MergeRequestReportConfig{
				Enabled:       true,
				Token:         "glpat-report",
				ApiUrl:        "https://gitlab.test/api/v4",
				ProjectId:     "group/project",
				Branch:        "main",
				DefaultBranch: "main",
				PlanJob:       "plan",
				DeployJob:     "deploy",
			},
			GitLabAdapter:  func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) { return client, nil },
			Discriminators: func() []string { return []string{"production"} },
			Labels:         terraform.Labels{Target: "Stack", Apply: "Pulumi up"},
			Metadata: terraform.Metadata{
				Target:      "production",
				JobName:     job,
				JobUrl:      "https://gitlab.test/-/jobs/" + map[string]string{"plan": "1", "deploy": "2"}[job],
				PipelineId:  "42",
				PipelineUrl: "https://gitlab.test/-/pipelines/42",
				CommitSha:   "abc",
			},
		}
	}

	plan := func(src terraform.Source) error {
		reporting := terraform.NewReporting(src)

		return terraform.ReportTask(NewTaskList(tests.NewPlumber().Plumber), &reporting).Run(context.Background())
	}

	It("leaves the counts of the plan on the merge request merged into the commit and threads the whole plan under them", func() {
		Expect(plan(source("plan"))).To(Succeed())

		metadata := "## Pulumi preview · group/project\n\n" +
			"### Metadata\n\n" +
			"| Field | Value |\n| --- | --- |\n" +
			"| Branch | `main` |\n" +
			"| Stack | `production` |\n" +
			"| Plan job | [`plan`](https://gitlab.test/-/jobs/1) |\n" +
			"| Deploy job | [`deploy`](https://gitlab.test/-/jobs/2) |\n" +
			"| Pipeline | [42](https://gitlab.test/-/pipelines/42) |\n" +
			"| Commit | `abc` |\n" +
			"| Report time | "
		summary := "\n\n### Summary\n\n" +
			"| Action | Resources | Output properties |\n| --- | ---: | ---: |\n" +
			"| `+ create` | 1 | 0 |\n" +
			"| `- delete` | 1 | 0 |\n" +
			"\nTotal planned actions: 2."

		Expect(client.commits).To(Equal([]string{"abc"}))
		Expect(client.bodies).To(HaveLen(1))
		Expect(client.bodies[5]).To(MatchRegexp(`\| Report time \| ` + "`" + `\d{8} \d{2}:\d{2}:\d{2} UTC` + "`" + ` \|\n`))
		Expect(client.bodies[5]).To(HavePrefix(metadata))
		Expect(client.bodies[5]).To(HaveSuffix("**Status: Planned**. [See the thread](#note_101) for details." + summary +
			"\n\n<!-- gitlab-pipes:deployment:3432 -->" +
			"\n\n<!-- gitlab-pipes:mr-report:plan:production -->"))
		Expect(client.bodies[5]).NotTo(ContainSubstring("aws:s3/bucket:Bucket/logs"))

		Expect(client.replies).To(HaveLen(1))
		details := client.replies[0]
		Expect(details.MergeRequest).To(Equal(int64(5)))
		Expect(details.Discussion).To(Equal(fmt.Sprintf("%040x", 5)))
		Expect(details.Body).To(HavePrefix("**Deployment plan** · <code>main</code>\n\n## Pulumi preview · group/project"))
		Expect(details.Body).NotTo(ContainSubstring("See the thread"))
		Expect(details.Body).To(ContainSubstring("**Status: Planned**" + summary + "\n\n" +
			"#### `+ create` (1)\n\n- [`aws:s3/bucket:Bucket/logs`](#pipes-plan-production-deploy-42-abc-create-1)\n\n" +
			"#### `- delete` (1)\n\n- [`gitlab:index/project:Project/legacy`](#pipes-plan-production-deploy-42-abc-delete-2) (retain on delete)\n",
		))
		Expect(details.Body).To(ContainSubstring(`<a name="pipes-plan-production-deploy-42-abc-create-1"></a>`))
		Expect(details.Body).NotTo(ContainSubstring("gitlab-pipes:"))
	})

	It("names every field of the metadata once when the plan and the job both know it", func() {
		src := source("plan")
		read := src.Read
		src.Read = func(ctx context.Context, t *Task) (terraform.Report, error) {
			report, err := read(ctx, t)
			report.Labels = terraform.Labels{Target: "Stack", Outputs: "Output properties", ToolVersion: "Pulumi version"}
			report.Metadata = terraform.Metadata{
				Target:         "production",
				Cwd:            "infra",
				JobName:        "plan",
				JobUrl:         "https://gitlab.test/-/jobs/1",
				PipelineId:     "42",
				PipelineUrl:    "https://gitlab.test/-/pipelines/42",
				CommitSha:      "abcdef0123",
				CommitShortSha: "abc",
				ToolVersion:    "v3.0.0",
				PlanTime:       "2026-05-31T14:00:00+02:00",
			}
			report.Actions[0].Resources[0].Changes = append(report.Actions[0].Resources[0].Changes,
				terraform.Change{Name: "token", Action: terraform.ChangeCreate, After: "[secret]"})

			return report, err
		}

		Expect(plan(src)).To(Succeed())

		body := client.bodies[5]
		Expect(body).To(HavePrefix(
			"## Pulumi preview · group/project\n\n" +
				"### Metadata\n\n" +
				"| Field | Value |\n| --- | --- |\n" +
				"| Branch | `main` |\n" +
				"| Stack | `production` |\n" +
				"| Working directory | `infra` |\n" +
				"| Plan job | [`plan`](https://gitlab.test/-/jobs/1) |\n" +
				"| Deploy job | [`deploy`](https://gitlab.test/-/jobs/2) |\n" +
				"| Pipeline | [42](https://gitlab.test/-/pipelines/42) |\n" +
				"| Commit | `abc` |\n" +
				"| Pulumi version | `v3.0.0` |\n" +
				"| Plan time | `20260531 12:00:00 UTC` |\n" +
				"\n**Status: Planned**. [See the thread](#note_101) for details.\n" +
				"\n### Summary\n",
		))
		Expect(regexp.MustCompile(`(?m)^## `).FindAllString(body, -1)).To(HaveLen(1))
		Expect(strings.Count(body, "| Field | Value |")).To(Equal(1))
		for _, field := range []string{"| Stack |", "| Pipeline |", "| Commit |", "| Plan job |", "| Deploy job |", "| Branch |"} {
			Expect(strings.Count(body, field)).To(Equal(1), field)
		}
		Expect(body).NotTo(ContainSubstring("| Job |"))
		Expect(body).NotTo(ContainSubstring("This report carries"))
		Expect(body).NotTo(ContainSubstring("Pulumi preview report"))
		Expect(body).NotTo(ContainSubstring(`+ token: [secret]`))
		Expect(client.replies).To(ConsistOf(HaveField("Body", ContainSubstring(`+ token: [secret]`))))
	})

	DescribeTable("takes the place of the note the merge request already has",
		func(identifier string, marker string) {
			client.notes[5] = []*clientgitlab.Note{
				{ID: 70, Body: "a comment"},
				{ID: 71, Body: "the preview\n\n<!-- gitlab-pipes:mr-report:" + marker + " -->"},
			}
			src := source("plan")
			src.MergeRequest.Identifier = identifier

			Expect(plan(src)).To(Succeed())

			Expect(client.notes[5]).To(HaveExactElements(
				HaveField("Body", "a comment"),
				And(HaveField("ID", int64(71)), HaveField("Body", HavePrefix("## Pulumi preview · group/project"))),
			))
		},
		Entry("the preview", "", "plan:production"),
		Entry("the preview under its own identifier", "custom", "custom"),
		Entry("the plan of the default branch under its earlier marker", "", "plan:production:deploy-planned"),
		Entry("the preview under the marker of the job alone", "", "plan"),
	)

	It("links the pipeline once the deploy job is not in it", func() {
		client.jobs = nil

		Expect(plan(source("plan"))).To(Succeed())

		Expect(client.bodies[5]).To(ContainSubstring(
			"| Deploy job | In [pipeline #42](https://gitlab.test/-/pipelines/42) |\n",
		))
	})

	DescribeTable("leaves the merge requests alone outside a pipeline of the default branch",
		func(change func(src *terraform.Source)) {
			src := source("plan")
			change(&src)

			Expect(plan(src)).To(Succeed())

			Expect(client.commits).To(BeEmpty())
			Expect(client.bodies).To(BeEmpty())
		},
		Entry("another branch", func(src *terraform.Source) { src.MergeRequest.Branch = "feature" }),
		Entry("a tag", func(src *terraform.Source) { src.MergeRequest.Branch = "" }),
		Entry("the report disabled", func(src *terraform.Source) { src.MergeRequest.Enabled = false }),
	)

	Describe("apply", func() {
		apply := func(src terraform.Source, err error) error {
			reporting := terraform.NewReporting(src)

			return reporting.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error { return err })
		}

		It("reports the deploy with the summary of the plan it applied", func() {
			Expect(apply(source("deploy"), nil)).To(Succeed())

			Expect(client.bodies).To(HaveLen(1))
			Expect(client.bodies[5]).To(MatchRegexp(`\| Finished at \| \d{8} \d{2}:\d{2}:\d{2} UTC \|\n`))
			Expect(client.bodies[5]).To(HavePrefix(
				"## Pulumi up succeeded · group/project\n\n" +
					"| Field | Value |\n| --- | --- |\n" +
					"| Finished at | ",
			))
			Expect(client.bodies[5]).To(HaveSuffix(
				" UTC |\n" +
					"| Branch | `main` |\n" +
					"| Stack | `production` |\n" +
					"| Plan job | [`plan`](https://gitlab.test/-/jobs/1) |\n" +
					"| Deploy job | [`deploy`](https://gitlab.test/-/jobs/2) |\n" +
					"| Pipeline | [pipeline #42](https://gitlab.test/-/pipelines/42) |\n" +
					"| Commit | `abc` |\n" +
					"\n**Status: Applied**\n" +
					"\n### Summary\n\n" +
					"| Action | Resources | Output properties |\n| --- | ---: | ---: |\n" +
					"| `+ create` | 1 | 0 |\n" +
					"| `- delete` | 1 | 0 |\n" +
					"\nTotal planned actions: 2.\n\n" +
					"- `+ create`: `aws:s3/bucket:Bucket/logs`\n" +
					"- `- delete`: `gitlab:index/project:Project/legacy` (retain on delete)\n" +
					"\n<!-- gitlab-pipes:mr-report:deploy:production:deploy -->",
			))
		})

		// a Pulumi plan is compared against the stack state, which the apply changes.
		It("reads the plan before it applies it", func() {
			src := source("deploy")
			applied := false
			read := src.Read
			src.Read = func(ctx context.Context, t *Task) (terraform.Report, error) {
				Expect(applied).To(BeFalse())

				return read(ctx, t)
			}

			reporting := terraform.NewReporting(src)

			Expect(reporting.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error {
				applied = true

				return nil
			})).To(Succeed())
			Expect(client.bodies[5]).To(ContainSubstring("`aws:s3/bucket:Bucket/logs`"))
		})

		It("reports the deploy without its summary once the plan is not readable", func() {
			src := source("deploy")
			src.Read = func(_ context.Context, _ *Task) (terraform.Report, error) {
				return terraform.Report{}, fmt.Errorf("no plan")
			}

			Expect(apply(src, nil)).To(Succeed())

			Expect(client.bodies[5]).To(ContainSubstring("**Status: Applied**\n"))
			Expect(client.bodies[5]).NotTo(ContainSubstring("### Summary"))
		})

		It("reports the failed deploy and fails with the apply", func() {
			Expect(apply(source("deploy"), fmt.Errorf("apply failed"))).To(MatchError("apply failed"))

			Expect(client.bodies[5]).To(HavePrefix("## Pulumi up failed · group/project\n"))
			Expect(client.bodies[5]).To(ContainSubstring("**Status: Failed, so the plan may be applied only in part**\n"))
		})

		DescribeTable("applies once and keeps its result whatever the report fails on",
			func(change func(src *terraform.Source)) {
				src := source("deploy")
				change(&src)
				reporting := terraform.NewReporting(src)

				for _, result := range []error{nil, fmt.Errorf("apply failed")} {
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
				Expect(client.bodies).To(BeEmpty())
			},
			Entry("the client", func(src *terraform.Source) {
				src.GitLabAdapter = func(_ gitlab.MergeRequestReportConfig) (gitlab.ReportAdapter, error) {
					return nil, fmt.Errorf("no client")
				}
			}),
			Entry("the lookup", func(_ *terraform.Source) { client.err = fmt.Errorf("gitlab is down") }),
			Entry("the note", func(_ *terraform.Source) { client.noteErr = fmt.Errorf("gitlab is down") }),
		)
	})
})
