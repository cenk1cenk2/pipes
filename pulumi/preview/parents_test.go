package preview

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
)

var _ = Describe("Pulumi parents", func() {
	const parent = "urn:pulumi:dev::example::example:index:Project::project-7"
	const old = "urn:pulumi:dev::example::example:index:Hook::hook-7"
	const child = "urn:pulumi:dev::example::example:index:Project$example:index:Hook::hook-7"
	const stack = "urn:pulumi:dev::example::pulumi:pulumi:Stack::example-dev"
	const repo = "urn:pulumi:dev::example::example:index:Project$example:index:Repository::repo-7"
	const rule = "urn:pulumi:dev::example::example:index:Project$example:index:Repository$example:index:Rule::rule-7"

	It("nests ordinary parents alongside direct children without counting headings", func() {
		plan := []byte(`{"resourcePlans":{
			"` + parent + `":{"goal":{"parent":"` + stack + `","custom":false},"steps":["same"]},
			"` + repo + `":{"goal":{"parent":"` + parent + `","custom":true},"steps":["same"]},
			"` + child + `":{"goal":{"parent":"` + parent + `","custom":true},"steps":["create"]},
			"` + rule + `":{"goal":{"parent":"` + repo + `","custom":true},"steps":["create"]}
		}}`)
		report, err := parsePulumiPlanReport(plan, nil, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Create: 2}))
		note, err := terraform.RenderNote(report, "test", "abc")
		Expect(err).NotTo(HaveOccurred())
		Expect(note).NotTo(ContainSubstring("urn:pulumi:"))
		Expect(note).NotTo(ContainSubstring("example:index:"))
		Expect(note).To(ContainSubstring("Project/project-7</code> (2 resources)"))
		Expect(note).To(MatchRegexp(`(?s)Repository/repo-7</code> \(1 resource\)</summary>\s*<details open>.*Rule/rule-7`))
		Expect(strings.Count(note, "```diff")).To(Equal(2))
		brief, err := terraform.RenderBrief(report)
		Expect(err).NotTo(HaveOccurred())
		Expect(brief).To(MatchRegexp(`Project/project-7.*hook-7.*Repository/repo-7.*rule-7`))
	})

	It("opens the entire state hierarchy and rolls retained deletes up to each ancestor", func() {
		state := map[string]stateResource{
			parent: {Parent: "urn:pulumi:dev::example::example:index:Organization::org"},
			repo:   {Custom: true, Parent: parent},
			rule:   {Custom: true, Parent: repo, RetainOnDelete: true},
		}
		report, err := parsePulumiPlanReport([]byte(`{"resourcePlans":{"`+rule+`":{"steps":["delete"]}}}`), state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		brief, err := terraform.RenderBrief(report)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Count(brief, "1 retained on delete")).To(Equal(3))
		Expect(brief).To(MatchRegexp(`Organization/org.*Project/project-7.*Repository/repo-7.*rule-7`))
		note, err := terraform.RenderNote(report, "test", "abc")
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Count(note, "<details open>")).To(Equal(4))
		Expect(strings.Count(note, "</details>")).To(Equal(4))
		Expect(strings.Split(note, "</details>")[0]).To(ContainSubstring("Rule/rule-7"))
	})

	It("keeps a change at the top level if its parent chain loops", func() {
		state := map[string]stateResource{
			parent: {Parent: repo},
			repo:   {Custom: true, Parent: parent},
			rule:   {Custom: true, Parent: repo},
		}
		report, err := parsePulumiPlanReport([]byte(`{"resourcePlans":{"`+rule+`":{"steps":["delete"]}}}`), state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		note, err := terraform.RenderNote(report, "test", "abc")
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Count(note, "<details open>")).To(Equal(1))
		Expect(note).To(ContainSubstring("Rule/rule-7"))
	})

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
		Expect(note).To(ContainSubstring("- [1 component](#pipes-test-abc-create-1-components)"))
		Expect(note).To(ContainSubstring("- <code>team/project (Project/project-7)</code>"))
		Expect(note).NotTo(ContainSubstring("reportLabel"))
		Expect(note).To(ContainSubstring("<details open>"))
	})

	It("reports an alias rename without property changes as a move", func() {
		plan := `{"resourcePlans":{"urn:pulumi:dev::example::example:index:Hook::new-hook":{
			"goal":{"custom":true,"structuredAliases":[{"Name":"hook-7"}]},"steps":["same"]}}}`
		report, err := parsePulumiPlanReport([]byte(plan), map[string]stateResource{old: {Custom: true}}, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Total()).To(Equal(1))
		Expect(report.Actions[0].Action).To(Equal("move"))
		Expect(report.Actions[0].Resources[0].PreviousName).To(Equal("hook-7"))
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{}))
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
		Expect(report.Total()).To(Equal(1))
		Expect(report.Actions[0].Action).To(Equal("replace"))
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Create: 1, Delete: 1}))
		for _, action := range report.Actions {
			row := action.Resources[0]
			Expect(row.Parents).To(Equal([]terraform.Parent{{Key: parent, Name: "example:index:Project/project-7"}}))
			Expect(row.Detail).To(ContainSubstring("retain on delete"))
			Expect(row.Changes[0].Before).To(Equal("2"))
		}

		report, err = parsePulumiPlanReport([]byte(plan), nil, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Total()).To(Equal(1))
		Expect(report.Actions[0].Resources[0].Imported).To(BeFalse())
		Expect(terraform.Summarize(report)).To(Equal(terraform.Summary{Create: 1, Delete: 1}))

		independent := strings.Replace(plan, `"delete-replaced"`, `"delete"`, 1)
		report, err = parsePulumiPlanReport([]byte(independent), state, terraform.Metadata{})
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Actions).To(HaveLen(2))
		Expect(report.Actions[0].Action).To(Equal("replace"))
		Expect(report.Actions[0].Resources[0].Imported).To(BeTrue())
		Expect(report.Actions[1].Action).To(Equal("delete"))
		Expect(report.Actions[0].Resources[0].Retained).To(BeFalse())
	})
})
