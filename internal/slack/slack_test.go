package slack

import (
	"context"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Slack webhook", func() {
	Describe("Send", func() {
		var (
			server  *ghttp.Server
			subject Adapter
		)

		BeforeEach(func() {
			server = ghttp.NewTLSServer()
			DeferCleanup(server.Close)

			var err error
			subject, err = newWebhook(Config{WebhookUrl: server.URL() + "/services/secret"}, server.HTTPTestServer.Client())
			Expect(err).NotTo(HaveOccurred())
		})

		It("posts the same message without a channel", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, "/services/secret"),
				ghttp.VerifyJSONRepresenting(rendered),
				ghttp.RespondWith(http.StatusOK, "ok"),
			))

			ts, err := subject.Send(context.Background(), sent)

			Expect(err).NotTo(HaveOccurred())
			Expect(ts).To(BeEmpty())
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		It("sends no reply", func() {
			reply := sent
			reply.ThreadTS = "1503435956.000247"

			_, err := subject.Send(context.Background(), reply)

			Expect(err).To(MatchError("a Slack webhook can not reply to a message"))
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})

		It("updates no message", func() {
			update := sent
			update.UpdateTS = "1503435956.000247"

			_, err := subject.Send(context.Background(), update)

			Expect(err).To(MatchError("a Slack webhook can not update a message"))
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})

		It("omits the webhook URL from HTTP errors", func() {
			server.AppendHandlers(ghttp.RespondWith(http.StatusForbidden, "invalid_token for /services/secret"))

			_, err := subject.Send(context.Background(), sent)

			Expect(err).To(MatchError("Slack answered with status 403"))
		})

		It("omits the webhook URL from connection errors", func() {
			server.Close()

			_, err := subject.Send(context.Background(), sent)

			Expect(err).To(MatchError("the connection to Slack failed"))
		})
	})

	DescribeTable(
		"rejects webhook URLs without HTTPS",
		func(url string) {
			_, err := NewAdapter(Config{WebhookUrl: url})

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
		"selects the adapter",
		func(config Config, expected Adapter) {
			adapter, err := NewAdapter(config)

			Expect(err).NotTo(HaveOccurred())
			Expect(adapter).To(BeAssignableToTypeOf(expected))
		},
		Entry("prefers the app", Config{Token: "xoxb-1", Channel: "C1", WebhookUrl: webhookUrl}, &app{}),
		Entry("falls back to the webhook without a channel", Config{Token: "xoxb-1", WebhookUrl: webhookUrl}, &webhook{}),
	)
})
