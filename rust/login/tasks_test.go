package login

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/rust/setup"
	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Rust login", func() {
	run := func(pipe Pipe) error {
		GinkgoHelper()

		*P = pipe
		*setup.C = setup.Ctx{Cwd: ".", Env: map[string]string{"CARGO_HOME": "/builds/.cargo"}}

		return fixtures.Cli(fixtures.Runner(), tests.TaskListCli{
			AppName:     "pipe-rust",
			CommandName: "login",
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					tl := &TaskList{}

					return tl.New(p).
						SetRuntimeDepth(3).
						Set(func(tl *TaskList) Job {
							return JobSequence(login(tl).Job())
						})
				},
			},
		}).Run()
	}

	It("hands the tokens and the indexes to cargo through its environment", func() {
		Expect(run(Pipe{Registries: []Registry{
			{Token: "crates-io-token"},
			{Token: "kilic-token", Registry: "kilic-crates", Index: "sparse+https://crates.kilic.dev/index/"},
			{Token: "mirror-token", Registry: "mirror"},
		}})).To(Succeed())

		Expect(setup.C.Env).To(Equal(map[string]string{
			"CARGO_HOME":                          "/builds/.cargo",
			"CARGO_REGISTRY_TOKEN":                "crates-io-token",
			"CARGO_REGISTRIES_KILIC_CRATES_TOKEN": "kilic-token",
			"CARGO_REGISTRIES_KILIC_CRATES_INDEX": "sparse+https://crates.kilic.dev/index/",
			"CARGO_REGISTRIES_MIRROR_TOKEN":       "mirror-token",
		}))
	})
})
