package iac_test

import (
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
)

var (
	sensitive = iac.Marker("(sensitive value)")
	computed  = iac.Marker("(known after apply)")
	secret    = iac.Marker("[secret]")
	unknown   = iac.Marker("[unknown]")
	asset     = iac.Marker("[asset]")
)

var _ = BeforeSuite(func() {
	iac.RegisterUnknowns(computed, unknown)
})

var _ = Describe("Resources without property changes", func() {
	update := iac.ChangeUpdate

	real := iac.Change{Name: "size", Action: update, Before: "1", After: "2"}
	pending := iac.Change{Name: "arn", Action: iac.ChangeCreate, After: string(computed)}

	DescribeTable("tells whether the plan changes a property of the resource",
		func(changes []iac.Change, expected bool) {
			Expect(iac.Resource{Name: "one", Changes: changes}.HasPropertyChanges()).To(Equal(expected))
		},
		Entry("no changes at all", nil, false),
		Entry("a value only known after apply", []iac.Change{pending}, false),
		Entry("a value unknown on both sides", []iac.Change{
			{Name: "arn", Action: update, Before: string(computed), After: string(computed)},
		}, false),
		Entry("a value unknown to another tool's marker", []iac.Change{
			{Name: "arn", Action: update, After: string(unknown)},
		}, false),
		Entry("a secret that changed on both sides", []iac.Change{
			{Name: "password", Action: update, Before: string(sensitive), After: string(sensitive)},
		}, true),
		Entry("a pulumi secret that changed on both sides", []iac.Change{
			{Name: "token", Action: update, Before: string(secret), After: string(secret)},
		}, true),
		Entry("a secret the plan only shows the new side of", []iac.Change{
			{Name: "token", Action: update, After: string(secret)},
		}, true),
		Entry("a secret next to a visible value", []iac.Change{
			{Name: "password", Action: update, Before: string(sensitive), After: `"b"`},
		}, true),
		Entry("a visible value turned into a secret", []iac.Change{
			{Name: "password", Action: update, Before: `"a"`, After: string(sensitive)},
		}, true),
		Entry("a secret that becomes known after apply", []iac.Change{
			{Name: "password", Action: update, Before: string(sensitive), After: string(computed)},
		}, true),
		Entry("a visible value that becomes known after apply", []iac.Change{
			{Name: "subnet_id", Action: update, Before: `"subnet-old"`, After: string(computed)},
		}, true),
		Entry("an asset", []iac.Change{
			{Name: "source", Action: update, Before: string(asset), After: string(asset)},
		}, true),
		Entry("an attribute that forces the replacement while pending", []iac.Change{
			{Name: "password", Action: update, Before: string(sensitive), After: string(computed), Note: iac.ForcesReplacement},
			pending,
		}, true),
		Entry("an unknown attribute that forces the replacement", []iac.Change{
			{Name: "arn", Action: update, Before: string(computed), After: string(computed), Note: iac.ForcesReplacement},
		}, true),
		Entry("values known after apply nested in an object", []iac.Change{
			{Name: "data", Action: update, Children: []iac.Change{pending, pending}},
		}, false),
		Entry("a real value next to a pending one", []iac.Change{pending, real}, true),
		Entry("a real value nested in an object", []iac.Change{
			{Name: "data", Action: update, Children: []iac.Change{pending, real}},
		}, true),
		Entry("a property removed without its value", []iac.Change{
			{Name: "immutable", Action: iac.ChangeDelete},
		}, true),
	)

	actionRows := func(body string) []string {
		return slices.DeleteFunc(strings.Split(body, "\n"), func(line string) bool {
			return !strings.HasPrefix(line, "| `")
		})
	}

	report := func(actions ...iac.Action) iac.Report {
		return iac.Report{Title: "Example report", Actions: actions}
	}

	It("lists the updates without property changes as a group of their own", func() {
		body, err := iac.RenderReport(report(iac.Action{
			Action: "update",
			Resources: []iac.Resource{
				{Name: "changed", Changes: []iac.Change{real, pending}},
				{Name: "pending", Changes: []iac.Change{pending}},
				{Name: "empty"},
			},
			Outputs: []iac.Output{{Name: "endpoint"}},
		}), iac.DiffUnified)
		Expect(err).NotTo(HaveOccurred())

		Expect(actionRows(body)).To(Equal([]string{"| `~ update` | 1 | 1 |", "| `~ update` without property changes | 2 | 0 |"}))
		Expect(body).To(ContainSubstring("Total planned actions: 3."))
		Expect(body).To(ContainSubstring("#### `~ update` (1)\n\n<details open>\n<summary><code>~ update</code> <code>changed</code></summary>"))
		Expect(body).To(ContainSubstring(
			"#### `~ update` without property changes (2)\n\n<details open>\n<summary><code>~ update</code> <code>pending</code></summary>",
		))
		Expect(body).To(ContainSubstring("<summary><code>~ update</code> <code>empty</code></summary>"))
		Expect(body).To(ContainSubstring("#### `~ update` (1)\n- `endpoint`"))
	})

	It("keeps the row of an action whose resources all change nothing when it carries outputs", func() {
		body, err := iac.RenderReport(report(iac.Action{
			Action:    "update",
			Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}},
			Outputs:   []iac.Output{{Name: "endpoint"}},
		}), iac.DiffUnified)
		Expect(err).NotTo(HaveOccurred())

		Expect(actionRows(body)).To(Equal([]string{"| `~ update` | 0 | 1 |", "| `~ update` without property changes | 1 | 0 |"}))
		Expect(body).NotTo(ContainSubstring("#### `~ update` (0)"))
	})

	It("drops the row of an action whose resources all change nothing", func() {
		body, err := iac.RenderReport(report(iac.Action{
			Action:    "create-replacement",
			Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}},
		}), iac.DiffUnified)
		Expect(err).NotTo(HaveOccurred())

		Expect(actionRows(body)).To(Equal([]string{"| `+ create-replacement` without property changes | 1 | 0 |"}))
	})

	DescribeTable("groups every action that changes a resource in place or replaces it",
		func(action string, layout iac.DiffLayout) {
			body, err := iac.RenderReport(report(iac.Action{
				Action: action,
				Resources: []iac.Resource{
					{Name: "changed", Changes: []iac.Change{real}},
					{Name: "pending", Changes: []iac.Change{pending}},
					{Name: "forced", Changes: []iac.Change{
						{Name: "arn", Action: update, Before: string(computed), After: string(computed), Note: iac.ForcesReplacement},
					}},
				},
			}), layout)
			Expect(err).NotTo(HaveOccurred())

			Expect(body).To(MatchRegexp("#### `[^`]+ " + action + "` \\(2\\)\n"))
			Expect(body).To(MatchRegexp("#### `[^`]+ " + action + "` without property changes \\(1\\)\n"))
		},
		Entry(nil, "update", iac.DiffUnified),
		Entry(nil, "update", iac.DiffPlan),
		Entry(nil, "update-replacement", iac.DiffUnified),
		Entry(nil, "replace", iac.DiffUnified),
		Entry(nil, "replace", iac.DiffPlan),
		Entry(nil, "create-replacement", iac.DiffUnified),
		Entry(nil, "delete-replaced", iac.DiffUnified),
		Entry(nil, "delete-replaced", iac.DiffPlan),
	)

	DescribeTable("leaves every other action as it is",
		func(action string) {
			body, err := iac.RenderReport(report(iac.Action{
				Action:    action,
				Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}, {Name: "empty"}},
			}), iac.DiffUnified)
			Expect(err).NotTo(HaveOccurred())

			Expect(body).NotTo(ContainSubstring("without property changes"))
		},
		Entry(nil, "create"),
		Entry(nil, "delete"),
		Entry(nil, "import"),
		Entry(nil, "move"),
		Entry(nil, "read"),
		Entry(nil, "forget"),
	)

	It("counts the updates without property changes next to every update", func() {
		summary := iac.Summarize(report(
			iac.Action{Action: "create", Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}}},
			iac.Action{Action: "update", Resources: []iac.Resource{
				{Name: "changed", Changes: []iac.Change{real}},
				{Name: "pending", Changes: []iac.Change{pending}},
				{Name: "empty"},
			}},
			iac.Action{Action: "delete", Resources: []iac.Resource{{Name: "gone"}}},
			iac.Action{Action: "update-replacement", Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}}},
			iac.Action{Action: "replace", Resources: []iac.Resource{{Name: "pending", Changes: []iac.Change{pending}}}},
		))

		Expect(summary).To(Equal(iac.Summary{Create: 2, Update: 4, Delete: 2, UpdateWithoutPropertyChanges: 3}))
		Expect(iac.RenderSummary(summary)).To(MatchJSON(`{
  "create": 2,
  "update": 4,
  "delete": 2,
  "update_without_property_changes": 3
}
`))
	})

	It("writes the summary as it always has while every update changes a property", func() {
		summary := iac.Summarize(report(
			iac.Action{Action: "update", Resources: []iac.Resource{{Name: "changed", Changes: []iac.Change{real}}}},
		))

		Expect(iac.RenderSummary(summary)).To(MatchJSON(`{
  "create": 0,
  "update": 1,
  "delete": 0
}
`))
	})
})
