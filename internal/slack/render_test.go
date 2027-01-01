package slack

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	clientslack "github.com/slack-go/slack"
)

var sent = Message{
	Title:       "Plan for <!channel> & *prod*",
	Resources:   "create: 1, delete: 2",
	Components:  "create: 3",
	Links:       []Link{{Label: "Open the job", URL: "https://gitlab.test/-/jobs/1?a=1&b=2"}},
	Destructive: true,
}

// what both adapters send for the message above, to which the app adds its channel.
var rendered = map[string]any{
	"text": "Plan for &lt;!channel&gt; &amp; *prod*\nResources: create: 1, delete: 2\nComponents: create: 3\n<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open the job>",
	"blocks": []any{
		map[string]any{"type": "header", "text": map[string]any{"type": "plain_text", "text": "Plan for <!channel> & *prod*", "emoji": false}},
	},
	"attachments": []any{map[string]any{
		"color":    "#daa038",
		"fallback": "Plan for &lt;!channel&gt; &amp; *prod*\nResources: create: 1, delete: 2\nComponents: create: 3\n<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open the job>",
		"blocks": []any{
			map[string]any{"type": "section", "fields": []any{
				map[string]any{"type": "mrkdwn", "text": "*Resources*", "verbatim": true},
				map[string]any{"type": "plain_text", "text": "create: 1, delete: 2", "emoji": false},
			}},
			map[string]any{"type": "section", "fields": []any{
				map[string]any{"type": "mrkdwn", "text": "*Components*", "verbatim": true},
				map[string]any{"type": "plain_text", "text": "create: 3", "emoji": false},
			}},
			map[string]any{"type": "section", "text": map[string]any{
				"type": "mrkdwn", "text": "<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open the job>", "verbatim": true,
			}},
		},
	}},
	"unfurl_links": false,
	"unfurl_media": false,
}

var _ = Describe("Slack message", func() {
	encode := func(message Message) payload {
		GinkgoHelper()

		body, err := message.encode("")
		Expect(err).NotTo(HaveOccurred())

		var decoded payload
		Expect(json.Unmarshal(body, &decoded)).To(Succeed())

		return decoded
	}

	DescribeTable(
		"colors the attachment by what the plan does",
		func(message Message, color string) {
			Expect(encode(message).Attachments).To(ConsistOf(HaveField("Color", color)))
		},
		Entry("failed apply", Message{Resources: "delete: 1", Destructive: true, Failed: true, ThreadTS: "1.2"}, colorFailed),
		Entry("failed over succeeded", Message{Resources: "delete: 1", Failed: true, Succeeded: true}, colorFailed),
		Entry("succeeded apply", Message{Resources: "delete: 1", Destructive: true, Succeeded: true, ThreadTS: "1.2"}, colorSucceeded),
		Entry("succeeded update", Message{Resources: "delete: 1", Succeeded: true, UpdateTS: "1.2"}, colorSucceeded),
		Entry("plan reply", Message{Resources: "delete: 1", Destructive: true, ThreadTS: "1.2"}, colorDestructive),
		Entry("destructive", Message{Resources: "delete: 1", Destructive: true}, colorDestructive),
		Entry("resources", Message{Resources: "create: 1"}, colorChanged),
		Entry("components", Message{Components: "create: 1"}, colorChanged),
		Entry("nothing counted", Message{Note: "No changes."}, colorUnchanged),
	)

	It("shows the note as plain text and escapes it in the fallback", func() {
		message := encode(Message{Title: "Plan", Note: "No <!here>\nchanges."})

		Expect(message.Text).To(Equal("Plan\nNo &lt;!here&gt; changes."))
		Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(
			HaveField("Text", HaveValue(And(HaveField("Type", clientslack.PlainTextType), HaveField("Text", "No <!here> changes.")))),
		))
	})

	It("keeps oversized text within the limits of Slack", func() {
		long := strings.Repeat("ü", 5000)
		message := encode(Message{Title: long, Resources: long, Components: long, Note: long, Links: []Link{{Label: long, URL: "https://gitlab.test/"}}})

		Expect(utf8.RuneCountInString(message.Text)).To(BeNumerically("<=", 4000))
		header, ok := message.Blocks.BlockSet[0].(*clientslack.HeaderBlock)
		Expect(ok).To(BeTrue())
		Expect(utf8.RuneCountInString(header.Text.Text)).To(Equal(titleMax))
		Expect(header.Text.Text).To(HaveSuffix("…"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(HaveLen(4))

		escaped := strings.Repeat("&", 500)
		message = encode(Message{Title: escaped, Context: escaped, Note: escaped})
		Expect(utf8.RuneCountInString(message.Text)).To(BeNumerically("<=", 4000))
	})

	It("keeps context and safe links in both the blocks and notifications", func() {
		message := encode(Message{Title: "Plan", Context: "Branch: main · Stack: <!here>", Links: []Link{
			{Label: "MR !3", URL: "https://gitlab.test/mr/3"},
			{Label: "Unsafe", URL: "https://user:secret@gitlab.test/"},
			{Label: "Job", URL: "https://gitlab.test/job"},
		}})

		Expect(message.Text).To(ContainSubstring("Stack: &lt;!here&gt;"))
		Expect(message.Text).NotTo(ContainSubstring("secret"))
		links := "<https://gitlab.test/mr/3|MR !3> · <https://gitlab.test/job|Job>"
		Expect(message.Text).To(ContainSubstring(links))
		Expect(message.Attachments[0].Blocks.BlockSet).To(HaveExactElements(
			BeAssignableToTypeOf(&clientslack.ContextBlock{}),
			HaveField("Text", HaveValue(HaveField("Text", links))),
		))
	})

	It("opens the named job from a button and links it in the notification", func() {
		job := Link{Label: "tf-plan", URL: "https://gitlab.test/-/jobs/42"}
		message := encode(Message{Title: "Terraform plan", Job: job})

		Expect(message.Text).To(ContainSubstring("<https://gitlab.test/-/jobs/42|tf-plan>"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(HaveField("Elements.ElementSet", ConsistOf(And(
			HaveField("Text.Text", job.Label), HaveField("URL", job.URL),
		)))))
	})

	It("names what it counts and opens the merge request that carries it from the last button", func() {
		mergeRequest := Link{Label: "Sync !1", URL: "https://gitlab.test/-/merge_requests/1"}
		message := encode(Message{
			Title:          "Git sync",
			Resources:      "update: 1",
			ResourcesLabel: "Files",
			Job:            Link{Label: "git-sync", URL: "https://gitlab.test/-/jobs/42"},
			MergeRequest:   mergeRequest,
		})

		Expect(message.Text).To(HavePrefix("Git sync\nFiles: update: 1\n"))
		Expect(message.Text).To(HaveSuffix("<https://gitlab.test/-/merge_requests/1|Sync !1>"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(HaveExactElements(
			HaveField("Fields", HaveExactElements(HaveField("Text", "*Files*"), HaveField("Text", "update: 1"))),
			HaveField("Elements.ElementSet", HaveExactElements(
				HaveField("Text.Text", "git-sync"),
				And(HaveField("Text.Text", mergeRequest.Label), HaveField("URL", mergeRequest.URL)),
			)),
		))
	})

	It("lists the changes of each action under a bold subhead in a code block", func() {
		message := encode(Message{
			Title:      "Plan",
			Resources:  "create: 1, update: 2",
			Components: "update: 1",
			Changes: []ChangeGroup{
				{Action: "create", Names: []string{"module.app.aws_s3_bucket.logs[\"<!channel> & ```\"]"}},
				{Action: "update", Names: []string{"aws_instance.web", " ", "aws_instance.db (retained)"}},
				{Action: "delete", Names: []string{"", " \n "}},
			},
		})

		Expect(message.Attachments[0].Blocks.BlockSet).To(HaveExactElements(
			HaveField("Fields", HaveExactElements(HaveField("Text", "*Components*"), HaveField("Text", "update: 1"))),
			HaveField("Text", HaveValue(And(
				HaveField("Type", clientslack.MarkdownType),
				HaveField("Text", "*Create (1)*\n```\nmodule.app.aws_s3_bucket.logs[\"&lt;!channel&gt; &amp; ˋˋˋ\"]\n```"),
			))),
			HaveField("Text", HaveValue(HaveField("Text", "*Update (2)*\n```\naws_instance.web\naws_instance.db (retained)\n```"))),
		))
		Expect(message.Text).To(Equal("Plan\nResources: create: 1, update: 2\nComponents: update: 1\nChanges:\nCreate (1)\n" +
			"module.app.aws_s3_bucket.logs[\"&lt;!channel&gt; &amp; ```\"]\nUpdate (2)\naws_instance.web\naws_instance.db (retained)"))
		Expect(message.Text).NotTo(ContainSubstring("<!channel>"))
	})

	It("keeps markup out of the subhead", func() {
		message := encode(Message{Title: "Plan", Changes: []ChangeGroup{
			{Action: "*re*_place_ <!here>", Names: []string{"a.b"}},
			{Action: " ** ", Names: []string{"c.d"}},
		}})

		Expect(message.Attachments[0].Blocks.BlockSet).To(HaveExactElements(
			HaveField("Text", HaveValue(HaveField("Text", HavePrefix("*Replace &lt;!here&gt; (1)*\n")))),
			HaveField("Text", HaveValue(HaveField("Text", HavePrefix("*Change (1)*\n")))),
		))
	})

	It("shows a bounded number of full names and counts the rest", func() {
		long := "module.a." + strings.Repeat("x", 150)
		var updates, deletes []string
		for i := range 15 {
			updates = append(updates, fmt.Sprintf("%s[%d]", long, i))
			deletes = append(deletes, fmt.Sprintf("aws_instance.web[%d]", i))
		}
		message := encode(Message{Title: "Plan", Resources: "update: 15, delete: 15", Changes: []ChangeGroup{
			{Action: "update", Names: updates},
			{Action: "delete", Names: deletes},
			{Action: "replace", Names: []string{"aws_db_instance.main"}},
		}})

		blocks := message.Attachments[0].Blocks.BlockSet
		Expect(blocks).To(HaveLen(4))
		update := blocks[0].(*clientslack.SectionBlock).Text.Text
		Expect(update).To(HavePrefix("*Update (15)*\n```\n" + long + "[0]\n"))
		Expect(strings.Count(update, "\n")).To(Equal(15 + 2))
		deleted := blocks[1].(*clientslack.SectionBlock).Text.Text
		Expect(deleted).To(Equal("*Delete (15)*\n```\naws_instance.web[0]\naws_instance.web[1]\naws_instance.web[2]\naws_instance.web[3]\naws_instance.web[4]\n```"))
		Expect(blocks[2]).To(HaveField("Text.Text", "*Replace (1)*"))
		Expect(blocks[3]).To(HaveField("ContextElements.Elements", ConsistOf(HaveField("Text", "… and 11 more"))))
		for _, block := range blocks[:2] {
			Expect(utf8.RuneCountInString(block.(*clientslack.SectionBlock).Text.Text)).To(BeNumerically("<=", sectionMax))
		}
		Expect(utf8.RuneCountInString(message.Text)).To(BeNumerically("<=", fallbackMax))
		Expect(message.Text).To(HaveSuffix("\n… and 11 more"))
	})

	It("keeps a section of oversized names within the limits of Slack", func() {
		huge := strings.Repeat("&", 5000)
		message := encode(Message{Title: "Plan", Changes: []ChangeGroup{{Action: strings.Repeat("&", 500), Names: []string{huge, huge, "a.b"}}}})

		blocks := message.Attachments[0].Blocks.BlockSet
		Expect(blocks).To(HaveLen(2))
		Expect(utf8.RuneCountInString(blocks[0].(*clientslack.SectionBlock).Text.Text)).To(BeNumerically("<=", sectionMax))
		Expect(blocks[0].(*clientslack.SectionBlock).Text.Text).To(HaveSuffix("\na.b\n```"))
		Expect(blocks[1]).To(HaveField("ContextElements.Elements", ConsistOf(HaveField("Text", "… and 1 more"))))
		Expect(utf8.RuneCountInString(message.Text)).To(BeNumerically("<=", fallbackMax))
	})

	It("keeps the Resources row without any changes", func() {
		message := encode(Message{Title: "Plan", Resources: "create: 1", Changes: []ChangeGroup{{Action: "create", Names: []string{"", " \n "}}, {Action: "update"}}})

		Expect(message.Text).To(Equal("Plan\nResources: create: 1"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(
			HaveField("Fields", HaveExactElements(HaveField("Text", "*Resources*"), HaveField("Text", "create: 1"))),
		))
	})

	It("opens the pipeline and the job from buttons in one row", func() {
		pipeline := Link{Label: "Pipeline #7", URL: "https://gitlab.test/-/pipelines/7"}
		job := Link{Label: "tf-plan", URL: "https://gitlab.test/-/jobs/42"}
		message := encode(Message{Title: "Terraform plan", Pipeline: pipeline, Job: job})

		Expect(message.Text).To(Equal("Terraform plan\n<https://gitlab.test/-/pipelines/7|Pipeline #7>\n<https://gitlab.test/-/jobs/42|tf-plan>"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(HaveField("Elements.ElementSet", HaveExactElements(
			And(HaveField("ActionID", "open_pipeline"), HaveField("Text.Text", pipeline.Label), HaveField("URL", pipeline.URL)),
			And(HaveField("ActionID", "open_job"), HaveField("Text.Text", job.Label), HaveField("URL", job.URL)),
		))))
	})

	It("opens the deploy job from a button after the pipeline and the job", func() {
		pipeline := Link{Label: "Pipeline #7", URL: "https://gitlab.test/-/pipelines/7"}
		job := Link{Label: "tf-plan", URL: "https://gitlab.test/-/jobs/42"}
		deploy := Link{Label: "tf-apply", URL: "https://gitlab.test/-/jobs/43"}
		message := encode(Message{Title: "Terraform plan", Pipeline: pipeline, Job: job, DeployJob: deploy})

		Expect(message.Text).To(HaveSuffix("\n<https://gitlab.test/-/jobs/42|tf-plan>\n<https://gitlab.test/-/jobs/43|tf-apply>"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(HaveField("Elements.ElementSet", HaveExactElements(
			HaveField("ActionID", "open_pipeline"),
			HaveField("ActionID", "open_job"),
			And(HaveField("ActionID", "open_deploy_job"), HaveField("Text.Text", deploy.Label), HaveField("URL", deploy.URL)),
		))))
	})

	DescribeTable(
		"keeps a safe button when the other link is unsafe",
		func(pipeline Link, job Link, id string, label string) {
			message := encode(Message{Title: "Plan", Pipeline: pipeline, Job: job})

			Expect(message.Text).NotTo(ContainSubstring("secret"))
			Expect(message.Attachments[0].Blocks.BlockSet).To(ConsistOf(HaveField("Elements.ElementSet", ConsistOf(
				And(HaveField("ActionID", id), HaveField("Text.Text", label)),
			))))
		},
		Entry("unsafe pipeline", Link{Label: "Pipeline", URL: "https://user:secret@gitlab.test/"}, Link{Label: "Job", URL: "https://gitlab.test/job"}, "open_job", "Job"),
		Entry("unlabelled pipeline", Link{URL: "https://gitlab.test/secret"}, Link{Label: "Job", URL: "https://gitlab.test/job"}, "open_job", "Job"),
		Entry("unsafe job", Link{Label: "Pipeline", URL: "https://gitlab.test/pipeline"}, Link{Label: "Job", URL: "javascript:secret"}, "open_pipeline", "Pipeline"),
	)

	DescribeTable(
		"validates the deploy job apart from the other buttons",
		func(message Message, ids ...string) {
			message.Title = "Plan"
			matchers := []any{}
			for _, id := range ids {
				matchers = append(matchers, HaveField("ActionID", id))
			}

			encoded := encode(message)
			Expect(encoded.Text).NotTo(ContainSubstring("secret"))
			Expect(encoded.Attachments[0].Blocks.BlockSet).To(ConsistOf(HaveField("Elements.ElementSet", HaveExactElements(matchers...))))
		},
		Entry(
			"unsafe deploy job",
			Message{Job: Link{Label: "Job", URL: "https://gitlab.test/job"}, DeployJob: Link{Label: "Deploy", URL: "https://user:secret@gitlab.test/"}},
			"open_job",
		),
		Entry(
			"unlabelled deploy job",
			Message{Pipeline: Link{Label: "Pipeline", URL: "https://gitlab.test/p"}, DeployJob: Link{URL: "https://gitlab.test/secret"}},
			"open_pipeline",
		),
		Entry(
			"only the deploy job",
			Message{Pipeline: Link{Label: "Pipeline", URL: "javascript:secret"}, Job: Link{Label: "Job"}, DeployJob: Link{Label: "Deploy", URL: "https://gitlab.test/deploy"}},
			"open_deploy_job",
		),
	)

	It("adds no buttons without safe links", func() {
		message := encode(Message{Title: "Plan", Pipeline: Link{Label: "Pipeline", URL: "ftp://gitlab.test/"}, Job: Link{Label: "Job"}})

		Expect(message.Text).To(Equal("Plan"))
		Expect(message.Attachments[0].Blocks.BlockSet).To(BeEmpty())
	})

	DescribeTable(
		"links only safe HTTP URLs",
		func(target string, label string, expected string) {
			Expect(link(target, label)).To(Equal(expected))
		},
		Entry("escaped URL and label", "https://gitlab.test/-/jobs/1?a=1&b=2", "Open|<job>\n", "<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open¦&lt;job&gt;>"),
		Entry("unsafe scheme", "javascript:alert(1)", "Open", ""),
		Entry("markup in the URL", "https://gitlab.test/a|b", "Open", ""),
		Entry("mention in the URL", "https://gitlab.test/><!channel>", "Open", ""),
		Entry("credentials in the URL", "https://user:secret@gitlab.test/", "Open", ""),
		Entry("oversized URL", "https://gitlab.test/"+strings.Repeat("a", urlMax), "Open", ""),
		Entry("no URL", "", "Open", ""),
		Entry("no label", "https://gitlab.test/", " ", ""),
	)
})
