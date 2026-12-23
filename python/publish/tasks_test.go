package publish

import (
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/python/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Python publish", func() {
	var runner *tests.TestingCommandRunner

	run := func(tag string, pipe Pipe, files ...string) error {
		GinkgoHelper()
		GinkgoT().Setenv("CI_COMMIT_TAG", tag)
		*P = pipe
		*setup.C = setup.Ctx{Cwd: "projects/api", Env: map[string]string{"UV_PUBLISH_TOKEN": "secret"}}
		runner = fixtures.Runner(tests.TestingCommandResponse{Match: func(cmd CommandInvocation) bool {
			if cmd.Args[0] != "build" {
				return false
			}
			for _, file := range files {
				Expect(os.WriteFile(filepath.Join(cmd.Args[2], file), nil, 0o600)).To(Succeed())
			}

			return true
		}})

		return fixtures.Cli(runner, tests.TaskListCli{
			AppName:     "pipe-python",
			CommandName: "publish",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList { return New(p) },
			},
		}).Run()
	}

	It("uploads only the fresh distributions from the working directory", func() {
		Expect(run("v1.0.0", Pipe{}, "api-1.0.0.tar.gz", "api-1.0.0-py3-none-any.whl", ".gitignore")).To(Succeed())

		commands := runner.Invocations()
		Expect(commands).To(HaveLen(2))
		dir := commands[0].Args[2]
		Expect(commands[0].Args).To(Equal([]string{"build", "--out-dir", dir}))
		Expect(commands[0].Dir).To(Equal(setup.C.Cwd))
		Expect(commands[1].Dir).To(Equal(setup.C.Cwd))
		Expect(commands[1].Env).To(ContainElement("UV_PUBLISH_TOKEN=secret"))
		Expect(commands[1].Args).To(Equal([]string{"publish", filepath.Join(dir, "api-1.0.0-py3-none-any.whl"), filepath.Join(dir, "api-1.0.0.tar.gz")}))
		Expect(dir).NotTo(BeADirectory())
	})

	It("builds only the tagged member and asks uv to dry-run", func() {
		Expect(run("api-core@1.0.0", Pipe{DryRun: true}, "api_core-1.0.0.tar.gz")).To(Succeed())

		commands := runner.Invocations()
		Expect(commands[0].Args).To(ContainElements("--package", "api-core"))
		Expect(commands[1].Args).To(ContainElement("--dry-run"))
	})

	DescribeTable("matches release tags to PEP 440 distributions", func(tag string, version string) {
		Expect(run(tag, Pipe{}, "api_core-"+version+".tar.gz", "api_core-"+version+"-py3-none-any.whl")).To(Succeed())
		Expect(runner.Invocations()).To(HaveLen(2))
	},
		Entry("workspace alpha", "api-core@1.0.0-alpha.2", "1.0.0a2"),
		Entry("prefixed beta", "v1.0.0-beta.1", "1.0.0b1"),
		Entry("release candidate", "1.0.0-rc.12", "1.0.0rc12"),
	)

	DescribeTable("refuses a different release before upload", func(tag string, version string) {
		Expect(run(tag, Pipe{}, "api_core-"+version+".tar.gz")).NotTo(Succeed())
		Expect(runner.Invocations()).To(HaveLen(1))
	},
		Entry("another number", "v1.0.0-beta.1", "1.0.0b2"),
		Entry("another kind", "api-core@1.0.0-alpha.2", "1.0.0b2"),
		Entry("stable build under a prerelease tag", "1.0.0-rc.1", "1.0.0"),
		Entry("prerelease build under a stable tag", "v1.0.0", "1.0.0rc1"),
		Entry("unsupported tag format", "v1.0.0b1", "1.0.0b1"),
	)

	It("refuses a package override that disagrees with the tag", func() {
		Expect(run("api@1.0.0", Pipe{Package: "other"})).NotTo(Succeed())
		Expect(runner.Invocations()).To(BeEmpty())
	})

	DescribeTable("refuses the whole upload", func(files ...string) {
		Expect(run("api@1.0.0", Pipe{}, files...)).NotTo(Succeed())
		Expect(runner.Invocations()).To(HaveLen(1))
	},
		Entry("when uv would fall back to dist", ".gitignore"),
		Entry("when versions differ", "api-1.0.0.tar.gz", "api-1.0.1-py3-none-any.whl"),
		Entry("when packages differ", "api-1.0.0.tar.gz", "other-1.0.0.tar.gz"),
	)
})
