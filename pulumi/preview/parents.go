package preview

import (
	"cmp"
	"slices"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
)

type parentIndex map[resource.URN]planNode

type planNode struct {
	old       stateResource
	previous  resource.URN
	replaced  bool
	parent    resource.URN
	component bool
	label     string
}

// The plan omits goals on deletes and can split an aliased replacement over two URNs.
func resolveParents(plan apitype.DeploymentPlanV1, state map[string]stateResource) parentIndex {
	parents := parentIndex{}
	for key, old := range state {
		urn := resource.URN(key)
		parents[urn] = planNode{
			old: old, parent: resource.URN(old.Parent),
			component: !old.Custom && urn.IsValid() && urn.Type() != resource.RootStackType,
			label:     reportLabel(old.Inputs["reportLabel"]),
		}
	}

	for urn, entry := range plan.ResourcePlans {
		goal := entry.Goal
		if goal == nil || !urn.IsValid() || urn.Type() == resource.RootStackType {
			continue
		}

		node, found := parents[urn]
		if !found {
			for _, alias := range previousURNs(urn, goal) {
				old, exists := state[string(alias)]
				if previous, planned := plan.ResourcePlans[alias]; planned {
					if previous.Goal != nil || len(previous.Steps) != 1 || previous.Steps[0] != "delete-replaced" {
						continue
					}
					original := parents[alias]
					original.parent = goal.Parent
					original.replaced = slices.Contains(entry.Steps, "replace") && slices.Contains(entry.Steps, "create-replacement")
					parents[alias] = original
				} else if !exists {
					continue
				}
				node.previous = alias
				node.old = old
				break
			}
		}

		node.parent = goal.Parent
		node.component = !goal.Custom
		diff := goal.InputDiff
		label := node.old.Inputs["reportLabel"]
		if value, ok := diff.Updates["reportLabel"]; ok {
			label = value
		} else if value, ok := diff.Adds["reportLabel"]; ok {
			label = value
		} else if slices.Contains(diff.Deletes, "reportLabel") {
			label = nil
		}
		node.label = reportLabel(label)
		parents[urn] = node
	}

	return parents
}

func previousURNs(urn resource.URN, goal *apitype.GoalV1) []resource.URN {
	aliases := slices.Clone(goal.AliasURNs)
	for _, alias := range goal.Aliases {
		if alias.URN != "" {
			aliases = append(aliases, alias.URN)
			continue
		}
		parent := cmp.Or(alias.Parent, goal.Parent)
		var parentType tokens.Type
		if !alias.NoParent && parent.IsValid() {
			parentType = parent.QualifiedType()
		}
		aliases = append(aliases, resource.NewURN(
			cmp.Or(tokens.QName(alias.Stack), urn.Stack()), cmp.Or(tokens.PackageName(alias.Project), urn.Project()),
			parentType, cmp.Or(tokens.Type(alias.Type), urn.Type()), cmp.Or(alias.Name, urn.Name()),
		))
	}
	return aliases
}

func reportLabel(value any) string {
	label, _ := value.(string)
	if label == computedValuePlaceholder {
		return ""
	}
	return strings.Join(strings.Fields(label), " ")
}

func (parents parentIndex) path(urn resource.URN) []terraform.Parent {
	var path []terraform.Parent
	seen := map[resource.URN]bool{urn: true}
	for parent := parents[urn].parent; parent.IsValid() && parent.Type() != resource.RootStackType; parent = parents[parent].parent {
		if seen[parent] {
			return nil
		}
		seen[parent] = true
		path = append(path, terraform.Parent{Key: string(parent), Name: parents.name(parent)})
	}
	slices.Reverse(path)

	return path
}

func (parents parentIndex) name(urn resource.URN) string {
	name := pulumiResourceName(string(urn.Type()), urn.Name())
	if label := parents[urn].label; label != "" {
		return label + " (" + name + ")"
	}
	return name
}
