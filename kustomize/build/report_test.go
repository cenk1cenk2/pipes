package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
	"github.com/urfave/cli/v3"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	mockgitlab "gitlab.kilic.dev/devops/pipes/internal/test/mocks/gitlab"
	"gitlab.kilic.dev/devops/pipes/kustomize/setup"
)

var _ = Describe("merge request report", func() {
	var repo string
	var base string
	var notes *mockgitlab.MockNotesAdapter
	var body string
	var mergeRequestIid int64
	var diffBase func() string
	var logEnabled bool
	var targetBranchSha string

	expectCreate := func() {
		notes.EXPECT().ListMergeRequestNotes("group/project", mergeRequestIid, mock.Anything, mock.Anything).Return(nil, nil, nil).Once()
		notes.EXPECT().CreateMergeRequestNote("group/project", mergeRequestIid, mock.Anything, mock.Anything).
			Run(func(_ any, _ int64, opt *clientgitlab.CreateMergeRequestNoteOptions, _ ...clientgitlab.RequestOptionFunc) {
				body = *opt.Body
			}).Return(&clientgitlab.Note{ID: 1}, nil, nil).Once()
	}

	git := func(args ...string) string {
		GinkgoHelper()

		// a commit otherwise detaches a maintenance run, which can still be writing into
		// the repository when the temporary directory is removed.
		cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false", "-c", "maintenance.auto=false", "-c", "user.name=spec", "-c", "user.email=spec@test"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))

		return strings.TrimSpace(string(out))
	}

	write := func(path string, content string) {
		GinkgoHelper()

		Expect(os.MkdirAll(filepath.Dir(filepath.Join(repo, path)), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(repo, path), []byte(content), 0o644)).To(Succeed())
	}

	configMap := func(name string, value string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\n  namespace: apps\ndata:\n  value: " + value + "\n"
	}

	commit := func() string {
		GinkgoHelper()

		git("add", "-A")
		git("commit", "-q", "-m", "commit")

		return git("rev-parse", "HEAD")
	}

	BeforeEach(func() {
		repo = GinkgoT().TempDir()
		notes = mockgitlab.NewMockNotesAdapter(GinkgoT())
		body = ""
		mergeRequestIid = 7
		diffBase = func() string { return base }
		logEnabled = true
		targetBranchSha = ""

		git("init", "-q", "-b", "main")
		write("app/kustomization.yaml", "resources:\n  - kept.yaml\n  - removed.yaml\n")
		write("app/kept.yaml", configMap("kept", "before"))
		write("app/removed.yaml", configMap("removed", "gone"))
		write("same/kustomization.yaml", "resources:\n  - same.yaml\n")
		write("same/same.yaml", configMap("same", "same"))
		base = commit()

		previous := newNotes
		newNotes = func(_ gitlab.MergeRequestReportConfig) (gitlab.NotesAdapter, error) { return notes, nil }
		DeferCleanup(func() { newNotes = previous })
	})

	run := func(overlays ...string) error {
		GinkgoHelper()

		*P = Pipe{
			LoadRestrictor: string(LoadRestrictorNone),
			// the pipe sees both shas of a detached merge request pipeline, the target
			// branch one set but empty.
			TargetBranchSha: targetBranchSha,
			DiffBaseSha:     diffBase(),
		}
		P.ReportLog.Enabled = logEnabled
		P.MergeRequestReport = gitlab.MergeRequestReportConfig{
			Enabled:         true,
			Token:           "glpat-report",
			ApiUrl:          "https://gitlab.test/api/v4",
			ProjectId:       "group/project",
			MergeRequestIid: mergeRequestIid,
		}
		P.ReportMetadata.JobName = "kustomize"
		*C = Ctx{}
		setup.C.Cwd = repo
		setup.C.Overlays = []string{}
		for _, overlay := range overlays {
			setup.C.Overlays = append(setup.C.Overlays, filepath.Join(repo, overlay))
		}

		return tests.NewTaskListCli(tests.TaskListCli{
			AppName:     "pipe-kustomize",
			CommandName: "build",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					return New(p)
				},
			},
		}).Run()
	}

	It("notes the rendered resources the change adds, changes and removes per overlay", func() {
		write("app/kustomization.yaml", "resources:\n  - kept.yaml\n  - added.yaml\n")
		write("app/kept.yaml", configMap("kept", "after"))
		Expect(os.Remove(filepath.Join(repo, "app/removed.yaml"))).To(Succeed())
		write("app/added.yaml", configMap("added", "new"))
		write("fresh/kustomization.yaml", "resources:\n  - fresh.yaml\n")
		write("fresh/fresh.yaml", configMap("fresh", "new"))
		commit()
		expectCreate()

		Expect(run("app", "fresh", "same")).To(Succeed())

		Expect(body).To(ContainSubstring("## Rendered manifests against `" + base[:8] + "`"))
		Expect(body).To(ContainSubstring("Job: kustomize"))
		Expect(body).To(ContainSubstring("| `app` | 1 | 1 | 1 |"))
		Expect(body).To(ContainSubstring("| `fresh` | 1 | 0 | 0 |"))
		Expect(body).To(ContainSubstring("| `same` | 0 | 0 | 0 |"))
		Expect(body).To(ContainSubstring("4 manifest(s) changed."))
		Expect(body).To(ContainSubstring("\n<details open>\n<summary><code>app/apps/ConfigMap.core/kept.yaml</code></summary>\n\n```diff\n@@"))
		Expect(body).To(ContainSubstring("-  value: before\n+  value: after\n"))
		Expect(body).To(ContainSubstring("\n<details open>\n<summary><code>app/apps/ConfigMap.core/removed.yaml</code></summary>\n\n```diff\ndeleted file mode"))
		Expect(body).NotTo(ContainSubstring("same.yaml"))
		Expect(body).To(ContainSubstring("<!-- gitlab-pipes:mr-report:kustomize:"))

		Expect(git("worktree", "list", "--porcelain")).NotTo(ContainSubstring("kustomize-base-"))
	})

	It("notes a change that renders the same manifests", func() {
		write("same/README.md", "not rendered\n")
		commit()
		expectCreate()

		Expect(run("app", "same")).To(Succeed())

		Expect(body).To(ContainSubstring("| `same` | 0 | 0 | 0 |"))
		Expect(body).To(ContainSubstring("No changes."))
	})

	It("updates the note an earlier push left in place", func() {
		write("same/README.md", "not rendered\n")
		commit()
		earlier := &clientgitlab.Note{ID: 3, Body: "earlier\n\n<!-- gitlab-pipes:mr-report:kustomize:" + repo + " -->"}
		notes.EXPECT().ListMergeRequestNotes("group/project", mergeRequestIid, mock.Anything, mock.Anything).
			Return([]*clientgitlab.Note{earlier}, nil, nil).Once()
		notes.EXPECT().UpdateMergeRequestNote("group/project", mergeRequestIid, earlier.ID, mock.Anything, mock.Anything).
			Run(func(_ any, _ int64, _ int64, opt *clientgitlab.UpdateMergeRequestNoteOptions, _ ...clientgitlab.RequestOptionFunc) {
				body = *opt.Body
			}).Return(earlier, nil, nil).Once()

		Expect(run("app", "same")).To(Succeed())

		Expect(body).To(ContainSubstring("No changes."))
	})

	It("names an overlay the base can not render and still opens the note", func() {
		write("app/kustomization.yaml", "resources:\n  - missing.yaml\n")
		base = commit()
		write("app/kustomization.yaml", "resources:\n  - kept.yaml\n")
		commit()
		expectCreate()

		Expect(run("app")).To(Succeed())

		Expect(body).To(ContainSubstring("| can not render the base |"))
		Expect(body).To(ContainSubstring("can not be rendered on the base, so it is left out of the diff"))
	})

	It("reports in the job log alone when the merge request note is disabled", func() {
		write("app/kept.yaml", configMap("kept", "after"))
		commit()
		mergeRequestIid = 0

		Expect(run("app")).To(Succeed())

		Expect(git("worktree", "list", "--porcelain")).NotTo(ContainSubstring("kustomize-base-"))
	})

	It("diffs a merged results pipeline against the target branch", func() {
		write("app/kept.yaml", configMap("kept", "after"))
		target := commit()
		write("app/kept.yaml", configMap("kept", "later"))
		commit()
		targetBranchSha = target
		expectCreate()

		Expect(run("app")).To(Succeed())

		Expect(body).To(ContainSubstring("## Rendered manifests against `" + target[:8] + "`"))
		Expect(body).To(ContainSubstring("-  value: after\n+  value: later\n"))
	})

	It("stays out of a pipeline that has no base to diff against", func() {
		write("app/kept.yaml", configMap("kept", "after"))
		commit()
		diffBase = func() string { return "" }

		Expect(run("app")).To(Succeed())

		Expect(git("worktree", "list", "--porcelain")).NotTo(ContainSubstring("kustomize-base-"))
	})
})
