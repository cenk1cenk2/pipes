package slack

import (
	"encoding/json"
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
		Entry("succeeded apply", Message{Resources: "delete: 1", Destructive: true, ThreadTS: "1.2"}, colorSucceeded),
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
