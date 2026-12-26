package login

import (
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/urfave/cli/v3"

	"gitlab.kilic.dev/devops/pipes/tests/fixtures"
)

var _ = Describe("Helm registry config", func() {
	run := func(environment map[string]string) (string, bool) {
		GinkgoHelper()

		previous := *P
		DeferCleanup(func() { *P = previous })
		GinkgoT().Setenv("KUSTOMIZE_CONTAINER_LOGIN", `[{uri: ghcr.io, username: user, password: secret}]`)

		Expect(fixtures.Cli(fixtures.Runner(), tests.TaskListCli{
			Flags:              Flags,
			AppName:            "pipe-kustomize",
			CommandName:        "build",
			WithoutEnvironment: []string{"HELM_REGISTRY_CONFIG"},
			Environment:        environment,
			TaskLists: []tests.TaskListFactory{
				func(p *Plumber, _ *cli.Command) *TaskList {
					return New(p)
				},
			},
		}).Run()).To(Succeed())

		return os.LookupEnv("HELM_REGISTRY_CONFIG")
	}

	It("is pinned for the build when the pipeline sets none", func() {
		config, ok := run(nil)

		Expect(ok).To(BeTrue())
		Expect(config).To(Equal(filepath.Join(os.TempDir(), "pipe-kustomize", "registry", "config.json")))
	})

	DescribeTable(
		"stays as the pipeline set it",
		func(value string) {
			config, ok := run(map[string]string{"HELM_REGISTRY_CONFIG": value})

			Expect(ok).To(BeTrue())
			Expect(config).To(Equal(value))
		},
		Entry("to a path", "/custom/config.json"),
		Entry("to nothing", ""),
	)
})
