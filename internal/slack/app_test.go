package slack

import (
	"context"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Slack app", func() {
	const token = "xoxb-1-secret"

	Describe("Post", func() {
		var (
			server  *ghttp.Server
			subject Poster
		)

		BeforeEach(func() {
			server = ghttp.NewTLSServer()
			DeferCleanup(server.Close)

			path, ok := strings.CutPrefix(postMessageUrl, "https://slack.com/")
			Expect(ok).To(BeTrue())

			var err error
			subject, err = newApp(Config{Token: token, Channel: "C0123456789"}, server.HTTPTestServer.Client(), server.URL()+"/"+path)
			Expect(err).NotTo(HaveOccurred())
		})

		It("posts the text to the channel with the bot token", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, "/api/chat.postMessage"),
				ghttp.VerifyHeaderKV("Authorization", "Bearer "+token),
				ghttp.VerifyJSONRepresenting(map[string]string{"channel": "C0123456789", "text": "a <b>"}),
				ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]bool{"ok": true}),
			))

			Expect(subject.Post(context.Background(), "a <b>")).To(Succeed())
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		DescribeTable(
			"reports failures without exposing the response body",
			func(handler http.HandlerFunc, message string) {
				server.AppendHandlers(handler)

				err := subject.Post(context.Background(), "text")

				Expect(err).To(MatchError(message))
				Expect(err.Error()).NotTo(ContainSubstring(token))
			},
			Entry(
				"Slack refusal",
				ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": false, "error": "not_in_channel"}),
				"Slack refused the message: not_in_channel",
			),
			Entry("unsafe error code", ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": false, "error": token + " was revoked"}), "Slack refused the message"),
			Entry("invalid JSON", ghttp.RespondWith(http.StatusOK, token), "Slack answered with a body that is not readable"),
			Entry("HTTP failure", ghttp.RespondWith(http.StatusInternalServerError, token), "Slack answered with status 500"),
		)

		It("reports a connection failure without exposing the token", func() {
			server.Close()

			Expect(subject.Post(context.Background(), "text")).To(MatchError("the connection to Slack failed"))
		})
	})

	DescribeTable(
		"rejects invalid credentials or channel IDs",
		func(config Config, message string) {
			_, err := NewPoster(config)

			Expect(err).To(MatchError(message))
			Expect(err.Error()).NotTo(ContainSubstring("secret"))
		},
		Entry("a user token", Config{Token: "xoxp-1-secret", Channel: "C0123456789"}, "the Slack token is not the bot token of an app"),
		Entry("a channel name", Config{Token: token, Channel: "#infrastructure"}, "the Slack channel is not a channel ID"),
	)
})
