package iac_test

import (
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
)

var _ = Describe("Terraform merge request report", func() {
	report := func(labels iac.Labels) iac.Report {
		return iac.Report{
			Title:  "Example report",
			Labels: labels,
			Metadata: iac.Metadata{
				Target:         "example",
				JobName:        "plan",
				JobUrl:         "https://gitlab.example.test/project/-/jobs/1",
				PipelineId:     "42",
				PipelineUrl:    "https://gitlab.example.test/project/-/pipelines/42",
				CommitShortSha: "01234567",
				ToolVersion:    "1.0.0",
				PlanTime:       "2026-06-01T01:23:45.123+03:00",
			},
			Actions: []iac.Action{
				{
					Action: "create",
					Resources: []iac.Resource{{
						Name: "one",
						Changes: []iac.Change{
							{Name: "name", Action: iac.ChangeCreate, After: `"one"`},
						},
					}},
					Outputs: []iac.Output{{Name: "first"}},
				},
				{
					Action:    "move",
					Resources: []iac.Resource{{Name: "two", PreviousName: "old-two"}},
				},
			},
		}
	}

	terraformLabels := iac.Labels{Target: "State", Outputs: "Outputs", ToolVersion: "Terraform version"}
	pulumiLabels := iac.Labels{Target: "Stack", Outputs: "Output properties", ToolVersion: "Pulumi version"}

	headings := func(body string) []string {
		found := []string{}
		for line := range strings.SplitSeq(body, "\n") {
			if strings.HasPrefix(line, "#") {
				found = append(found, strings.SplitN(line, " ", 2)[0])
			}
		}

		return found
	}

	// both pipes render through this template, so the section skeleton is the
	// contract that keeps their reports readable side by side on one merge request.
	It("keeps one structure whichever labels it renders", func() {
		terraformBody, err := iac.RenderReport(report(terraformLabels), iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		pulumiBody, err := iac.RenderReport(report(pulumiLabels), iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(headings(terraformBody)).NotTo(BeEmpty())
		Expect(headings(terraformBody)).To(Equal(headings(pulumiBody)))
	})

	It("names the tool specific concepts from the labels", func() {
		body, err := iac.RenderReport(report(pulumiLabels), iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring("## Example report"))
		Expect(body).To(ContainSubstring("| Stack | `example` |"))
		Expect(body).To(ContainSubstring("| Pulumi version | `1.0.0` |"))
		Expect(body).To(ContainSubstring("| Plan time | `20260531 22:23:45 UTC` |"))
		Expect(body).To(ContainSubstring("| Job | [plan](https://gitlab.example.test/project/-/jobs/1) |"))
		Expect(body).To(ContainSubstring("### Output properties"))
		Expect(body).To(ContainSubstring("Total planned actions: 2."))
	})

	// the note is read on GitLab, which folds the html, and in the job log, which
	// strips it down to the summary line and the code block under it.
	It("folds every resource into a section of its own", func() {
		body, err := iac.RenderReport(report(terraformLabels), iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring(strings.TrimSpace(`
<details open>
<summary><code>+ create</code> <code>one</code></summary>

` + "```diff" + `
+ name: "one"
` + "```" + `

</details>
`)))
		Expect(body).To(ContainSubstring(strings.TrimSpace(`
<details open>
<summary><code>&gt; move</code> <code>two</code> (moved from <code>old-two</code>)</summary>

` + "```diff" + `
No attribute changes.
` + "```" + `

</details>
`)))
	})

	It("keeps a pipe in a metadata value inside its table cell", func() {
		body, err := iac.RenderReport(iac.Report{
			Title:    "Example report",
			Metadata: iac.Metadata{JobName: "plan: [a | b]"},
		}, iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring("| Job | `plan: [a \\| b]` |"))
	})

	It("says so when there is nothing to report", func() {
		body, err := iac.RenderReport(iac.Report{Title: "Example report"}, iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring("No changes detected."))
		Expect(body).NotTo(ContainSubstring("### Metadata"))
	})

	Describe("attribute diff", func() {
		render := func(changes ...iac.Change) string {
			GinkgoHelper()

			body, err := iac.RenderReport(iac.Report{
				Title: "Example report",
				Actions: []iac.Action{{
					Action:    "update",
					Resources: []iac.Resource{{Name: "one", Changes: changes}},
				}},
			}, iac.DiffPlan)
			Expect(err).NotTo(HaveOccurred())

			return body
		}

		It("writes a change per line with its children indented under it", func() {
			body := render(
				iac.Change{Name: "size", Action: iac.ChangeUpdate, Before: "1", After: "2"},
				iac.Change{Name: "tags", Action: iac.ChangeCreate, Children: []iac.Change{
					{Name: "env", Action: iac.ChangeCreate, After: `"dev"`},
				}},
				iac.Change{Name: "old", Action: iac.ChangeDelete, Before: `"x"`},
				iac.Change{Name: "gone", Action: iac.ChangeDelete},
				iac.Change{Name: "engine", Action: iac.ChangeUpdate, Before: `"a"`, After: `"b"`, Note: "forces replacement"},
				iac.Change{Name: "data", Action: iac.ChangeUpdate, Children: []iac.Change{
					{Name: "level", After: `"debug"`},
				}},
			)

			Expect(body).To(ContainSubstring(strings.TrimSpace(`
~ size: 1 -> 2
+ tags:
+   env: "dev"
- old: "x"
- gone
~ engine: "a" -> "b" # forces replacement
~ data:
    level: "debug"
`)))
		})

		// a code host only highlights the lines of a diff block that open with a plus or
		// a minus, which an update on one line marked with a tilde never does.
		It("writes an update as its old line removed and its new line added for a code host", func() {
			body, err := iac.RenderReport(iac.Report{
				Title: "Example report",
				Actions: []iac.Action{{
					Action: "update",
					Resources: []iac.Resource{{Name: "one", Changes: []iac.Change{
						{Name: "size", Action: iac.ChangeUpdate, Before: "1", After: "2"},
						{Name: "engine", Action: iac.ChangeUpdate, Before: `"a"`, After: `"b"`, Note: "forces replacement"},
						{Name: "data", Action: iac.ChangeUpdate, Children: []iac.Change{
							{Name: "level", Action: iac.ChangeUpdate, Before: `"info"`, After: `"debug"`},
							{Name: "mode", Action: iac.ChangeUpdate, After: `"a"`},
						}},
						{
							Name:   "policy",
							Action: iac.ChangeUpdate,
							Before: iac.FormatValue("a\nb\n"),
							After:  iac.FormatValue("a\nc\n"),
						},
						{Name: "tags", Action: iac.ChangeCreate, After: `"x"`},
					}}},
				}},
			}, iac.DiffUnified)
			Expect(err).NotTo(HaveOccurred())

			Expect(body).To(ContainSubstring(strings.TrimSpace(`
- size: 1
+ size: 2
- engine: "a"
+ engine: "b" # forces replacement
  data:
-   level: "info"
+   level: "debug"
+   mode: "a"
  policy: <<-EOT
    a
-   b
+   c
  EOT
+ tags: "x"
`)))
			Expect(body).NotTo(MatchRegexp(`(?m)^~ .*:`))
		})

		// the report is what a plan is read through, so a diff it shortened would send
		// its reader back to the raw plan output for exactly the resource they came for.
		It("writes a long value out whole", func() {
			body := render(iac.Change{Name: "blob", Action: iac.ChangeCreate, After: strings.Repeat("x", 4096)})

			Expect(body).To(ContainSubstring("+ blob: " + strings.Repeat("x", 4096) + "\n"))
		})

		It("writes every attribute of every resource out whole", func() {
			resources := make([]iac.Resource, 20)
			for index := range resources {
				resources[index].Name = fmt.Sprintf("resource-%02d", index)
				for attr := range 500 {
					resources[index].Changes = append(resources[index].Changes, iac.Change{
						Name:   fmt.Sprintf("attr%03d", attr),
						Action: iac.ChangeCreate,
						After:  "1",
					})
				}
			}

			body, err := iac.RenderReport(iac.Report{
				Title:   "Example report",
				Actions: []iac.Action{{Action: "create", Resources: resources}},
			}, iac.DiffPlan)
			Expect(err).NotTo(HaveOccurred())

			Expect(strings.Count(body, "+ attr499: 1")).To(Equal(len(resources)))
			Expect(body).NotTo(ContainSubstring("more lines"))
		})

		It("writes a value that spans lines as a heredoc carrying the action on every line", func() {
			body := render(iac.Expand(iac.ChangeCreate, "policy", "path \"a\" {\n  capabilities = [\"read\"]\n}\n"))

			Expect(body).To(ContainSubstring(strings.TrimSpace(`
+ policy: <<-EOT
+   path "a" {
+     capabilities = ["read"]
+   }
+ EOT
`)))
		})

		It("marks only the lines that changed between two values that span lines", func() {
			body := render(iac.Change{
				Name:   "policy",
				Action: iac.ChangeUpdate,
				Before: iac.FormatValue("path \"a\" {\n  capabilities = [\"read\"]\n}\n"),
				After:  iac.FormatValue("path \"a\" {\n  capabilities = [\"read\", \"update\"]\n}\n"),
				Note:   "forces replacement",
			})

			Expect(body).To(ContainSubstring(strings.TrimSpace(`
~ policy: <<-EOT # forces replacement
    path "a" {
-     capabilities = ["read"]
+     capabilities = ["read", "update"]
    }
  EOT
`)))
		})

		It("writes both sides whole when only one of them spans lines", func() {
			body := render(iac.Change{
				Name:   "script",
				Action: iac.ChangeUpdate,
				Before: iac.FormatValue(nil),
				After:  iac.FormatValue("a\nb"),
			})

			Expect(body).To(ContainSubstring(strings.TrimSpace(`
~ script:
-   null
+   <<-EOT
+     a
+     b
+   EOT
`)))
		})

		It("writes both sides whole when they are too long to line up", func() {
			body := render(iac.Change{
				Name:   "blob",
				Action: iac.ChangeUpdate,
				Before: iac.FormatValue("shared\n" + strings.Repeat("a\n", 1100)),
				After:  iac.FormatValue("shared\n" + strings.Repeat("b\n", 1100)),
			})

			Expect(body).To(ContainSubstring("\n-   shared\n"))
			Expect(body).To(ContainSubstring("\n+   shared\n"))
			Expect(strings.LastIndex(body, "-   a")).To(BeNumerically("<", strings.Index(body, "+   shared")))
		})

		It("keeps a value with backticks inside the code block", func() {
			body := render(iac.Change{Name: "script", Action: iac.ChangeCreate, After: "\"echo ```\""})

			Expect(body).To(ContainSubstring("````diff\n+ script: \"echo ```\"\n````"))
		})
	})

	Describe("Compare", func() {
		update := iac.ChangeUpdate

		It("says nothing changed between equal values", func() {
			_, changed := iac.Compare("a", map[string]any{"b": "c"}, map[string]any{"b": "c"})

			Expect(changed).To(BeFalse())
		})

		It("compares objects and lists of objects child by child", func() {
			change, changed := iac.Compare("root",
				map[string]any{"keep": "x", "gone": "y", "rules": []any{map[string]any{"port": float64(80)}}},
				map[string]any{"keep": "x", "new": "z", "rules": []any{map[string]any{"port": float64(443)}}},
			)

			Expect(changed).To(BeTrue())
			Expect(change).To(Equal(iac.Change{Name: "root", Action: update, Children: []iac.Change{
				{Name: "gone", Action: iac.ChangeDelete, Before: `"y"`},
				{Name: "new", Action: iac.ChangeCreate, After: `"z"`},
				{Name: "rules", Action: update, Children: []iac.Change{
					{Name: "[0]", Action: update, Children: []iac.Change{
						{Name: "port", Action: update, Before: "80", After: "443"},
					}},
				}},
			}}))
		})

		It("compares two strings holding JSON documents as the documents", func() {
			change, _ := iac.Compare("values", `{"a": 1, "b": 2}`, `{"a": 1, "b": 3}`)

			Expect(change).To(Equal(iac.Change{Name: "values", Action: update, Note: iac.JSONEncoded, Children: []iac.Change{
				{Name: "b", Action: update, Before: "2", After: "3"},
			}}))
		})

		It("writes out what a marker replaces attribute by attribute", func() {
			change, _ := iac.Compare("meta", map[string]any{"a": "x"}, iac.Marker("[unknown]"))

			Expect(change).To(Equal(iac.Change{Name: "meta", Action: update, Children: []iac.Change{
				{Name: "a", Action: update, Before: `"x"`, After: "[unknown]"},
			}}))
		})
	})

	Describe("Expand", func() {
		It("writes objects and lists of objects out one child per line", func() {
			change := iac.Expand(iac.ChangeCreate, "root", map[string]any{
				"cidr":  []any{"10.0.0.0/8", "10.1.0.0/16"},
				"empty": map[string]any{},
				"rules": []any{map[string]any{"port": float64(80)}},
				"key":   iac.Marker("(sensitive value)"),
				"none":  nil,
			})

			Expect(change).To(Equal(iac.Change{
				Name:   "root",
				Action: iac.ChangeCreate,
				Children: []iac.Change{
					{Name: "cidr", Action: iac.ChangeCreate, After: `["10.0.0.0/8", "10.1.0.0/16"]`},
					{Name: "empty", Action: iac.ChangeCreate, After: "{}"},
					{Name: "key", Action: iac.ChangeCreate, After: "(sensitive value)"},
					{Name: "none", Action: iac.ChangeCreate, After: "null"},
					{Name: "rules", Action: iac.ChangeCreate, Children: []iac.Change{
						{Name: "[0]", Action: iac.ChangeCreate, Children: []iac.Change{
							{Name: "port", Action: iac.ChangeCreate, After: "80"},
						}},
					}},
				},
			}))
		})

		It("writes a string holding a JSON document out as the document", func() {
			Expect(iac.Expand(iac.ChangeCreate, "values", `{"cm": {"url": "a"}}`)).To(Equal(iac.Change{
				Name:   "values",
				Action: iac.ChangeCreate,
				Note:   iac.JSONEncoded,
				Children: []iac.Change{
					{Name: "cm", Action: iac.ChangeCreate, Children: []iac.Change{
						{Name: "url", Action: iac.ChangeCreate, After: `"a"`},
					}},
				},
			}))
		})

		It("keeps a string holding a JSON scalar list or an invalid document as the string", func() {
			Expect(iac.Expand(iac.ChangeCreate, "a", `["x"]`).After).To(Equal(`"[\"x\"]"`))
			Expect(iac.Expand(iac.ChangeCreate, "b", `{broken`).After).To(Equal(`"{broken"`))
		})

		It("writes a list holding a value that spans lines one element per line", func() {
			Expect(iac.Expand(iac.ChangeCreate, "lines", []any{"a", "b\nc"})).To(Equal(iac.Change{
				Name:   "lines",
				Action: iac.ChangeCreate,
				Children: []iac.Change{
					{Name: "[0]", Action: iac.ChangeCreate, After: `"a"`},
					{Name: "[1]", Action: iac.ChangeCreate, After: "<<-EOT\n  b\n  c\nEOT"},
				},
			}))
		})

		It("keeps the value of a deletion on the before side", func() {
			Expect(iac.Expand(iac.ChangeDelete, "name", "x")).To(Equal(iac.Change{
				Name:   "name",
				Action: iac.ChangeDelete,
				Before: `"x"`,
			}))
		})
	})

	It("keeps a string that spans lines escaped inside a nested value", func() {
		Expect(iac.FormatValue([]any{"a\nb"})).To(Equal(`["a\nb"]`))
	})

	It("writes a nested value on one line with its keys sorted and its markers bare", func() {
		Expect(iac.FormatValue(map[string]any{
			"b": []any{true, float64(1.5), "x"},
			"a": iac.Marker("[secret]"),
		})).To(Equal(`{"a": [secret], "b": [true, 1.5, "x"]}`))
	})

	DescribeTable("leads a resource with the sign of its action",
		func(action string, glyph string) {
			Expect(iac.Glyph(action)).To(Equal(glyph))
		},
		Entry(nil, "create", "+"),
		Entry(nil, "create-replacement", "+"),
		Entry(nil, "create+forget", "+/."),
		Entry(nil, "forget+create", "./+"),
		Entry(nil, "update", "~"),
		Entry(nil, "update-replacement", "~"),
		Entry(nil, "delete", "-"),
		Entry(nil, "delete-replaced", "-"),
		Entry(nil, "discard", "."),
		Entry(nil, "discard-replaced", "."),
		Entry(nil, "remove-pending-replace", "."),
		Entry(nil, "replace", "-/+"),
		Entry(nil, "import", "="),
		Entry(nil, "import-replacement", "="),
		Entry(nil, "read", "<="),
		Entry(nil, "read-replacement", "<="),
		Entry(nil, "refresh", "<="),
		Entry(nil, "move", ">"),
		Entry(nil, "forget", "."),
		Entry(nil, "something-else", "?"),
	)

	It("keeps the replacement order in the heading and only properties in the diff", func() {
		body, err := iac.RenderReport(iac.Report{
			Title: "Example report",
			Actions: []iac.Action{{
				Action:    "replace",
				Resources: []iac.Resource{{Name: "one", Detail: "create before destroy"}},
			}},
		}, iac.DiffUnified)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring("| `-/+ replace` without property changes | 1 | 0 |"))
		Expect(body).To(ContainSubstring("#### `-/+ replace` without property changes (1)"))
		Expect(body).To(ContainSubstring(strings.TrimSpace(`
<summary><code>-/+ replace</code> <code>one</code> (create before destroy)</summary>

` + "```diff" + `
No attribute changes.
` + "```" + `
`)))
	})

	It("links every resource of a note summary to its section, under a name no other note shares", func() {
		report := iac.Report{
			Title: "Example report",
			Actions: []iac.Action{
				{Action: "create", Resources: []iac.Resource{{Name: "aws_s3_bucket.logs"}, {Name: "aws_s3_bucket.assets"}}},
				{Action: "create+forget", Resources: []iac.Resource{{
					Name:    "aws_db_instance.main",
					Changes: []iac.Change{{Name: "engine_version", Action: iac.ChangeUpdate, Before: `"15"`, After: `"16"`}},
				}}},
			},
		}

		plan, err := iac.RenderNote(report, "tf-plan:production", "d313b40")
		Expect(err).NotTo(HaveOccurred())

		Expect(plan).To(ContainSubstring("#### `+ create` (2)\n\n" +
			"- [`aws_s3_bucket.logs`](#pipes-tf-plan-production-d313b40-create-1)\n" +
			"- [`aws_s3_bucket.assets`](#pipes-tf-plan-production-d313b40-create-2)\n"))
		Expect(plan).To(ContainSubstring("#### `+/. create+forget` (1)\n\n- [`aws_db_instance.main`](#pipes-tf-plan-production-d313b40-create-forget-3)\n"))
		for _, name := range []string{"create-1", "create-2", "create-forget-3"} {
			Expect(strings.Count(plan, `<a name="pipes-tf-plan-production-d313b40-`+name+`"></a>`)).To(Equal(1), name)
		}
		Expect(plan).To(ContainSubstring(`<summary><a name="pipes-tf-plan-production-d313b40-create-1"></a><code>+ create</code> <code>aws_s3_bucket.logs</code></summary>`))

		deploy, err := iac.RenderNote(report, "tf-plan:staging", "d313b40")
		Expect(err).NotTo(HaveOccurred())
		Expect(deploy).To(ContainSubstring(`<a name="pipes-tf-plan-staging-d313b40-create-1"></a>`))
		Expect(deploy).NotTo(ContainSubstring(`name="pipes-tf-plan-production-d313b40-`))
	})

	It("leaves the job log copy without links", func() {
		body, err := iac.RenderReport(iac.Report{
			Title:   "Example report",
			Actions: []iac.Action{{Action: "create", Resources: []iac.Resource{{Name: "aws_s3_bucket.logs"}}}},
		}, iac.DiffPlan)
		Expect(err).NotTo(HaveOccurred())

		Expect(body).To(ContainSubstring("- `+ create`: `aws_s3_bucket.logs`\n"))
		Expect(body).NotTo(ContainSubstring("<a name="))
	})
})
