package test

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust test", func() {
	// a package level flag reads its environment only on the first parse, so the pipe is seeded.
	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "services/web", Env: map[string]string{"CARGO_HOME": "/builds/.cargo"}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "test",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(test(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("runs the tests of the workspace with cargo", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Runner: string(RunnerCargo), Args: "--workspace --no-fail-fast"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"test", "--workspace", "--no-fail-fast"}))
		Expect(invocation.Dir).To(Equal("services/web"))
	})

	It("runs the tests with nextest when the pipeline asked for it", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Runner: string(RunnerNextest), Args: "--workspace"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Args).To(Equal([]string{"nextest", "run", "--workspace"}))
	})
})
