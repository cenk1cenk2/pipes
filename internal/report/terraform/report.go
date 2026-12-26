// Package terraform writes the GitLab artifacts:reports:terraform JSON, the job log
// copy of the plan and the merge request note that goes with them. Pulumi previews
// report through it too, since GitLab has no report kind of their own.
package terraform

import (
	"cmp"
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
)

//go:embed assets/report.md.gotmpl
var reportTemplate string

const timestampLayout = "20060102 15:04:05 MST"

// The plan report shared by the Terraform and Pulumi pipes; a pipe reporting on
// something else brings its own model and template.
type (
	Report struct {
		Title    string
		Labels   Labels
		Metadata Metadata
		Actions  []Action
	}

	// names the tool-specific concepts the template renders, so both pipes produce one document structure.
	Labels struct {
		Target      string
		Outputs     string
		ToolVersion string
		// the step that applies the plan, which titles the deploy notes.
		Apply string
	}

	Metadata struct {
		Target         string
		Cwd            string
		JobName        string
		JobUrl         string
		PipelineId     string
		PipelineUrl    string
		CommitSha      string
		CommitShortSha string
		ToolVersion    string
		PlanTime       string
		PlanSchema     string
	}

	Action struct {
		Action    string
		Resources []Resource
		Outputs   []Output
	}

	Parent struct {
		Key  string
		Name string
	}

	Resource struct {
		Name             string
		Id               string
		PreviousName     string
		Parents          []Parent
		Retained         bool
		Imported         bool
		ReplacementOrder string
		// a grouping the tool keeps in its state alone, such as a Pulumi component,
		// which the report lists by name rather than with a diff.
		Component bool
		// qualifies the action the resource is listed under, such as the order a
		// replacement runs in or what an import reads the resource from.
		Detail  string
		Changes []Change
	}

	Output struct {
		Name   string
		Fields []string
	}
)

// The actions that change a resource in place or replace it, whose resources are told
// apart by whether the plan changes a property of theirs at all.
var propertyChangeActions = []string{
	"update",
	"update-replacement",
	"replace",
	"create+forget",
	"forget+create",
	"create-replacement",
	"delete-replaced",
}

var unknowns = map[string]bool{}

// RegisterUnknowns names the markers a pipe writes in place of a value that is only
// known after apply. A secret is not one of them: a plan only pairs a secret with
// itself when its value changed.
func RegisterUnknowns(markers ...Marker) {
	for _, marker := range markers {
		unknowns[string(marker)] = true
	}
}

func (m Metadata) Any() bool {
	return m != Metadata{}
}

func (m Metadata) planTimestamp() (string, string) {
	stamp, err := time.Parse(time.RFC3339, m.PlanTime)
	label := "Plan time"
	if err != nil || stamp.IsZero() {
		label = "Report time"
		stamp = time.Now()
	}

	return label, stamp.UTC().Format(timestampLayout)
}

func (r Report) Total() int {
	total := 0
	for _, action := range r.Actions {
		total += len(action.Resources)
	}

	return total
}

func (r Report) HasResources() bool {
	return slices.ContainsFunc(r.Actions, func(action Action) bool {
		return len(action.Resources) > 0
	})
}

func (r Report) HasOutputs() bool {
	return slices.ContainsFunc(r.Actions, func(action Action) bool {
		return len(action.Outputs) > 0
	})
}

// HasPropertyChanges says whether the plan changes a property of the resource, which
// a change that only moves between values not known yet does not tell.
func (r Resource) HasPropertyChanges() bool {
	return slices.ContainsFunc(r.Changes, Change.changesProperty)
}

func (c Change) changesProperty() bool {
	if c.Note == ForcesReplacement {
		return true
	}

	if len(c.Children) > 0 {
		return slices.ContainsFunc(c.Children, Change.changesProperty)
	}

	pending := func(value string) bool {
		return value == "" || unknowns[value]
	}

	return !pending(c.Before) || !pending(c.After) || (!unknowns[c.Before] && !unknowns[c.After])
}

// What the template renders: the report with the attribute diff of every resource
// written out in full.
type (
	reportView struct {
		Report
		Log       bool
		Branch    string
		TimeLabel string
		Actions   []actionView
		// leaves only the summary, for a note that tells what a deploy went through.
		Brief      bool
		CountsOnly bool
		// what the plan of the default branch adds to its metadata, nil for any other.
		Deploy *deployRows
	}

	// The job cells are already written as links.
	deployRows struct {
		PlanJob   string
		DeployJob string
		NoteID    int64
	}

	actionView struct {
		Action                 string
		Glyph                  string
		WithoutPropertyChanges bool
		Resources              []resourceView
		Outputs                []Output
	}

	resourceView struct {
		Resource
		Diff  string
		Fence string
		// names the resource's section, which the summary links to.
		Anchor string
	}

	resourceGroup struct {
		Parent
		Indent     string
		Action     string
		Glyph      string
		Anchor     string
		Count      int
		Children   []resourceGroup
		Resources  []resourceView
		Components []resourceView
		Retained   int
	}
)

// Count is how many resources the action falls on, components included.
func (action actionView) Count() int {
	return len(action.Resources)
}

func (action actionView) Tree() resourceGroup {
	root := resourceGroup{Action: action.Action, Glyph: action.Glyph}
	for _, item := range action.Resources {
		group := &root
		for depth, parent := range item.Parents {
			last := len(group.Children) - 1
			if last < 0 || group.Children[last].Key != parent.Key {
				child := resourceGroup{Parent: parent, Action: action.Action, Glyph: action.Glyph, Indent: group.Indent + "  "}
				if depth == 0 && item.Anchor != "" {
					child.Anchor = item.Anchor + "-group"
				}
				group.Children = append(group.Children, child)
			}
			group = &group.Children[len(group.Children)-1]
			group.Count++
			if item.Retained {
				group.Retained++
			}
		}
		if item.Component {
			group.Components = append(group.Components, item)
		} else {
			group.Resources = append(group.Resources, item)
		}
	}

	return root
}

func RenderReport(report Report, layout DiffLayout) (string, error) {
	return renderReport(newReportView(report, layout))
}

// RenderNote writes the report for a merge request note, where every resource in the
// summary links to its section. GitLab strips every id from a note but keeps the name
// of a link, so a link names the section, after the note and the commit it was planned
// on, since the other report notes on the merge request render the same resources.
func RenderNote(report Report, note string, commit string) (string, error) {
	return renderReport(newNoteView(report, note, commit))
}

func newNoteView(report Report, note string, commit string) reportView {
	view := newReportView(report, DiffUnified)
	view.shortenNames()

	prefix := anchor(strings.Join([]string{"pipes", note, commit}, "-"))
	index := 0
	for _, action := range view.Actions {
		for i := range action.Resources {
			index++
			item := &action.Resources[i]
			item.Anchor = fmt.Sprintf("%s-%s-%d", prefix, anchor(action.Action), index)
		}
	}

	return view
}

func (view *reportView) shortenNames() {
	for _, action := range view.Actions {
		for i := range action.Resources {
			item := &action.Resources[i]
			if strings.HasPrefix(item.Id, "urn:pulumi:") {
				item.Name = shortName(item.Name, item.Id)
				item.Id = ""
				item.Parents = slices.Clone(item.Parents)
				for j, parent := range item.Parents {
					item.Parents[j].Name = shortName(parent.Name, parent.Key)
				}
			}
		}
	}
}

func shortName(name string, urn string) string {
	parts := strings.SplitN(urn, "::", 4)
	if len(parts) != 4 {
		return name
	}
	qualified := parts[2]
	start := strings.LastIndex(qualified, "$") + 1
	name = strings.TrimPrefix(name, qualified[:start])
	typ := qualified[start:]

	return strings.Replace(name, typ+"/", typ[strings.LastIndex(typ, ":")+1:]+"/", 1)
}

// RenderBrief writes the summary of the report alone, which names every resource with
// its action but none of its changes.
func RenderBrief(report Report) (string, error) {
	view := newReportView(report, DiffUnified)
	view.Brief = true

	return renderReport(view)
}

func renderReport(view reportView) (string, error) {
	body, err := InlineTemplate(reportTemplate, view, template.FuncMap{"cell": cell})
	if err != nil {
		return "", err
	}

	return strings.TrimRight(body, "\n") + "\n", nil
}

func newReportView(report Report, layout DiffLayout) reportView {
	view := reportView{Report: report}
	if report.Metadata.Any() {
		view.TimeLabel, view.Metadata.PlanTime = report.Metadata.planTimestamp()
	}

	for _, action := range report.Actions {
		resources, unchanged := action.Resources, []Resource(nil)
		if slices.Contains(propertyChangeActions, action.Action) {
			resources = slices.DeleteFunc(slices.Clone(action.Resources), func(resource Resource) bool {
				return !resource.HasPropertyChanges()
			})
			unchanged = slices.DeleteFunc(slices.Clone(action.Resources), Resource.HasPropertyChanges)
		}

		if len(resources) > 0 || len(action.Outputs) > 0 || len(unchanged) == 0 {
			view.Actions = append(view.Actions, actionView{
				Action:    action.Action,
				Glyph:     Glyph(action.Action),
				Resources: newResourceViews(resources, layout),
				Outputs:   action.Outputs,
			})
		}

		if len(unchanged) > 0 {
			view.Actions = append(view.Actions, actionView{
				Action:                 action.Action,
				Glyph:                  Glyph(action.Action),
				WithoutPropertyChanges: true,
				Resources:              newResourceViews(unchanged, layout),
			})
		}
	}

	return view
}

func splitComponents(resources []Resource) ([]Resource, []Resource) {
	var physical, components []Resource
	for _, resource := range resources {
		if resource.Component {
			components = append(components, resource)
		} else {
			physical = append(physical, resource)
		}
	}

	return physical, components
}

func newResourceViews(resources []Resource, layout DiffLayout) []resourceView {
	views := make([]resourceView, 0, len(resources))
	for _, resource := range resources {
		diff := RenderChanges(resource.Changes, layout)
		if diff == "" {
			diff = NoAttributeChanges
		}

		views = append(views, resourceView{
			Resource: resource,
			Diff:     diff,
			Fence:    fence(diff),
		})
	}

	slices.SortStableFunc(views, func(left, right resourceView) int {
		return slices.CompareFunc(left.Parents, right.Parents, func(a Parent, b Parent) int {
			return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Key, b.Key))
		})
	})
	return views
}

var anchorDisallowed = regexp.MustCompile(`[^a-z0-9]+`)

// An anchor reads the same in the link and the name it points at, which only holds
// for characters a URL fragment leaves alone.
func anchor(value string) string {
	return strings.Trim(anchorDisallowed.ReplaceAllString(strings.ToLower(value), "-"), "-")
}

// A pipe in a value would end its table cell early and shift the rest of the row; an
// escaped one stays part of the value, inside a code span as well.
func cell(value string) string {
	return strings.ReplaceAll(value, "|", `\|`)
}

// A value can carry a run of backticks of its own, which would close the code block
// early and let the rest of the diff render as markup.
func fence(body string) string {
	longest := 0
	run := 0
	for _, char := range body {
		if char == '`' {
			run++
			longest = max(longest, run)

			continue
		}

		run = 0
	}

	return strings.Repeat("`", max(3, longest+1))
}

// Orders actions by the tool's own step vocabulary, with anything unrecognized
// sorted alphabetically after the known ones.
func SortActions(actions []Action, order []string) {
	rank := func(action string) int {
		if index := slices.Index(order, action); index >= 0 {
			return index
		}

		return len(order)
	}

	slices.SortFunc(actions, func(left, right Action) int {
		if compared := cmp.Compare(rank(left.Action), rank(right.Action)); compared != 0 {
			return compared
		}

		return cmp.Compare(left.Action, right.Action)
	})
}
