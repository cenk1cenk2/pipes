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
		*C = Ctx{}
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

		for _, file := range []string{filepath.Join("release", "web"), filepath.Join("release", "deps", "web-0123456789abcdef")} {
			Expect(os.MkdirAll(filepath.Dir(filepath.Join(target, file)), 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(target, file), []byte(file), 0o755)).To(Succeed())
		}

		Expect(os.WriteFile(filepath.Join(target, ".pipe-rust-size"), []byte("1000000"), 0o600)).To(Succeed())
	})

	It("builds the selected binaries with the profile", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: messages(target)})

		Expect(run(runner, Pipe{Profile: "release", Packages: []string{"web"}, Binaries: []string{"web"}, Args: "--locked", Output: "dist"})).To(Succeed())

		invocation, ok := runner.LastInvocation()
		Expect(ok).To(BeTrue())
		Expect(invocation.Name).To(Equal("cargo"))
		Expect(invocation.Args).To(Equal([]string{"build", "--profile", "release", "--message-format=json-render-diagnostics", "--package", "web", "--bin", "web", "--locked"}))
		Expect(invocation.Dir).To(Equal(setup.C.Cwd))
	})

	It("copies only the binaries into the output directory of the project", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: messages(target)})

		Expect(run(runner, Pipe{Profile: "release", Output: "dist"})).To(Succeed())

		entries, err := os.ReadDir(filepath.Join(setup.C.Cwd, "dist"))
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
		Expect(entries[0].Name()).To(Equal("web"))

		info, err := entries[0].Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm() & 0o111).NotTo(BeZero())

		contents, err := os.ReadFile(filepath.Join(setup.C.Cwd, "dist", "web"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(contents)).To(Equal(filepath.Join("release", "web")))
	})

	It("cleans the project out of the cached target directory before it builds the binaries", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: messages(target)})

		Expect(run(runner, Pipe{Profile: "ci", Args: "--target musl --locked", Output: "dist"})).To(Succeed())

		invocations := runner.Invocations()
		Expect(invocations).To(HaveLen(2))
		Expect(invocations[0].Args).To(Equal([]string{"clean", "--workspace", "--profile", "ci", "--target", "musl", "--locked"}))
		Expect(invocations[1].Args).To(ContainElement("build"))
	})

	It("records the size of the target directory with the build in it", func() {
		target = filepath.Join(GinkgoT().TempDir(), "target")

		runner := fixtures.Runner(clean, tests.TestingCommandResponse{
			Name: "cargo",
			Match: func(_ CommandInvocation) bool {
				Expect(os.MkdirAll(filepath.Join(target, "release"), 0o755)).To(Succeed())
				Expect(os.WriteFile(filepath.Join(target, "release", "web"), []byte(strings.Repeat("x", 1000)), 0o755)).To(Succeed())

				return true
			},
			Stdout: messages(target),
		})

		Expect(run(runner, Pipe{Profile: "release", Output: "dist"})).To(Succeed())

		Expect(os.ReadFile(filepath.Join(target, ".pipe-rust-size"))).To(BeEquivalentTo("1000"))
	})

	It("fails a build that produces no binary", func() {
		runner := fixtures.Runner(clean, tests.TestingCommandResponse{Name: "cargo", Stdout: `{"reason":"build-finished","success":true}` + "\n"})

		Expect(run(runner, Pipe{Profile: "release", Output: "dist"})).NotTo(Succeed())

		Expect(filepath.Join(setup.C.Cwd, "dist")).NotTo(BeADirectory())
	})
})
