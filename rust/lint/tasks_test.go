package lint

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust lint", func() {
	// a package level flag reads its environment only on the first parse, so the pipe is seeded.
	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "services/web", Env: map[string]string{"CARGO_HOME": "/builds/.cargo"}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "lint",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(format(tl).Job(), clippy(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("checks the formatting before it denies the warnings of clippy", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Format: true, Args: "--workspace --all-targets", ClippyArgs: "-D warnings -A clippy::module_inception"})).To(Succeed())

		invocations := runner.Invocations()
		Expect(invocations).To(HaveLen(2))
		Expect(invocations[0].Args).To(Equal([]string{"fmt", "--all", "--check"}))
		Expect(invocations[1].Args).To(Equal([]string{"clippy", "--workspace", "--all-targets", "--", "-D", "warnings", "-A", "clippy::module_inception"}))
		Expect(invocations[1].Dir).To(Equal("services/web"))
	})

	It("runs clippy alone without a separator when neither formatting nor lint levels are asked for", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Args: "--package web"})).To(Succeed())

		invocations := runner.Invocations()
		Expect(invocations).To(HaveLen(1))
		Expect(invocations[0].Args).To(Equal([]string{"clippy", "--package", "web"}))
	})
})
