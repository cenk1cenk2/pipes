package build

import (
	"fmt"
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

var _ = Describe("Rust build", func() {
	var target string

	clean := tests.TestingCommandResponse{
		Name: "cargo",
		Match: func(invocation CommandInvocation) bool {
			return invocation.Args[0] == "clean"
		},
	}

	messages := func(target string) string {
		GinkgoHelper()

		lines := []string{
			`{"reason":"compiler-artifact","target":{"kind":["lib"],"name":"contracts"},"executable":null}`,
			fmt.Sprintf(`{"reason":"compiler-artifact","target":{"kind":["bin"],"name":"web"},"executable":%q}`, filepath.Join(target, "release", "web")),
			fmt.Sprintf(`{"reason":"compiler-artifact","target":{"kind":["test"],"name":"web"},"executable":%q}`, filepath.Join(target, "release", "deps", "web-0123456789abcdef")),
			`{"reason":"build-finished","success":true}`,
		}

		return strings.Join(lines, "\n") + "\n"
	}

	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: GinkgoT().TempDir(), Env: map[string]string{"CARGO_TARGET_DIR": target}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "build",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					return New(p)
				},
			},
		}).Run()
	}

	BeforeEach(func() {
		target = GinkgoT().TempDir()
	})

	It("builds the selected binaries with the profile", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: messages(target)})

		Expect(run(runner, Pipe{Profile: "release", Packages: []string{"web"}, Binaries: []string{"web"}, Args: "--locked"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"build", "--profile", "release", "--message-format=json-render-diagnostics", "--package", "web", "--bin", "web", "--locked"}))
		Expect(invocation.Dir).To(Equal(setup.C.Cwd))
	})

	It("cleans the project out of the cached target directory before it builds the binaries", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: messages(target)})

		Expect(run(runner, Pipe{Profile: "ci", Args: "--target musl --locked"})).To(Succeed())

		invocations := runner.Invocations()
		Expect(invocations).To(HaveLen(2))
		Expect(invocations[0].Args).To(Equal([]string{"clean", "--workspace", "--profile", "ci", "--target", "musl", "--locked"}))
		Expect(invocations[1].Args).To(ContainElement("build"))
	})

	It("records the size of the target directory with the build in it", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{
			Name: "cargo",
			Match: func(_ CommandInvocation) bool {
				Expect(os.MkdirAll(filepath.Join(target, "release"), 0o755)).To(Succeed())
				Expect(os.WriteFile(filepath.Join(target, "release", "web"), []byte(strings.Repeat("x", 1000)), 0o755)).To(Succeed())

				return true
			},
			Stdout: messages(target),
		})

		Expect(run(runner, Pipe{Profile: "release"})).To(Succeed())

		Expect(os.ReadFile(filepath.Join(target, ".pipe-rust-size"))).To(BeEquivalentTo("1000"))
	})

	It("fails a build that produces no binary", func() {
		harness := fmt.Sprintf(
			`{"reason":"compiler-artifact","target":{"kind":["test"],"name":"web"},"executable":%q}`,
			filepath.Join(target, "release", "deps", "web-0123456789abcdef"),
		)
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: harness + "\n"})

		Expect(run(runner, Pipe{Profile: "release"})).NotTo(Succeed())
	})
})
