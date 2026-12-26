package slack

import (
	"context"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Slack webhook", func() {
	Describe("Post", func() {
		var (
			server  *ghttp.Server
			subject Poster
		)

		BeforeEach(func() {
			server = ghttp.NewTLSServer()
			DeferCleanup(server.Close)

			var err error
			subject, err = newWebhook(Config{WebhookUrl: server.URL() + "/services/secret"}, server.HTTPTestServer.Client())
			Expect(err).NotTo(HaveOccurred())
		})

		It("posts the text as JSON", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, "/services/secret"),
				ghttp.VerifyJSONRepresenting(map[string]string{"text": "a <b>"}),
				ghttp.RespondWith(http.StatusOK, "ok"),
			))

			Expect(subject.Post(context.Background(), "a <b>")).To(Succeed())
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		It("omits the webhook URL from HTTP errors", func() {
			server.AppendHandlers(ghttp.RespondWith(http.StatusForbidden, "invalid_token for /services/secret"))

			Expect(subject.Post(context.Background(), "text")).To(MatchError("Slack answered with status 403"))
		})

		It("omits the webhook URL from connection errors", func() {
			server.Close()

			Expect(subject.Post(context.Background(), "text")).To(MatchError("the connection to Slack failed"))
		})
	})

	DescribeTable(
		"rejects webhook URLs without HTTPS",
		func(url string) {
			_, err := NewPoster(Config{WebhookUrl: url})

			Expect(err).To(MatchError("the Slack webhook URL is not an https URL"))
			Expect(err.Error()).NotTo(ContainSubstring("secret"))
		},
		Entry("empty", ""),
		Entry("plain HTTP", "http://hooks.slack.test/services/secret"),
		Entry("missing scheme", "hooks.slack.test/services/secret"),
	)
})

var _ = Describe("Slack configuration", func() {
	const webhookUrl = "https://hooks.slack.test/services/secret"

	DescribeTable(
		"requires an enabled destination with credentials",
		func(config Config, configured bool) {
			Expect(config.Configured()).To(Equal(configured))
		},
		Entry("an app token and its channel", Config{Enabled: true, Token: "xoxb-1", Channel: "C1"}, true),
		Entry("a webhook", Config{Enabled: true, WebhookUrl: webhookUrl}, true),
		Entry("an app token alone", Config{Enabled: true, Token: "xoxb-1"}, false),
		Entry("a channel alone", Config{Enabled: true, Channel: "C1"}, false),
		Entry("turned off", Config{Token: "xoxb-1", Channel: "C1", WebhookUrl: webhookUrl}, false),
	)

	DescribeTable(
		"selects the poster",
		func(config Config, expected Poster) {
			poster, err := NewPoster(config)

			Expect(err).NotTo(HaveOccurred())
			Expect(poster).To(BeAssignableToTypeOf(expected))
		},
		Entry("prefers the app", Config{Token: "xoxb-1", Channel: "C1", WebhookUrl: webhookUrl}, &app{}),
		Entry("falls back to the webhook without a channel", Config{Token: "xoxb-1", WebhookUrl: webhookUrl}, &webhook{}),
	)
})

var _ = Describe("Slack formatting", func() {
	It("escapes mentions and ampersands", func() {
		Expect(Escape("<!channel> & <@U1>")).To(Equal("&lt;!channel&gt; &amp; &lt;@U1&gt;"))
	})

	DescribeTable(
		"links only safe HTTP URLs",
		func(target string, label string, expected string) {
			Expect(Link(target, label)).To(Equal(expected))
		},
		Entry("escaped URL and label", "https://gitlab.test/-/jobs/1?a=1&b=2", "Open|<job>", "<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open¦&lt;job&gt;>"),
		Entry("unsafe scheme", "javascript:alert(1)", "Open", "Open"),
		Entry("markup in the URL", "https://gitlab.test/a|b", "Open", "Open"),
	)
})
