package login

import (
	"context"
	"fmt"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/rust/setup"
)

// cargo reads the credentials from its environment, so they reach every command the
// pipe runs and never land in the cargo home that the pipelines cache.
func login(tl *TaskList) *Task {
	return tl.CreateTask("login").
		ShouldDisable(func(_ *Task) bool {
			return len(P.Registries) == 0
		}).
		Set(func(_ context.Context, t *Task) error {
			for _, registry := range P.Registries {
				if registry.Registry == "" {
					t.Log.Info("Logging in to the registry: crates.io")

					setup.C.Env["CARGO_REGISTRY_TOKEN"] = registry.Token

					continue
				}

				t.Log.Info(fmt.Sprintf("Logging in to the registry: %s", registry.Registry))

				// cargo spells the name of a registry in its environment upper case, with every dash as an underscore.
				prefix := fmt.Sprintf("CARGO_REGISTRIES_%s", strings.ToUpper(strings.ReplaceAll(registry.Registry, "-", "_")))

				setup.C.Env[prefix+"_TOKEN"] = registry.Token

				if registry.Index != "" {
					setup.C.Env[prefix+"_INDEX"] = registry.Index
				}
			}

			return nil
		})
}
