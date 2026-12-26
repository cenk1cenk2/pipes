package login

import (
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/urfave/cli/v3"
	"gitlab.kilic.dev/devops/pipes/internal/registry"
)

const (
	CategoryContainerRegistry = "Container Registry"
)

var Flags = CombineFlags(
	registry.NewFlags(registry.Options{
		Category:    CategoryContainerRegistry,
		Alias:       "KUSTOMIZE_CONTAINER_LOGIN",
		Destination: &P.Container,
	}),
	[]cli.Flag{
		&cli.StringFlag{
			Name:        "kustomize.helm-registry-config",
			Sources:     cli.EnvVars("HELM_REGISTRY_CONFIG"),
			Value:       filepath.Join(os.TempDir(), "pipe-kustomize", "registry", "config.json"),
			Hidden:      true,
			Destination: &P.HelmRegistryConfig,
		},
	},
)
