package terraform

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"slices"
)

// The counts a plan summary file carries, in the shape both pipes have always
// written them.
type Summary struct {
	Create int `json:"create"`
	Update int `json:"update"`
	Delete int `json:"delete"`
	// the updates counted above that change no property of their resource, left out
	// of the file while there are none.
	UpdateWithoutPropertyChanges int `json:"update_without_property_changes,omitzero"`
}

// A replacement costs a create and a delete, but a tool that also reports the two
// halves as their own actions would then have them counted twice. Those halves win
// whenever the plan carries them.
func Summarize(report Report) Summary {
	summary := Summary{}
	hasReplacementDetails := slices.ContainsFunc(report.Actions, func(action Action) bool {
		return action.Action == "create-replacement" || action.Action == "delete-replaced"
	})

	for _, action := range report.Actions {
		count := len(action.Resources)

		switch action.Action {
		case "create", "create-replacement", "create+forget", "forget+create":
			summary.Create += count
		case "update", "update-replacement":
			summary.Update += count
			for _, resource := range action.Resources {
				if !resource.HasPropertyChanges() {
					summary.UpdateWithoutPropertyChanges++
				}
			}
		case "delete", "delete-replaced":
			summary.Delete += count
		case "replace":
			if !hasReplacementDetails {
				summary.Create += count
				summary.Delete += count
			}
		}
	}

	return summary
}

func RenderSummary(summary Summary) string {
	// a few ints behind a fixed set of tags leave the encoder nothing to fail on.
	body, _ := json.Marshal(summary, jsontext.Multiline(true), jsontext.WithIndent("  "))

	return string(body) + "\n"
}
