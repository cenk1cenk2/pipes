package preview

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
)

var _ = Describe("Pulumi components", func() {
	const parent = "urn:pulumi:dev::example::example:index:Project::project-7"
	const old = "urn:pulumi:dev::example::example:index:Hook::hook-7"
	const child = "urn:pulumi:dev::example::example:index:Project$example:index:Hook::hook-7"

	It("groups deletes under the unchanged component from state and distinguishes retained children", func() {
		state, err := parseStackState([]byte(`{"deployment":{"resources":[
			{"urn":"` + parent + `","custom":false,"inputs":{"reportLabel":"team/\n<demo>"}},
			{"urn":"` + child + `","custom":true,"parent":"` + parent + `"},
			{"urn":"` + child + `-2","custom":true,"parent":"` + parent + `","retainOnDelete":true}
		]}}`))
		Expect(err).NotTo(HaveOccurred())
		plan := []byte(`{"resourcePlans":{
			"` + parent + `":{"goal":{"custom":false},"steps":["same"]},
			"` + child + `":{"steps":["delete"]},"` + child + `-2":{"steps":["delete"]}
		}}`)
		report, err := parsePulumiPlanReport(plan, state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Delete: 2}))
		note, err := terraform.RenderNote(report, "test", "abc")
		Expect(err).NotTo(HaveOccurred())
		Expect(note).To(ContainSubstring("team/ &lt;demo&gt;"))
		Expect(note).To(ContainSubstring("2 resources, 1 retained on delete"))
		Expect(note).To(ContainSubstring("(#pipes-test-abc-delete-1-group)"))
		Expect(note).To(ContainSubstring(`<a name="pipes-test-abc-delete-1-group">`))
		Expect(strings.Count(note, "<details open>")).To(Equal(3))
		brief, err := terraform.RenderBrief(report)
		Expect(err).NotTo(HaveOccurred())
		Expect(brief).To(ContainSubstring("hook-7-2"))
		Expect(brief).NotTo(ContainSubstring("<details"))
	})

	It("lists the components of a migration by name and keeps the children it only moves out", func() {
		const stack = "urn:pulumi:dev::example::pulumi:pulumi:Stack::example-dev"
		state := map[string]stateResource{old: {Custom: true, Parent: stack, Inputs: map[string]any{"id": "7"}}}
		plan := []byte(`{"resourcePlans":{
			"` + parent + `":{"goal":{"parent":"` + stack + `","custom":false,"inputDiff":{"adds":{"reportLabel":"team/project"}}},"steps":["create"]},
			"` + child + `":{"goal":{"parent":"` + parent + `","custom":true,"id":"7","structuredAliases":[{"NoParent":true}]},"steps":["same"]}
		}}`)
		report, err := parsePulumiPlanReport(plan, state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Total()).To(Equal(1))
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Create: 1}))
		Expect(report.Actions[0].Resources[0].Name).To(Equal("team/project (example:index:Project/project-7)"))

		note, err := terraform.RenderNote(report, "test", "abc")
		Expect(err).NotTo(HaveOccurred())
		Expect(note).To(ContainSubstring("- `+ create`: [1 component](#pipes-test-abc-create-1-components)"))
		Expect(note).To(ContainSubstring("- <code>team/project (example:index:Project/project-7)</code>"))
		Expect(note).NotTo(ContainSubstring("reportLabel"))
		Expect(note).NotTo(ContainSubstring("<details open>"))
	})

	It("keeps both sides of an aliased replacement together without inventing an import", func() {
		state := map[string]stateResource{old: {Custom: true, Inputs: map[string]any{"length": float64(2)}, RetainOnDelete: true}}
		plan := `{"resourcePlans":{
			"` + parent + `":{"goal":{"custom":false,"inputDiff":{"adds":{"reportLabel":{"ciphertext":"private"}}}},"steps":["same"]},
			"` + old + `":{"steps":["delete-replaced"]},
			"` + child + `":{"goal":{"parent":"` + parent + `","custom":true,"id":"7","structuredAliases":[{"NoParent":true}],
				"inputDiff":{"updates":{"length":3}}},"steps":["create-replacement","replace"]}
		}}`
		report, err := parsePulumiPlanReport([]byte(plan), state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Total()).To(Equal(3))
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Create: 1, Delete: 1}))
		for _, action := range report.Actions {
			row := action.Resources[0]
			Expect(row.Group).To(Equal("example:index:Project/project-7"))
			Expect(row.Detail).To(ContainSubstring("retain on delete"))
			Expect(row.Changes[0].Before).To(Equal("2"))
		}

		independent := strings.Replace(plan, `"delete-replaced"`, `"delete"`, 1)
		report, err = parsePulumiPlanReport([]byte(independent), state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Actions[0].Action).To(Equal("import"))
		Expect(report.Actions[0].Resources[0].Retained).To(BeFalse())
	})
})
