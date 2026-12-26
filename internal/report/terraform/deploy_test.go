package terraform

import (
	"context"
	"fmt"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

// keeps the notes per merge request, so a spec reads what each one was told.
type deployNotes struct {
	bodies map[int64]string
}

func (f *deployNotes) ListMergeRequestNotes(
	_ any,
	_ int64,
	_ *clientgitlab.ListMergeRequestNotesOptions,
	_ ...clientgitlab.RequestOptionFunc,
) ([]*clientgitlab.Note, *clientgitlab.Response, error) {
	return nil, nil, nil
}

func (f *deployNotes) CreateMergeRequestNote(
	_ any,
	mergeRequest int64,
	opt *clientgitlab.CreateMergeRequestNoteOptions,
	_ ...clientgitlab.RequestOptionFunc,
) (*clientgitlab.Note, *clientgitlab.Response, error) {
	f.bodies[mergeRequest] = *opt.Body

	return &clientgitlab.Note{ID: mergeRequest}, nil, nil
}

func (f *deployNotes) UpdateMergeRequestNote(
	_ any,
	_ int64,
	_ int64,
	_ *clientgitlab.UpdateMergeRequestNoteOptions,
	_ ...clientgitlab.RequestOptionFunc,
) (*clientgitlab.Note, *clientgitlab.Response, error) {
	ginkgo.Fail("no note is listed, so none can be updated")

	return nil, nil, nil
}

// answers the merge requests of the commit and the jobs of the pipeline, the only
// calls a deploy report makes.
type deployMergeRequests struct {
	gitlab.MergeRequestsAdapter
	merged  []*clientgitlab.BasicMergeRequest
	jobs    []*clientgitlab.Job
	commits []string
	err     error
}

func (f *deployMergeRequests) ListMergeRequestsByCommit(
	_ any,
	sha string,
	_ ...clientgitlab.RequestOptionFunc,
) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
	f.commits = append(f.commits, sha)

	return f.merged, &clientgitlab.Response{}, f.err
}

func (f *deployMergeRequests) ListPipelineJobs(
	_ any,
	_ int64,
	_ *clientgitlab.ListJobsOptions,
	_ ...clientgitlab.RequestOptionFunc,
) ([]*clientgitlab.Job, *clientgitlab.Response, error) {
	return f.jobs, &clientgitlab.Response{}, nil
}

var _ = ginkgo.Describe("Deploy report", func() {
	var notes *deployNotes
	var mergeRequests *deployMergeRequests

	ginkgo.BeforeEach(func() {
		notes = &deployNotes{bodies: map[int64]string{}}
		mergeRequests = &deployMergeRequests{
			// only the one merged into the default branch brought the commit in.
			merged: []*clientgitlab.BasicMergeRequest{
				{IID: 5, State: "merged", SourceBranch: "feature", TargetBranch: "main"},
				{IID: 8, State: "merged", SourceBranch: "feature", TargetBranch: "next"},
				{IID: 9, State: "opened", SourceBranch: "other", TargetBranch: "main"},
			},
			jobs: []*clientgitlab.Job{
				{Name: "plan", WebURL: "https://gitlab.test/-/jobs/1"},
				{Name: "deploy", WebURL: "https://gitlab.test/-/jobs/2"},
			},
		}
	})

	source := func(job string) *Source {
		return &Source{
			Read: func(_ context.Context, _ *Task) (Report, error) {
				return Report{
					Title:  "Pulumi preview report",
					Labels: Labels{Outputs: "Output properties"},
					Actions: []Action{
						{Action: "create", Resources: []Resource{{Name: "aws:s3/bucket:Bucket/logs", Changes: []Change{{Name: "bucket", Action: ChangeCreate, After: `"logs"`}}}}},
						{Action: "delete", Resources: []Resource{{Name: "gitlab:index/project:Project/legacy", Detail: "retain on delete"}}},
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
			Notes: func(_ gitlab.MergeRequestReportConfig) (gitlab.NotesAdapter, error) { return notes, nil },
			MergeRequests: func(_ gitlab.MergeRequestConfig) (gitlab.MergeRequestsAdapter, error) {
				return mergeRequests, nil
			},
			Discriminators: func() []string { return []string{"production"} },
			Labels:         Labels{Target: "Stack", Apply: "Pulumi up"},
			Metadata: Metadata{
				Target:      "production",
				JobName:     job,
				JobUrl:      "https://gitlab.test/-/jobs/" + map[string]string{"plan": "1", "deploy": "2"}[job],
				PipelineId:  "42",
				PipelineUrl: "https://gitlab.test/-/pipelines/42",
				CommitSha:   "abc",
			},
			Destinations: []Destination{GitLabDestination{}},
		}
	}

	plan := func(src *Source) error {
		return DeployReportTask(NewTaskList(tests.NewPlumber().Plumber), src).Run(context.Background())
	}

	ginkgo.It("leaves the plan with the plan and the deploy job on the merge request merged into the commit", func() {
		Expect(plan(source("plan"))).To(Succeed())

		Expect(mergeRequests.commits).To(Equal([]string{"abc"}))
		Expect(notes.bodies).To(HaveLen(1))
		Expect(notes.bodies[5]).To(HavePrefix(
			"## Pulumi up ready on `main` for `production`\n\n" +
				"| Field | Value |\n| --- | --- |\n" +
				"| Status | Waiting for the deploy job to run |\n" +
				"| Branch | `main` |\n" +
				"| Stack | `production` |\n" +
				"| Plan job | [`plan`](https://gitlab.test/-/jobs/1) |\n" +
				"| Deploy job | [`deploy`](https://gitlab.test/-/jobs/2) |\n" +
				"| Pipeline | [pipeline #42](https://gitlab.test/-/pipelines/42) |\n" +
				"| Commit | `abc` |\n" +
				"\n## Pulumi preview report\n",
		))
		Expect(notes.bodies[5]).To(HaveSuffix("<!-- gitlab-pipes:mr-report:plan:production:deploy-planned -->"))
	})

	ginkgo.It("links the pipeline once the deploy job is not in it", func() {
		mergeRequests.jobs = nil

		Expect(plan(source("plan"))).To(Succeed())

		Expect(notes.bodies[5]).To(ContainSubstring(
			"| Deploy job | In [pipeline #42](https://gitlab.test/-/pipelines/42) |\n",
		))
	})

	ginkgo.DescribeTable("leaves the merge requests alone outside a pipeline of the default branch",
		func(change func(src *Source)) {
			src := source("plan")
			change(src)

			Expect(plan(src)).To(Succeed())

			Expect(mergeRequests.commits).To(BeEmpty())
			Expect(notes.bodies).To(BeEmpty())
		},
		ginkgo.Entry("a merge request pipeline", func(src *Source) { src.MergeRequest.MergeRequestIid = 7 }),
		ginkgo.Entry("another branch", func(src *Source) { src.MergeRequest.Branch = "feature" }),
		ginkgo.Entry("a tag", func(src *Source) { src.MergeRequest.Branch = "" }),
		ginkgo.Entry("the report disabled", func(src *Source) { src.MergeRequest.Enabled = false }),
	)

	ginkgo.Describe("apply", func() {
		apply := func(src *Source, err error) error {
			return src.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error { return err })
		}

		ginkgo.It("reports the deploy with the summary of the plan it applied", func() {
			Expect(apply(source("deploy"), nil)).To(Succeed())

			Expect(notes.bodies).To(HaveLen(1))
			Expect(notes.bodies[5]).To(Equal(
				"## Pulumi up succeeded on `main` for `production`\n\n" +
					"| Field | Value |\n| --- | --- |\n" +
					"| Status | Applied |\n" +
					"| Branch | `main` |\n" +
					"| Stack | `production` |\n" +
					"| Plan job | [`plan`](https://gitlab.test/-/jobs/1) |\n" +
					"| Deploy job | [`deploy`](https://gitlab.test/-/jobs/2) |\n" +
					"| Pipeline | [pipeline #42](https://gitlab.test/-/pipelines/42) |\n" +
					"| Commit | `abc` |\n" +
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
		ginkgo.It("reads the plan before it applies it", func() {
			src := source("deploy")
			applied := false
			read := src.Read
			src.Read = func(ctx context.Context, t *Task) (Report, error) {
				Expect(applied).To(BeFalse())

				return read(ctx, t)
			}

			Expect(src.Apply(context.Background(), fixtures.Task("apply"), func(_ context.Context) error {
				applied = true

				return nil
			})).To(Succeed())
			Expect(notes.bodies[5]).To(ContainSubstring("`aws:s3/bucket:Bucket/logs`"))
		})

		ginkgo.It("reports the deploy without its summary once the plan is not readable", func() {
			src := source("deploy")
			src.Read = func(_ context.Context, _ *Task) (Report, error) {
				return Report{}, fmt.Errorf("no plan")
			}

			Expect(apply(src, nil)).To(Succeed())

			Expect(notes.bodies[5]).To(ContainSubstring("| Status | Applied |\n"))
			Expect(notes.bodies[5]).NotTo(ContainSubstring("### Summary"))
		})

		ginkgo.It("reports the failed deploy and fails with the apply", func() {
			Expect(apply(source("deploy"), fmt.Errorf("apply failed"))).To(MatchError("apply failed"))

			Expect(notes.bodies[5]).To(HavePrefix("## Pulumi up failed on `main` for `production`\n"))
			Expect(notes.bodies[5]).To(ContainSubstring("| Status | Failed, so the plan may be applied only in part |\n"))
		})

		ginkgo.It("never fails the deploy with its report", func() {
			mergeRequests.err = fmt.Errorf("gitlab is down")

			Expect(apply(source("deploy"), nil)).To(Succeed())
			Expect(notes.bodies).To(BeEmpty())
		})

		ginkgo.It("keeps the error of the apply once its report fails as well", func() {
			mergeRequests.err = fmt.Errorf("gitlab is down")

			Expect(apply(source("deploy"), fmt.Errorf("apply failed"))).To(MatchError("apply failed"))
		})
	})
})
