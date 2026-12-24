package install

import (
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust install", func() {
	var home string

	// a package level flag reads its environment only on the first parse, so the pipe is seeded.
	run := func(runner *tests.TestingCommandRunner, pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: "services/web", Env: map[string]string{"CARGO_HOME": home}}

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "install",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(fetch(tl).Job(), prune(tl).Job())
						})
				},
			},
		}).Run()
	}

	BeforeEach(func() {
		home = GinkgoT().TempDir()
	})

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

	It("prunes the downloads the fetch did not unpack", func() {
		index := "index.crates.io-1949cf8c6b5b557f"

		for _, dir := range []string{
			filepath.Join("registry", "src", index, "serde-1.0.230"),
			filepath.Join("git", "checkouts", "plumber-0123456789abcdef"),
			filepath.Join("git", "db", "plumber-0123456789abcdef"),
			filepath.Join("git", "db", "stale-0123456789abcdef"),
			filepath.Join("registry", "cache", index),
		} {
			Expect(os.MkdirAll(filepath.Join(home, dir), 0o755)).To(Succeed())
		}

		for _, crate := range []string{"serde-1.0.230.crate", "serde-1.0.229.crate"} {
			Expect(os.WriteFile(filepath.Join(home, "registry", "cache", index, crate), nil, 0o600)).To(Succeed())
		}

		Expect(run(fixtures.Runner(), Pipe{Locked: true})).To(Succeed())

		Expect(filepath.Join(home, "registry", "cache", index, "serde-1.0.230.crate")).To(BeAnExistingFile())
		Expect(filepath.Join(home, "registry", "cache", index, "serde-1.0.229.crate")).NotTo(BeAnExistingFile())
		Expect(filepath.Join(home, "git", "db", "plumber-0123456789abcdef")).To(BeADirectory())
		Expect(filepath.Join(home, "git", "db", "stale-0123456789abcdef")).NotTo(BeADirectory())
	})
})
