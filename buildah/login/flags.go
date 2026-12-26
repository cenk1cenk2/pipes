package login

import (
	"gitlab.kilic.dev/devops/pipes/internal/registry"
)

const (
	CategoryContainerRegistry = "Container Registry"
)

var Flags = registry.NewFlags(registry.Options{
	Category:    CategoryContainerRegistry,
	Destination: &P.Container,
})
