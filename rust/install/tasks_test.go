package install

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust install", func() {
	// a package level flag reads its environment only on the first parse, so the pipe is seeded.
	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "services/web", Env: map[string]string{"CARGO_HOME": "/builds/.cargo"}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "install",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(fetch(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("fetches against a lockfile that has to be up to date", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Locked: true, Args: "--target 'x86_64-unknown-linux-musl'"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"fetch", "--locked", "--target", "x86_64-unknown-linux-musl"}))
		Expect(invocation.Dir).To(Equal("services/web"))
	})

	It("lets cargo update the lockfile when the pipeline asked for it", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Args).To(Equal([]string{"fetch"}))
	})
})
