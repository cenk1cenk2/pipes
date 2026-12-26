package login

import (
	"gitlab.kilic.dev/devops/pipes/internal/registry"
)

const (
	CategoryHelmRegistry = "Helm Registry"
)

var Flags = registry.NewFlags(registry.Options{
	Category:    CategoryHelmRegistry,
	Alias:       "HELM_LOGIN",
	Destination: &P.Container,
})
