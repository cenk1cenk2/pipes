package plan

import (
	json "encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
)

var reportLabels = iac.Labels{
	Target:      "State",
	Outputs:     "Outputs",
	ToolVersion: "Terraform version",
	Apply:       "Terraform apply",
}

var mergeRequestReportActionOrder = []string{
	"create",
	"update",
	"delete",
	"replace",
	"create+forget",
	"forget+create",
	"move",
	"read",
	"import",
	"forget",
	"unknown",
}

func parseTerraformShowPlan(output []byte, metadata iac.Metadata) (iac.Report, error) {
	plan, err := decodeTerraformShowPlan(output)
	if err != nil {
		return iac.Report{}, err
	}

	metadata.ToolVersion = plan.TerraformVersion
	metadata.PlanTime = plan.Timestamp
	metadata.PlanSchema = plan.FormatVersion

	resources := map[string][]iac.Resource{}
	for _, change := range plan.ResourceChanges {
		if change == nil || change.Change == nil {
			continue
		}

		action := terraformChangeAction(change.Change.Actions)
		moved := change.PreviousAddress != "" && change.PreviousAddress != change.Address

		resource := iac.Resource{
			Name:    change.Address,
			Changes: resourceChanges(change.Change),
		}
		if moved {
			resource.PreviousName = change.PreviousAddress
		}

		details := []string{}
		if change.DeposedKey != "" {
			details = append(details, "deposed object "+change.DeposedKey)
		}

		switch {
		case change.Change.Actions.DestroyBeforeCreate():
			resource.ReplacementOrder = "destroy before create"
		case change.Change.Actions.CreateBeforeDestroy():
			resource.ReplacementOrder = "create before destroy"
		}
		if resource.ReplacementOrder != "" {
			details = append(details, resource.ReplacementOrder)
		}

		if reason := actionReason(change); reason != "" {
			details = append(details, reason)
		}

		importing := change.Change.Importing
		if importing != nil {
			resource.Imported = true
			if importing.ID != "" {
				details = append(details, "imported from "+importing.ID)
			} else {
				details = append(details, "imported by identity "+iac.FormatValue(importing.Identity))
			}
		}

		resource.Detail = strings.Join(details, ", ")

		if action == "no-op" {
			switch {
			case importing != nil:
				action = "import"
			case moved:
				action = "move"
			default:
				continue
			}
		}
		resources[action] = append(resources[action], resource)
	}

	outputs := map[string][]iac.Output{}
	for name, change := range plan.OutputChanges {
		if change == nil {
			continue
		}

		action := terraformChangeAction(change.Actions)
		if action == "no-op" {
			continue
		}

		outputs[action] = append(outputs[action], iac.Output{Name: name})
	}

	return iac.Report{
		Title:    "Terraform plan report",
		Labels:   reportLabels,
		Metadata: metadata,
		Actions:  mergeRequestReportActions(resources, outputs),
	}, nil
}

func decodeTerraformShowPlan(output []byte) (tfjson.Plan, error) {
	var plan tfjson.Plan

	if err := json.Unmarshal(output, &plan, json.RejectUnknownMembers(true)); err != nil {
		return tfjson.Plan{}, fmt.Errorf("parse terraform show -json output: %w", err)
	}
	if err := plan.Validate(); err != nil {
		return tfjson.Plan{}, fmt.Errorf("validate terraform show -json output: %w", err)
	}

	return plan, nil
}

func terraformChangeAction(actions tfjson.Actions) string {
	if len(actions) == 0 {
		return "unknown"
	}

	if actions.Replace() {
		return "replace"
	}

	names := make([]string, 0, len(actions))
	for _, action := range actions {
		names = append(names, string(action))
	}

	return strings.Join(names, "+")
}

// actionReason is the note Terraform prints under a resource it replaces or destroys
// for a reason the attribute changes do not show.
func actionReason(change *tfjson.ResourceChange) string {
	switch change.ActionReason {
	case tfjson.ActionReasonReplaceBecauseTainted:
		return "tainted"
	case tfjson.ActionReasonReplaceByRequest:
		return "replaced as requested"
	case tfjson.ActionReasonReplaceByTriggers:
		return "replaced due to changes in replace_triggered_by"
	case tfjson.ActionReasonDeleteBecauseNoResourceConfig:
		return fmt.Sprintf("because %s.%s is not in configuration", change.Type, change.Name)
	case tfjson.ActionReasonDeleteBecauseNoMoveTarget:
		return "target is not in configuration"
	case tfjson.ActionReasonDeleteBecauseNoModule:
		return fmt.Sprintf("because %s is not in configuration", change.ModuleAddress)
	case tfjson.ActionReasonDeleteBecauseWrongRepetition:
		switch change.Index.(type) {
		case nil:
			return "because resource uses count or for_each"
		case float64:
			return "because resource does not use count"
		case string:
			return "because resource does not use for_each"
		}
	case tfjson.ActionReasonDeleteBecauseCountIndex:
		return fmt.Sprintf("because index [%s] is out of range for count", iac.FormatValue(change.Index))
	case tfjson.ActionReasonDeleteBecauseEachKey:
		return fmt.Sprintf("because key [%s] is not in for_each map", iac.FormatValue(change.Index))
	}

	return ""
}

func mergeRequestReportActions(
	resources map[string][]iac.Resource,
	outputs map[string][]iac.Output,
) []iac.Action {
	names := slices.Concat(slices.Collect(maps.Keys(resources)), slices.Collect(maps.Keys(outputs)))
	slices.Sort(names)

	actions := []iac.Action{}
	for _, name := range slices.Compact(names) {
		action := iac.Action{
			Action:    name,
			Resources: slices.Clone(resources[name]),
			Outputs:   slices.Clone(outputs[name]),
		}

		slices.SortFunc(action.Resources, func(left, right iac.Resource) int {
			return strings.Compare(left.Name, right.Name)
		})
		slices.SortFunc(action.Outputs, func(left, right iac.Output) int {
			return strings.Compare(left.Name, right.Name)
		})

		actions = append(actions, action)
	}

	iac.SortActions(actions, mergeRequestReportActionOrder)

	return actions
}
