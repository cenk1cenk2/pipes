package target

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

var _ = Describe("Rust target", func() {
	var dir string

	run := func(runner *tests.TestingCommandRunner) error {
		GinkgoHelper()

		*setup.C = setup.Ctx{Env: map[string]string{"CARGO_TARGET_DIR": dir}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "target",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(
								Reset(tl).Job(),
								Clean(tl, func() ([]string, error) { return []string{"--release"}, nil }).Job(),
								Record(tl).Job(),
							)
						})
				},
			},
		}).Run()
	}

	commands := func(runner *tests.TestingCommandRunner) []string {
		found := []string{}
		for _, invocation := range runner.Invocations() {
			found = append(found, strings.Join(invocation.Args, " "))
		}

		return found
	}

	write := func(file string, content string) {
		GinkgoHelper()

		Expect(os.MkdirAll(dir, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600)).To(Succeed())
	}

	BeforeEach(func() {
		dir = filepath.Join(GinkgoT().TempDir(), "target")
	})

	DescribeTable("starts over only when the directory outgrew its last clean build",
		func(recorded string, size int, commandsRun []string) {
			if size > 0 {
				write("unit", strings.Repeat("x", size))
			}
			if recorded != "" {
				write(marker, recorded)
			}

			runner := fixtures.Runner()

			Expect(run(runner)).To(Succeed())
			Expect(commands(runner)).To(Equal(commandsRun))
		},
		Entry("empty", "", 0, []string{"clean --workspace --release"}),
		Entry("within the limit", "1000", 1400, []string{"clean --workspace --release"}),
		Entry("over the limit", "1000", 1600, []string{"clean", "clean --workspace --release"}),
		Entry("without a recorded size", "", 10, []string{"clean", "clean --workspace --release"}),
		Entry("with an unreadable size", "broken", 10, []string{"clean", "clean --workspace --release"}),
	)

	It("records the size once and keeps it until the directory starts over", func() {
		write("unit", strings.Repeat("x", 1000))
		Expect(run(fixtures.Runner())).To(Succeed())
		Expect(os.ReadFile(filepath.Join(dir, marker))).To(BeEquivalentTo("1000"))

		write("unit", strings.Repeat("x", 1200))
		Expect(run(fixtures.Runner())).To(Succeed())
		Expect(os.ReadFile(filepath.Join(dir, marker))).To(BeEquivalentTo("1000"))
	})

	It("cleans nothing without a target directory of its own", func() {
		dir = ""
		runner := fixtures.Runner()

		Expect(run(runner)).To(Succeed())
		Expect(runner.Invocations()).To(BeEmpty())
	})

	It("does not fail the job when cargo can not clean", func() {
		write("unit", "x")
		failure := tests.TestingCommandFailure(101)

		Expect(run(fixtures.Runner(
			tests.TestingCommandResponse{Name: "cargo", Args: []string{"clean"}, Result: &failure},
			tests.TestingCommandResponse{Name: "cargo", Args: []string{"clean", "--workspace", "--release"}, Result: &failure},
		))).To(Succeed())
	})

	DescribeTable("selects what the build compiled",
		func(args string, profile string, selection string) {
			Expect(Selection(strings.Fields(args), profile)).To(Equal(strings.Fields(selection)))
		},
		Entry("nothing", "--workspace --all-features", "--profile", ""),
		Entry("release", "--workspace -r", "--profile", "--release"),
		Entry("profile and targets", "--profile ci --target a --target=b --all-features", "--profile", "--profile ci --target a --target b"),
		Entry("the restrictions on the lockfile and the network", "--workspace --locked --offline --frozen", "--profile", "--locked --offline --frozen"),
		Entry("the cargo profile of nextest", "--profile ci --cargo-profile=release", "--cargo-profile", "--profile release"),
		Entry("arguments of the harness", "--workspace -- --release", "--profile", ""),
	)
})
