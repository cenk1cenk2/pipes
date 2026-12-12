package setup

import (
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust environment", func() {
	run := func(pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*C = Ctx{Env: map[string]string{}}

		return fixtures.Cli(fixtures.Runner(), tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "setup",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(env(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("pins the home and the target directory of cargo to absolute directories", func() {
		Expect(run(Pipe{Cache: ".cargo", TargetDir: "target"})).To(Succeed())

		home, err := filepath.Abs(".cargo")
		Expect(err).NotTo(HaveOccurred())
		target, err := filepath.Abs("target")
		Expect(err).NotTo(HaveOccurred())
		Expect(C.Env).To(Equal(map[string]string{"CARGO_HOME": home, "CARGO_TARGET_DIR": target}))
	})

	It("leaves the directories of the environment alone when none are given", func() {
		Expect(run(Pipe{})).To(Succeed())

		Expect(C.Env).To(BeEmpty())
	})
})
