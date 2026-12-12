package publish

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust publish", func() {
	// a package level flag reads its environment only on the first parse, so the pipe is seeded.
	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "crates", Env: map[string]string{"CARGO_REGISTRIES_KILIC_TOKEN": "token"}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "publish",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(publish(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("publishes the whole workspace to crates.io when no packages are selected", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Args: "--locked"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"publish", "--workspace", "--locked"}))
		Expect(invocation.Dir).To(Equal("crates"))
		Expect(invocation.Env).To(ContainElement("CARGO_REGISTRIES_KILIC_TOKEN=token"))
	})

	It("checks the selected packages against the named registry without uploading them", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Registry: "kilic", Packages: []string{"contracts", "runtime"}, DryRun: true})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Args).To(Equal([]string{"publish", "--package", "contracts", "--package", "runtime", "--registry", "kilic", "--dry-run"}))
	})
})
