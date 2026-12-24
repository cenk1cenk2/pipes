package test

import (
	"os"
	"path/filepath"
	"strings"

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
	runIn := func(runner *tests.TestingCommandRunner, pipe Pipe, target string) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "services/web", Env: map[string]string{"CARGO_HOME": "/builds/.cargo", "CARGO_TARGET_DIR": target}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "test",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					return New(p)
				},
			},
		}).Run()
	}

	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		return runIn(runner, pipe, "")
	}

	It("runs the tests of the workspace with cargo, which writes no JUnit report", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Runner: string(RunnerCargo), JUnit: "junit.xml", Args: "--workspace --no-fail-fast"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"test", "--workspace", "--no-fail-fast"}))
		Expect(invocation.Dir).To(Equal("services/web"))
	})

	DescribeTable("cleans the project out of a target directory it caches, for the profile of the tests",
		func(runner string, args string, clean []string) {
			commands := fixtures.Runner()

			Expect(runIn(commands, Pipe{Runner: runner, Args: args}, GinkgoT().TempDir())).To(Succeed())

			invocations := commands.Invocations()
			Expect(invocations).To(HaveLen(2))
			Expect(invocations[1].Args).To(Equal(clean))
			Expect(invocations[1].Dir).To(Equal("services/web"))
		},
		Entry("cargo", string(RunnerCargo), "--profile ci", []string{"clean", "--workspace", "--profile", "ci"}),
		Entry("nextest", string(RunnerNextest), "--release --profile junit", []string{"clean", "--workspace", "--release"}),
	)

	It("runs the tests with nextest bare when no JUnit report is asked for", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Runner: string(RunnerNextest), Args: "--workspace"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Args).To(Equal([]string{"nextest", "run", "--workspace"}))
	})

	It("has nextest write the JUnit report inside the working directory", func() {
		runner := fixtures.Runner()

		Expect(run(runner, Pipe{Runner: string(RunnerNextest), JUnit: "reports/junit.xml", Args: "--workspace"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Args).To(HaveLen(5))
		Expect(invocation.Args[:3]).To(Equal([]string{"nextest", "run", "--tool-config-file"}))
		Expect(invocation.Args[4]).To(Equal("--workspace"))

		tool, config, found := strings.Cut(invocation.Args[3], ":")
		Expect(found).To(BeTrue())
		Expect(tool).To(Equal("pipe-rust"))
		Expect(filepath.IsAbs(config)).To(BeTrue())
		DeferCleanup(os.Remove, config)

		wd, err := os.Getwd()
		Expect(err).NotTo(HaveOccurred())

		content, err := os.ReadFile(config)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(Equal("[profile.default.junit]\npath = \"" + wd + "/services/web/reports/junit.xml\"\n"))
	})
})
