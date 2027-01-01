package sync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	"github.com/urfave/cli/v3"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/git"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	mockgitlab "gitlab.kilic.dev/devops/pipes/internal/test/mocks/gitlab"
	mockslack "gitlab.kilic.dev/devops/pipes/internal/test/mocks/slack"
)

// runs every command for real and records it, with a hook to act on the remote
// right before a command does.
type passthrough struct {
	invocations []CommandInvocation
	before      func(invocation CommandInvocation)
}

func (r *passthrough) Run(ctx context.Context, invocation CommandInvocation, runtime CommandRuntime) (CommandResult, error) {
	r.invocations = append(r.invocations, invocation)

	if r.before != nil {
		r.before(invocation)
	}

	return NewCommandRunner().Run(ctx, invocation, runtime)
}

func (r *passthrough) ran(args ...string) bool {
	return slices.ContainsFunc(r.invocations, func(invocation CommandInvocation) bool {
		return len(invocation.Args) >= len(args) && slices.Equal(invocation.Args[:len(args)], args)
	})
}

var _ = Describe("Git sync tasks", func() {
	var base, source, checkout string
	var runner *passthrough

	// the notes GitLab holds per merge request; none is ever listed, so none is updated.
	var notes *mockgitlab.MockNotesAdapter
	var bodies map[int64]string

	// the merge requests GitLab would hold, so a run that finds one open updates it and
	// a create racing another run can be answered the way GitLab answers it.
	var mergeRequests *mockgitlab.MockMergeRequestsAdapter
	var (
		opened   []*clientgitlab.BasicMergeRequest
		listed   []*clientgitlab.ListProjectMergeRequestsOptions
		created  []*clientgitlab.CreateMergeRequestOptions
		updated  []*clientgitlab.UpdateMergeRequestOptions
		comments map[int64]string
		closed   []int64
		users    map[string]int64
		conflict bool
		// how many creates GitLab answers with a source branch it does not know yet.
		missing int
		merged  []*clientgitlab.BasicMergeRequest
		commits []string
		// the project of every call on merge requests, in order.
		projects []any
	)

	// what each client was made with, since the target and the report have their own token.
	var (
		noteConfigs         []gitlab.MergeRequestReportConfig
		mergeRequestConfigs []gitlab.MergeRequestConfig
	)

	// which calls a spec makes depends on its mode, so every call may happen.
	gitlabNotes := func() {
		notes = mockgitlab.NewMockNotesAdapter(GinkgoT())
		bodies = map[int64]string{}

		notes.EXPECT().
			ListMergeRequestNotes(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, nil, nil).
			Maybe()

		notes.EXPECT().
			CreateMergeRequestNote(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				mergeRequest int64,
				opt *clientgitlab.CreateMergeRequestNoteOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.Note, *clientgitlab.Response, error) {
				bodies[mergeRequest] = *opt.Body

				return &clientgitlab.Note{ID: mergeRequest}, nil, nil
			}).
			Maybe()
	}

	gitlabMergeRequests := func() {
		mergeRequests = mockgitlab.NewMockMergeRequestsAdapter(GinkgoT())
		opened, listed, created, updated = nil, nil, nil, nil
		comments = map[int64]string{}
		closed, users, conflict, missing, merged, commits, projects = nil, nil, false, 0, nil, nil, nil

		mergeRequests.EXPECT().
			ListMergeRequestsByCommit(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				project any,
				sha string,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
				commits = append(commits, sha)
				projects = append(projects, project)

				return merged, &clientgitlab.Response{}, nil
			}).
			Maybe()

		mergeRequests.EXPECT().
			ListUsers(mock.Anything, mock.Anything).
			RunAndReturn(func(
				opt *clientgitlab.ListUsersOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.User, *clientgitlab.Response, error) {
				id, ok := users[*opt.Username]
				if !ok {
					return []*clientgitlab.User{}, &clientgitlab.Response{}, nil
				}

				return []*clientgitlab.User{{ID: id, Username: *opt.Username}}, &clientgitlab.Response{}, nil
			}).
			Maybe()

		mergeRequests.EXPECT().
			ListProjectMergeRequests(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				project any,
				opt *clientgitlab.ListProjectMergeRequestsOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
				listed = append(listed, opt)
				projects = append(projects, project)

				return opened, &clientgitlab.Response{}, nil
			}).
			Maybe()

		mergeRequests.EXPECT().
			CreateMergeRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				project any,
				opt *clientgitlab.CreateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				created = append(created, opt)
				projects = append(projects, project)

				if missing > 0 {
					missing--

					return nil, nil, &clientgitlab.ErrorResponse{StatusCode: http.StatusBadRequest, Message: "{message: {source_branch: [does not exist]}}"}
				}

				if conflict {
					conflict = false
					opened = append(opened, &clientgitlab.BasicMergeRequest{IID: 42, State: "opened"})

					return nil, nil, &clientgitlab.ErrorResponse{StatusCode: http.StatusConflict, Message: "Another open merge request already exists for this source branch"}
				}

				opened = append(opened, &clientgitlab.BasicMergeRequest{IID: 1, State: "opened"})

				return &clientgitlab.MergeRequest{BasicMergeRequest: clientgitlab.BasicMergeRequest{IID: 1, WebURL: "https://gitlab.test/-/merge_requests/1"}}, nil, nil
			}).
			Maybe()

		mergeRequests.EXPECT().
			UpdateMergeRequest(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				project any,
				mergeRequest int64,
				opt *clientgitlab.UpdateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				updated = append(updated, opt)
				projects = append(projects, project)

				if opt.StateEvent != nil && *opt.StateEvent == "close" {
					closed = append(closed, mergeRequest)
					opened = slices.DeleteFunc(opened, func(candidate *clientgitlab.BasicMergeRequest) bool { return candidate.IID == mergeRequest })
				}

				return &clientgitlab.MergeRequest{BasicMergeRequest: clientgitlab.BasicMergeRequest{IID: mergeRequest}}, nil, nil
			}).
			Maybe()

		mergeRequests.EXPECT().
			CreateMergeRequestNote(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				mergeRequest int64,
				opt *clientgitlab.CreateMergeRequestNoteOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.Note, *clientgitlab.Response, error) {
				comments[mergeRequest] = *opt.Body

				return &clientgitlab.Note{ID: mergeRequest}, nil, nil
			}).
			Maybe()
	}

	invoke := func(dir string, args ...string) string {
		GinkgoHelper()

		command := exec.Command("git", args...)
		command.Dir = dir
		command.Env = append(command.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")

		output, err := command.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(output))

		return strings.TrimSpace(string(output))
	}

	write := func(path string, content string) {
		GinkgoHelper()

		Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(content), 0o644)).To(Succeed())
	}

	remote := func(project string) string {
		return filepath.Join(base, project+".git")
	}

	// a bare project on the remote with the default branch the pipeline runs for and the
	// target branch the sync writes into, reached over file:// like a server.
	project := func(path string) {
		GinkgoHelper()

		seed := filepath.Join(GinkgoT().TempDir(), "seed")

		invoke(base, "init", "--quiet", "--bare", "--initial-branch", "main", remote(path))
		invoke(remote(path), "config", "uploadpack.allowFilter", "true")
		invoke(base, "init", "--quiet", "--initial-branch", "main", seed)

		write(filepath.Join(seed, "README.md"), "readme")
		invoke(seed, "add", "--all")
		invoke(seed, "commit", "--quiet", "--message", "main")
		invoke(seed, "push", "--quiet", remote(path), "main")

		invoke(seed, "checkout", "--quiet", "-b", "next")
		write(filepath.Join(seed, "out", "kept.txt"), "kept")
		write(filepath.Join(seed, "out", "removed.txt"), "removed")
		write(filepath.Join(seed, "other", "untouched.txt"), "untouched")
		invoke(seed, "add", "--all")
		invoke(seed, "commit", "--quiet", "--message", "next")
		invoke(seed, "push", "--quiet", remote(path), "next")
	}

	head := func(project string, branch string) string {
		GinkgoHelper()

		output := invoke(base, "ls-remote", "--heads", remote(project), "refs/heads/"+branch)
		sha, _, _ := strings.Cut(output, "\t")

		return sha
	}

	// a newer commit lands on the default branch after the pipeline started.
	advance := func() {
		GinkgoHelper()

		newer := filepath.Join(GinkgoT().TempDir(), "newer")
		invoke(base, "clone", "--quiet", "--branch", "main", remote("group/project"), newer)
		write(filepath.Join(newer, "README.md"), "newer")
		invoke(newer, "commit", "--quiet", "--all", "--message", "newer")
		invoke(newer, "push", "--quiet", "origin", "main")
	}

	BeforeEach(func() {
		// a git hook runs with the variables that locate the repository it fired in,
		// which every git call of a spec would otherwise act on instead of its own.
		for _, name := range strings.Fields(invoke("", "rev-parse", "--local-env-vars")) {
			if value, ok := os.LookupEnv(name); ok {
				Expect(os.Unsetenv(name)).To(Succeed())
				DeferCleanup(os.Setenv, name, value)
			}
		}

		GinkgoT().Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		GinkgoT().Setenv("GIT_CONFIG_NOSYSTEM", "1")

		base = GinkgoT().TempDir()
		project("group/project")

		checkout = filepath.Join(base, "checkout")
		invoke(base, "clone", "--quiet", "--branch", "main", remote("group/project"), checkout)

		source = GinkgoT().TempDir()
		write(filepath.Join(source, "kept.txt"), "changed")

		runner = &passthrough{}
		gitlabNotes()
		gitlabMergeRequests()

		previousNotes, previousMergeRequests := newNotes, newMergeRequests
		noteConfigs, mergeRequestConfigs = nil, nil
		newNotes = func(config gitlab.MergeRequestReportConfig) (gitlab.NotesAdapter, error) {
			noteConfigs = append(noteConfigs, config)

			return notes, nil
		}
		newMergeRequests = func(config gitlab.MergeRequestConfig) (gitlab.MergeRequestsAdapter, error) {
			mergeRequestConfigs = append(mergeRequestConfigs, config)

			return mergeRequests, nil
		}
		DeferCleanup(func() {
			newNotes, newMergeRequests = previousNotes, previousMergeRequests
		})

		*C = Ctx{}
	})

	pipe := func(mode string) Pipe {
		return Pipe{
			Mode:          mode,
			Target:        Target{Project: "group/project", Branch: "next"},
			Paths:         []git.Path{{Source: source, Destination: "out"}},
			Branch:        "sync/group-project-generate",
			CommitMessage: "chore: sync generated files\n\nGenerated by the pipeline.",
			Patch:         filepath.Join(GinkgoT().TempDir(), "git-sync.patch"),
			Token:         "glpat-test",
			Author:        Identity{Name: "Pipes", Email: "gitlab+pipes@kilic.dev"},
			Committer:     Identity{Name: "Committer", Email: "committer@kilic.dev"},
			Project: Project{
				Path:          "group/project",
				Dir:           checkout,
				ServerUrl:     "file://" + base,
				DefaultBranch: "main",
			},
			Refs: git.Refs{Branch: "main"},
			MergeRequestReport: gitlab.MergeRequestReportConfig{
				Enabled:   true,
				Token:     "glpat-report",
				ApiUrl:    "https://gitlab.test/api/v4",
				ProjectId: "group/project",
			},
			ReportMetadata: iac.Metadata{JobName: "generate", CommitSha: head("group/project", "main")},
		}
	}

	run := func(p Pipe) error {
		GinkgoHelper()

		*P = p

		return tests.NewTaskListCli(tests.TaskListCli{
			AppName:     "pipe-git",
			CommandName: "sync",
			Runtime:     Runtime{CommandRunner: runner},
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					return New(p)
				},
			},
		}).Run()
	}

	Describe("report", func() {
		It("reports the changes on the merge request of the pipeline without pushing", func() {
			p := pipe(ModeReport)
			p.Refs.Branch = "feature"
			p.MergeRequestReport.MergeRequestIid = 7

			Expect(run(p)).To(Succeed())

			Expect(runner.ran("worktree", "add")).To(BeTrue())
			Expect(runner.ran("push")).To(BeFalse())
			Expect(head("group/project", p.Branch)).To(BeEmpty())

			Expect(bodies).To(HaveKey(int64(7)))
			Expect(bodies[7]).To(ContainSubstring("## Sync into `group/project@next`"))
			Expect(bodies[7]).To(ContainSubstring("### Not yet generated on `feature`\n\n1 file(s) changed.\n\n`out/kept.txt`\n\n```diff\n@@ -1 +1 @@\n"))
			Expect(bodies[7]).To(ContainSubstring("### Already generated on `feature`\n\n1 file(s) changed.\n\n`out/removed.txt`\n"))
			Expect(bodies[7]).To(ContainSubstring("\n`out/removed.txt`\n\n```diff\ndeleted file mode 100644\n@@ -1 +0,0 @@\n"))
			Expect(bodies[7]).To(ContainSubstring("-removed\n\\ No newline at end of file\n```\n"))
			Expect(bodies[7]).To(ContainSubstring("+changed"))

			patch, err := os.ReadFile(p.Patch)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(patch)).To(ContainSubstring("diff --git a/out/removed.txt b/out/removed.txt"))

			Expect(filepath.Join(checkout, "out")).NotTo(BeAnExistingFile())
			Expect(created).To(BeEmpty())
		})

		// the checkout of the pipeline is the branch, which carries what an earlier sync
		// merged into it without the target having it yet.
		It("tells what the branch already generated apart from what it still lacks", func() {
			write(filepath.Join(checkout, "out", "kept.txt"), "changed")
			invoke(checkout, "add", "--all")
			invoke(checkout, "commit", "--quiet", "--message", "generated")
			write(filepath.Join(source, "added.txt"), "added")

			p := pipe(ModeReport)
			p.Refs.Branch = "feature"
			p.MergeRequestReport.MergeRequestIid = 7
			p.ReportMetadata.CommitSha = invoke(checkout, "rev-parse", "HEAD")

			Expect(run(p)).To(Succeed())

			body := bodies[7]
			pending := strings.Index(body, "### Not yet generated on `feature`\n\n1 file(s) changed.\n\n`out/added.txt`\n")
			generated := strings.Index(body, "### Already generated on `feature`\n\n2 file(s) changed.\n\n`out/kept.txt`\n")
			Expect(pending).To(BeNumerically(">=", 0), body)
			Expect(generated).To(BeNumerically(">", pending), body)
			Expect(body[generated:]).To(ContainSubstring("\n`out/removed.txt`\n"))
		})

		It("says the branch lacks nothing once it already generated everything", func() {
			write(filepath.Join(checkout, "out", "kept.txt"), "changed")
			invoke(checkout, "add", "--all")
			invoke(checkout, "commit", "--quiet", "--message", "generated")

			p := pipe(ModeReport)
			p.Refs.Branch = "feature"
			p.MergeRequestReport.MergeRequestIid = 7
			p.ReportMetadata.CommitSha = invoke(checkout, "rev-parse", "HEAD")

			Expect(run(p)).To(Succeed())

			Expect(bodies[7]).To(ContainSubstring(
				"### Not yet generated on `feature`\n\nNo changes beyond what `feature` already carries.\n" +
					"\n### Already generated on `feature`\n\n2 file(s) changed.\n",
			))
		})

		// a job that does not check the working tree out only has the commit of the
		// pipeline fetched, so what the branch carries comes from that commit.
		It("tells what the branch already generated apart without a checked out working tree", func() {
			write(filepath.Join(checkout, "out", "kept.txt"), "changed")
			invoke(checkout, "add", "--all")
			invoke(checkout, "commit", "--quiet", "--message", "generated")
			invoke(checkout, "push", "--quiet", "origin", "HEAD:refs/heads/feature")

			bare := filepath.Join(base, "fetched")
			invoke(base, "init", "--quiet", bare)
			invoke(bare, "fetch", "--quiet", remote("group/project"), "refs/heads/feature")

			p := pipe(ModeReport)
			p.Project.Dir = bare
			p.Refs.Branch = "feature"
			p.MergeRequestReport.MergeRequestIid = 7
			p.ReportMetadata.CommitSha = invoke(checkout, "rev-parse", "HEAD")

			Expect(run(p)).To(Succeed())

			Expect(bodies[7]).To(ContainSubstring(
				"### Not yet generated on `feature`\n\nNo changes beyond what `feature` already carries.\n",
			))
		})

		// the merge request of the sync branch is the one a publish opened, whose
		// description is the report.
		It("updates the description of the merge request of the sync branch instead of commenting", func() {
			p := pipe(ModeReport)
			p.Refs.Branch = p.Branch
			p.MergeRequestReport.MergeRequestIid = 7

			Expect(run(p)).To(Succeed())

			Expect(bodies).To(BeEmpty())
			Expect(updated).To(HaveLen(1))
			Expect(*updated[0].Description).To(ContainSubstring("\n2 file(s) changed.\n"))
			Expect(*updated[0].Description).To(ContainSubstring("+changed"))
			Expect(*updated[0].Description).NotTo(ContainSubstring("###"))
			Expect(runner.ran("push")).To(BeFalse())
		})

		It("clones a target in another project with only the destinations", func() {
			project("group/other")

			p := pipe(ModeReport)
			p.Target.Project = "group/other"
			p.MergeRequestReport.MergeRequestIid = 7

			Expect(run(p)).To(Succeed())

			Expect(runner.ran("clone")).To(BeTrue())
			Expect(runner.ran("worktree", "add")).To(BeFalse())
			Expect(bodies[7]).To(ContainSubstring("## Sync into `group/other@next`"))
			Expect(bodies[7]).To(ContainSubstring("\n2 file(s) changed.\n"))
			Expect(bodies[7]).NotTo(ContainSubstring("###"))
			Expect(bodies[7]).To(ContainSubstring("+changed"))
		})

		DescribeTable(
			"posts the report on the merge requests open from the branch",
			func(open string, listed []int64, expected []int64) {
				for _, iid := range listed {
					opened = append(opened, &clientgitlab.BasicMergeRequest{IID: iid})
				}

				p := pipe(ModeReport)
				p.Refs.Branch = "feature"
				p.Project.OpenMergeRequests = open

				Expect(run(p)).To(Succeed())

				reported := []int64{}
				for iid := range bodies {
					reported = append(reported, iid)
				}

				Expect(reported).To(ConsistOf(expected))
			},
			Entry("none", "", nil, []int64{}),
			Entry("the ones the pipeline lists", "group/project!1,group/project!2", nil, []int64{1, 2}),
			Entry(
				"the ones GitLab lists once the pipeline may have cut the list",
				"group/project!1,group/project!2,group/project!3,group/project!4",
				[]int64{1, 2, 3, 4, 5},
				[]int64{1, 2, 3, 4, 5},
			),
		)

		It("lists the merge requests open from the branch of the pipeline once the list may be cut", func() {
			p := pipe(ModeReport)
			p.Refs.Branch = "feature"
			p.Project.OpenMergeRequests = "group/project!1,group/project!2,group/project!3,group/project!4"

			Expect(run(p)).To(Succeed())

			Expect(listed).To(HaveLen(1))
			Expect(*listed[0].SourceBranch).To(Equal("feature"))
			Expect(*listed[0].State).To(Equal("opened"))
		})

		It("refuses an open merge request it can not parse", func() {
			p := pipe(ModeReport)
			p.Project.OpenMergeRequests = "group/project#1"

			Expect(run(p)).To(MatchError(ContainSubstring("Can not parse the open merge request: group/project#1")))
		})
	})

	It("reports no changes and opens nothing when the target already matches", func() {
		write(filepath.Join(source, "kept.txt"), "kept")
		write(filepath.Join(source, "removed.txt"), "removed")

		p := pipe(ModePublish)
		p.MergeRequestReport.MergeRequestIid = 7

		Expect(run(p)).To(Succeed())

		Expect(bodies[7]).To(ContainSubstring("No changes."))
		Expect(runner.ran("commit")).To(BeFalse())
		Expect(runner.ran("push")).To(BeFalse())
		Expect(created).To(BeEmpty())
		Expect(comments).To(BeEmpty())
	})

	Describe("publish", func() {
		It("commits onto the tip of the target with its own identity and opens a merge request", func() {
			GinkgoT().Setenv("GIT_AUTHOR_NAME", "job")
			GinkgoT().Setenv("GIT_COMMITTER_NAME", "job")

			p := pipe(ModePublish)
			tip := head("group/project", "next")

			Expect(run(p)).To(Succeed())

			pushed := head("group/project", p.Branch)
			Expect(pushed).NotTo(BeEmpty())

			invoke(checkout, "fetch", "--quiet", "origin", p.Branch)
			Expect(invoke(checkout, "rev-parse", "FETCH_HEAD^")).To(Equal(tip))
			Expect(invoke(checkout, "log", "-1", "--format=%an <%ae>|%cn <%ce>|%B", "FETCH_HEAD")).
				To(Equal("Pipes <gitlab+pipes@kilic.dev>|Committer <committer@kilic.dev>|chore: sync generated files\n\nGenerated by the pipeline.\n\n[skip ci]"))
			Expect(strings.Fields(invoke(checkout, "diff", "--name-status", tip, "FETCH_HEAD"))).
				To(Equal([]string{"M", "out/kept.txt", "D", "out/removed.txt"}))

			Expect(created).To(HaveLen(1))
			Expect(*created[0].Title).To(Equal("chore: sync generated files"))
			Expect(*created[0].SourceBranch).To(Equal(p.Branch))
			Expect(*created[0].TargetBranch).To(Equal("next"))
			Expect(*created[0].Description).To(ContainSubstring("+changed"))
		})

		It("replaces what an earlier run pushed and updates the merge request it opened", func() {
			Expect(run(pipe(ModePublish))).To(Succeed())
			first := head("group/project", "sync/group-project-generate")

			write(filepath.Join(source, "kept.txt"), "changed again")
			*C = Ctx{}

			Expect(run(pipe(ModePublish))).To(Succeed())

			Expect(head("group/project", "sync/group-project-generate")).NotTo(Or(BeEmpty(), Equal(first)))
			Expect(created).To(HaveLen(1))
			Expect(updated).To(HaveLen(1))
			Expect(*updated[0].Description).To(ContainSubstring("+changed again"))
		})

		It("force pushes over whatever another run pushed to the branch in the meantime", func() {
			p := pipe(ModePublish)
			racer := filepath.Join(GinkgoT().TempDir(), "racer")

			runner.before = func(invocation CommandInvocation) {
				if len(invocation.Args) == 0 || invocation.Args[0] != "push" {
					return
				}

				invoke(base, "clone", "--quiet", "--branch", "next", remote("group/project"), racer)
				write(filepath.Join(racer, "out", "kept.txt"), "racer")
				invoke(racer, "commit", "--quiet", "--all", "--message", "racer")
				invoke(racer, "push", "--quiet", "origin", "HEAD:"+p.Branch)
			}

			Expect(run(p)).To(Succeed())

			pushed := head("group/project", p.Branch)
			Expect(pushed).NotTo(Equal(invoke(racer, "rev-parse", "HEAD")))
			invoke(checkout, "fetch", "--quiet", "origin", p.Branch)
			Expect(invoke(checkout, "show", "FETCH_HEAD:out/kept.txt")).To(Equal("changed"))
			Expect(created).To(HaveLen(1))
		})

		Describe("once the target already matches", func() {
			// an earlier run left its branch and merge request behind, which this run finds.
			published := func() {
				GinkgoHelper()

				Expect(run(pipe(ModePublish))).To(Succeed())
				Expect(head("group/project", "sync/group-project-generate")).NotTo(BeEmpty())

				write(filepath.Join(source, "kept.txt"), "kept")
				write(filepath.Join(source, "removed.txt"), "removed")
				*C = Ctx{}
				runner = &passthrough{}
			}

			It("comments on and closes the merge request and deletes the sync branch", func() {
				published()

				Expect(run(pipe(ModePublish))).To(Succeed())

				Expect(closed).To(Equal([]int64{1}))
				Expect(comments[1]).To(Equal(
					"## Sync into `group/project@next`\n\nJob: generate\n\n" +
						"No changes. `group/project@next` already matches what the job generates, " +
						"so this merge request is closed and `sync/group-project-generate` is deleted.\n",
				))
				Expect(head("group/project", "sync/group-project-generate")).To(BeEmpty())
				Expect(head("group/project", "next")).NotTo(BeEmpty())
				Expect(runner.ran("commit")).To(BeFalse())
			})

			It("leaves the cleanup to the newer pipeline once the commit is no longer the head", func() {
				published()

				p := pipe(ModePublish)
				advance()

				Expect(run(p)).To(Succeed())

				Expect(closed).To(BeEmpty())
				Expect(comments).To(BeEmpty())
				Expect(head("group/project", "sync/group-project-generate")).NotTo(BeEmpty())
			})
		})

		It("opens the merge request with the configured assignees and reviewers", func() {
			users = map[string]int64{"alice": 11, "carol": 13}

			p := pipe(ModePublish)
			p.Assignees = []string{"alice"}
			p.Reviewers = []string{"carol"}

			Expect(run(p)).To(Succeed())

			Expect(created).To(HaveLen(1))
			Expect(*created[0].AssigneeIDs).To(Equal([]int64{11}))
			Expect(*created[0].ReviewerIDs).To(Equal([]int64{13}))
		})

		Describe("on the merge requests merged into the commit", func() {
			// only the one merged into the default branch from a branch other than the
			// sync branch is the change the pipeline publishes.
			BeforeEach(func() {
				merged = []*clientgitlab.BasicMergeRequest{
					{IID: 5, State: "merged", SourceBranch: "feature", TargetBranch: "main"},
					{IID: 6, State: "merged", SourceBranch: "sync/group-project-generate", TargetBranch: "main"},
					{IID: 8, State: "merged", SourceBranch: "feature", TargetBranch: "next"},
					{IID: 9, State: "opened", SourceBranch: "other", TargetBranch: "main"},
				}
			})

			It("links the merge request the publish opened", func() {
				p := pipe(ModePublish)

				Expect(run(p)).To(Succeed())

				Expect(commits).To(Equal([]string{p.ReportMetadata.CommitSha}))
				Expect(bodies).To(HaveLen(1))
				Expect(bodies[5]).To(Equal(
					"## Sync into `group/project@next`\n\nJob: generate\n\n" +
						"Merged into `main`, and synced in [group/project!1](https://gitlab.test/-/merge_requests/1).\n" +
						"\n<!-- gitlab-pipes:mr-report:generate:group/project:next:merged -->",
				))
			})

			It("says there are no changes once the target already matches", func() {
				write(filepath.Join(source, "kept.txt"), "kept")
				write(filepath.Join(source, "removed.txt"), "removed")

				Expect(run(pipe(ModePublish))).To(Succeed())

				Expect(bodies).To(HaveLen(1))
				Expect(bodies[5]).To(HavePrefix(
					"## Sync into `group/project@next`\n\nJob: generate\n\n" +
						"Merged into `main` with no changes. `group/project@next` already matches what the job generates.\n",
				))
			})

			It("leaves them alone once a newer commit publishes the newer result", func() {
				p := pipe(ModePublish)
				advance()

				Expect(run(p)).To(MatchError(ContainSubstring("no longer the head")))

				Expect(commits).To(BeEmpty())
				Expect(bodies).To(BeEmpty())
			})

			It("leaves them alone in report mode", func() {
				Expect(run(pipe(ModeReport))).To(Succeed())

				Expect(commits).To(BeEmpty())
			})

			Describe("on Slack", func() {
				var posted []slack.Message
				var refused error

				bot := slack.Config{Enabled: true, Token: "xoxb-1", Channel: "C1", PipelineSource: "push", RefProtected: true}
				webhook := slack.Config{Enabled: true, WebhookUrl: "https://hooks.slack.test/services/secret", PipelineSource: "push", RefProtected: true}

				BeforeEach(func() {
					posted, refused = nil, nil
					merged = []*clientgitlab.BasicMergeRequest{{
						IID: 5, State: "merged", SourceBranch: "feature", TargetBranch: "main",
						Title: "Add the workload", WebURL: "https://gitlab.test/-/merge_requests/5",
					}}

					previous := newSlack
					newSlack = func(_ slack.Config) (slack.Adapter, error) {
						adapter := mockslack.NewMockAdapter(GinkgoT())
						adapter.EXPECT().
							Send(mock.Anything, mock.Anything).
							RunAndReturn(func(_ context.Context, message slack.Message) (string, error) {
								posted = append(posted, message)

								return "", refused
							})

						return adapter, nil
					}
					DeferCleanup(func() {
						newSlack = previous
					})
				})

				reporting := func(config slack.Config) Pipe {
					p := pipe(ModePublish)
					p.SlackReport = config

					return p
				}

				DescribeTable(
					"posts the files and the merge request the publish opened once, naming the files only with the bot",
					func(config slack.Config, changes []slack.ChangeGroup) {
						write(filepath.Join(source, "added.txt"), "secret content")

						p := reporting(config)
						p.SlackReport.ProjectUrl = "https://gitlab.test/group/project"
						p.ReportMetadata.CommitShortSha = "abc"
						p.ReportMetadata.JobUrl = "https://gitlab.test/-/jobs/1"
						p.ReportMetadata.PipelineUrl = "https://gitlab.test/-/pipelines/42"

						Expect(run(p)).To(Succeed())

						Expect(posted).To(Equal([]slack.Message{{
							Title:          "Git sync · group/project",
							Context:        "Branch: main · Target: group/project@next · Commit: abc",
							Resources:      "create: 1, update: 1, delete: 1",
							ResourcesLabel: "Files",
							Changes:        changes,
							Links: []slack.Link{
								{Label: "Repository", URL: "https://gitlab.test/group/project"},
								{Label: "Merged !5 Add the workload", URL: "https://gitlab.test/-/merge_requests/5"},
							},
							Job:          slack.Link{Label: "generate", URL: "https://gitlab.test/-/jobs/1"},
							Pipeline:     slack.Link{Label: "Pipeline", URL: "https://gitlab.test/-/pipelines/42"},
							MergeRequest: slack.Link{Label: "Sync !1", URL: "https://gitlab.test/-/merge_requests/1"},
							Destructive:  true,
						}}))
						Expect(commits).To(HaveLen(1))
						Expect(bodies).To(HaveKey(int64(5)))
					},
					Entry("through a bot", bot, []slack.ChangeGroup{
						{Action: "create", Names: []string{"out/added.txt"}},
						{Action: "update", Names: []string{"out/kept.txt"}},
						{Action: "delete", Names: []string{"out/removed.txt"}},
					}),
					Entry("through a webhook", webhook, nil),
				)

				It("counts a renamed file as an update of the name it ends up with", func() {
					write(filepath.Join(source, "moved.txt"), "removed")

					Expect(run(reporting(bot))).To(Succeed())

					Expect(posted).To(ConsistOf(And(
						HaveField("Changes", []slack.ChangeGroup{{Action: "update", Names: []string{"out/kept.txt", "out/moved.txt (moved from out/removed.txt)"}}}),
						HaveField("Destructive", false),
					)))
				})

				It("says there are no changes once the target already matches", func() {
					write(filepath.Join(source, "kept.txt"), "kept")
					write(filepath.Join(source, "removed.txt"), "removed")

					Expect(run(reporting(bot))).To(Succeed())

					Expect(posted).To(ConsistOf(And(
						HaveField("Note", "No changes."), HaveField("Resources", ""), HaveField("MergeRequest", slack.Link{}),
					)))
				})

				Describe("once the sync merge request was merged", func() {
					BeforeEach(func() {
						merged[0].SourceBranch = "sync/group-project-generate"
						merged[0].Title = "chore: sync generated files"
					})

					It("posts that the sync is merged without a note on the merge request", func() {
						write(filepath.Join(source, "kept.txt"), "kept")
						write(filepath.Join(source, "removed.txt"), "removed")

						Expect(run(reporting(bot))).To(Succeed())

						Expect(posted).To(ConsistOf(And(
							HaveField("Title", "Git sync merged · group/project"),
							HaveField("Succeeded", true),
							HaveField("Links", []slack.Link{{Label: "Merged !5 chore: sync generated files", URL: "https://gitlab.test/-/merge_requests/5"}}),
						)))
						Expect(bodies).To(BeEmpty())
					})

					It("posts the next sync instead while the output still changes", func() {
						Expect(run(reporting(bot))).To(Succeed())

						Expect(posted).To(ConsistOf(And(
							HaveField("Title", "Git sync · group/project"),
							HaveField("Succeeded", false),
							HaveField("MergeRequest.Label", "Sync !1"),
						)))
					})
				})

				It("posts without the GitLab notes", func() {
					p := reporting(bot)
					p.MergeRequestReport.Enabled = false

					Expect(run(p)).To(Succeed())

					Expect(posted).To(HaveLen(1))
					Expect(bodies).To(BeEmpty())
				})

				It("keeps the publish when Slack refuses the message", func() {
					refused = errors.New("slack is down")

					Expect(run(reporting(bot))).To(Succeed())

					Expect(created).To(HaveLen(1))
					Expect(bodies).To(HaveKey(int64(5)))
				})

				DescribeTable(
					"stays silent",
					func(change func(p *Pipe)) {
						p := reporting(bot)
						change(&p)

						Expect(run(p)).To(Succeed())

						Expect(posted).To(BeEmpty())
					},
					Entry("in report mode", func(p *Pipe) { p.Mode = ModeReport }),
					Entry("turned off", func(p *Pipe) { p.SlackReport.Enabled = false }),
					Entry("without a channel", func(p *Pipe) { p.SlackReport.Channel = "" }),
					Entry("on an unprotected branch", func(p *Pipe) { p.SlackReport.RefProtected = false }),
					Entry("in a scheduled pipeline", func(p *Pipe) { p.SlackReport.PipelineSource = "schedule" }),
					Entry("on another branch", func(p *Pipe) { p.Refs.Branch = "feature" }),
					Entry("without a GitLab token", func(p *Pipe) { p.MergeRequestReport.Token = "" }),
					Entry("without a merged merge request", func(_ *Pipe) { merged = nil }),
				)
			})
		})

		It("writes to the target with its own token and reports with the one of the report", func() {
			project("group/other")
			merged = []*clientgitlab.BasicMergeRequest{{IID: 5, State: "merged", SourceBranch: "feature", TargetBranch: "main"}}

			p := pipe(ModePublish)
			p.Target.Project = "group/other"
			p.MergeRequestReport.MergeRequestIid = 7

			target := And(HaveField("Token", "glpat-test"), HaveField("ProjectId", "group/other"))
			report := func(iid int64, identifier string) OmegaMatcher {
				return And(
					HaveField("Token", "glpat-report"),
					HaveField("ProjectId", "group/project"),
					HaveField("MergeRequestIid", iid),
					HaveField("Identifier", identifier),
				)
			}

			Expect(run(p)).To(Succeed())

			Expect(mergeRequestConfigs).To(HaveExactElements(target, HaveField("Token", "glpat-report")))
			Expect(projects).To(Equal([]any{"group/other", "group/other", "group/project"}))
			Expect(noteConfigs).To(HaveExactElements(report(7, "generate:group/other:next"), report(5, "generate:group/other:next:merged")))

			// the next run finds the target up to date and closes what the first one opened.
			write(filepath.Join(source, "kept.txt"), "kept")
			write(filepath.Join(source, "removed.txt"), "removed")
			*C = Ctx{}
			mergeRequestConfigs, projects = nil, nil

			Expect(run(p)).To(Succeed())

			Expect(closed).To(Equal([]int64{1}))
			Expect(mergeRequestConfigs).To(HaveExactElements(target, HaveField("Token", "glpat-report")))
			Expect(projects).To(Equal([]any{"group/other", "group/other", "group/project"}))
		})

		It("updates the merge request another run opened between the listing and the creation", func() {
			conflict = true

			Expect(run(pipe(ModePublish))).To(Succeed())

			Expect(created).To(HaveLen(1))
			Expect(listed).To(HaveLen(2))
			Expect(updated).To(HaveLen(1))
		})

		It("fails the publish once the commit of the pipeline is no longer the head of the default branch", func() {
			p := pipe(ModePublish)
			p.MergeRequestReport.MergeRequestIid = 7
			advance()

			Expect(run(p)).To(MatchError(ContainSubstring("no longer the head")))

			Expect(bodies[7]).To(ContainSubstring("+changed"))
			Expect(runner.ran("commit")).To(BeFalse())
			Expect(head("group/project", p.Branch)).To(BeEmpty())
			Expect(created).To(BeEmpty())
		})

		Describe("on the branch the pipeline runs on", func() {
			self := func() Pipe {
				p := pipe(ModePublish)
				p.Target.Branch = "main"

				return p
			}

			It("opens a merge request against the branch the pipeline runs on", func() {
				p := self()
				tip := head("group/project", "main")

				Expect(run(p)).To(Succeed())

				invoke(checkout, "fetch", "--quiet", "origin", p.Branch)
				Expect(invoke(checkout, "rev-parse", "FETCH_HEAD^")).To(Equal(tip))
				Expect(head("group/project", "main")).To(Equal(tip))

				Expect(created).To(HaveLen(1))
				Expect(*created[0].TargetBranch).To(Equal("main"))
				Expect(*created[0].Description).To(ContainSubstring("\n1 file(s) changed.\n"))
				Expect(*created[0].Description).NotTo(ContainSubstring("###"))
			})

			It("publishes nothing and deletes the sync branch once the merged merge request regenerates unchanged", func() {
				first := self()
				first.MergeRequestReport.Enabled = false

				Expect(run(first)).To(Succeed())

				invoke(checkout, "fetch", "--quiet", "origin", first.Branch)
				invoke(checkout, "push", "--quiet", "origin", "FETCH_HEAD:refs/heads/main")

				*C = Ctx{}
				runner = &passthrough{}
				gitlabMergeRequests()

				second := self()
				second.MergeRequestReport.MergeRequestIid = 7

				Expect(run(second)).To(Succeed())

				Expect(bodies[7]).To(ContainSubstring("No changes."))
				Expect(runner.ran("commit")).To(BeFalse())
				Expect(runner.ran("push", "--force")).To(BeFalse())
				Expect(created).To(BeEmpty())
				Expect(head("group/project", second.Branch)).To(BeEmpty())
			})

			It("fails the publish once a newer commit landed on the branch the pipeline runs on", func() {
				p := self()
				advance()

				Expect(run(p)).To(MatchError(ContainSubstring("no longer the head")))

				Expect(runner.ran("commit")).To(BeFalse())
				Expect(head("group/project", p.Branch)).To(BeEmpty())
				Expect(created).To(BeEmpty())
			})
		})

		It("needs a token to publish", func() {
			p := pipe(ModePublish)
			p.Token = ""

			Expect(run(p)).To(MatchError(ContainSubstring("Publishing needs a GitLab token")))
			Expect(runner.invocations).To(BeEmpty())
		})

		It("opens the merge request once GitLab knows the pushed branch", func() {
			previous := sourceBranchDelay
			sourceBranchDelay = 0
			DeferCleanup(func() { sourceBranchDelay = previous })
			missing = 2

			Expect(run(pipe(ModePublish))).To(Succeed())
			Expect(created).To(HaveLen(3))
			Expect(opened).To(HaveLen(1))
		})

		It("gives up once GitLab still does not know the pushed branch", func() {
			previous := sourceBranchDelay
			sourceBranchDelay = 0
			DeferCleanup(func() { sourceBranchDelay = previous })
			missing = sourceBranchAttempts

			Expect(run(pipe(ModePublish))).To(MatchError(ContainSubstring("source_branch")))
			Expect(created).To(HaveLen(sourceBranchAttempts))
		})

		It("credits the author of the pipeline commit as a co-author while committing as itself", func() {
			p := pipe(ModePublish)
			p.Project.CommitAuthor = "Jane Doe <jane@example.com>"

			Expect(run(p)).To(Succeed())

			invoke(checkout, "fetch", "--quiet", "origin", p.Branch)
			Expect(invoke(checkout, "log", "-1", "--format=%an <%ae>|%B", "FETCH_HEAD")).
				To(Equal("Pipes <gitlab+pipes@kilic.dev>|chore: sync generated files\n\nGenerated by the pipeline.\n\n[skip ci]\n\nCo-authored-by: Jane Doe <jane@example.com>"))
		})

		DescribeTable("refuses to publish without the identity of the commit, naming what is missing",
			func(unset func(p *Pipe), variable string) {
				p := pipe(ModePublish)
				unset(&p)

				Expect(run(p)).To(MatchError(ContainSubstring(variable + " is not set")))
				Expect(runner.invocations).To(BeEmpty())
			},
			Entry("the author name", func(p *Pipe) { p.Author.Name = "" }, "GIT_PIPES_AUTHOR_NAME"),
			Entry("the author email", func(p *Pipe) { p.Author.Email = "" }, "GIT_PIPES_AUTHOR_EMAIL"),
			Entry("the committer name", func(p *Pipe) { p.Committer.Name = "" }, "GIT_PIPES_COMMITTER_NAME"),
			Entry("the committer email", func(p *Pipe) { p.Committer.Email = "" }, "GIT_PIPES_COMMITTER_EMAIL"),
		)

		It("reports without the identity of the commit, since a report never commits", func() {
			p := pipe(ModeReport)
			p.Author, p.Committer = Identity{}, Identity{}
			p.MergeRequestReport.MergeRequestIid = 7

			Expect(run(p)).To(Succeed())
			Expect(bodies[7]).To(ContainSubstring("+changed"))
		})
	})
})
