package slack

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Slack app", func() {
	const (
		token  = "xoxb-1-secret"
		parent = "1503435956.000247"
		posted = "1503435999.000300"
	)

	Describe("Send", func() {
		var (
			server  *ghttp.Server
			subject Adapter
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

		It("posts the message to the channel with the bot token", func() {
			expected := maps.Clone(rendered)
			expected["channel"] = "C0123456789"
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, "/api/chat.postMessage"),
				ghttp.VerifyHeaderKV("Authorization", "Bearer "+token),
				ghttp.VerifyJSONRepresenting(expected),
				ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": true, "ts": posted}),
			))

			ts, err := subject.Send(context.Background(), sent)

			Expect(err).NotTo(HaveOccurred())
			Expect(ts).To(Equal(posted))
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		DescribeTable(
			"replies to the plan with the outcome of its apply",
			func(failed bool, color string) {
				reply := sent
				reply.ThreadTS = parent
				reply.Failed = failed
				server.AppendHandlers(ghttp.CombineHandlers(
					func(_ http.ResponseWriter, request *http.Request) {
						var body map[string]any
						Expect(json.NewDecoder(request.Body).Decode(&body)).To(Succeed())
						Expect(body).To(And(
							HaveKeyWithValue("channel", "C0123456789"),
							HaveKeyWithValue("thread_ts", parent),
							HaveKeyWithValue("attachments", ConsistOf(HaveKeyWithValue("color", color))),
						))
					},
					ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": true, "ts": posted, "message": map[string]string{"thread_ts": parent}}),
				))

				ts, err := subject.Send(context.Background(), reply)

				Expect(err).NotTo(HaveOccurred())
				Expect(ts).To(Equal(posted))
				Expect(server.ReceivedRequests()).To(HaveLen(1))
			},
			Entry("success", false, colorSucceeded),
			Entry("failure", true, colorFailed),
		)

		DescribeTable(
			"reports a missing parent without posting again",
			func(answer map[string]any, message string) {
				reply := sent
				reply.ThreadTS = parent
				server.AppendHandlers(ghttp.RespondWithJSONEncoded(http.StatusOK, answer))

				ts, err := subject.Send(context.Background(), reply)

				Expect(err).To(MatchError(message))
				Expect(ts).To(BeEmpty())
				Expect(server.ReceivedRequests()).To(HaveLen(1))
			},
			Entry("refused by Slack", map[string]any{"ok": false, "error": "thread_not_found"}, "Slack refused the message: thread_not_found"),
			Entry("posted to the channel", map[string]any{"ok": true, "ts": posted, "message": map[string]string{}}, "Slack posted the reply outside of its thread"),
			Entry(
				"posted to another thread",
				map[string]any{"ok": true, "ts": posted, "message": map[string]string{"thread_ts": posted}},
				"Slack posted the reply outside of its thread",
			),
		)

		It("sends no reply to a malformed timestamp", func() {
			reply := sent
			reply.ThreadTS = token

			_, err := subject.Send(context.Background(), reply)

			Expect(err).To(MatchError("the Slack thread is not a message timestamp"))
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})

		DescribeTable(
			"reports failures without exposing the response body",
			func(handler http.HandlerFunc, message string) {
				server.AppendHandlers(handler)

				ts, err := subject.Send(context.Background(), sent)

				Expect(ts).To(BeEmpty())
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
			Entry(
				"unusable timestamp",
				ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": true, "ts": token}),
				"Slack posted the message without a usable timestamp",
			),
			Entry("HTTP failure", ghttp.RespondWith(http.StatusInternalServerError, token), "Slack answered with status 500"),
		)

		It("reports a connection failure without exposing the token", func() {
			server.Close()

			_, err := subject.Send(context.Background(), sent)

			Expect(err).To(MatchError("the connection to Slack failed"))
		})
	})

	DescribeTable(
		"rejects invalid credentials or channel IDs",
		func(config Config, message string) {
			_, err := NewAdapter(config)

			Expect(err).To(MatchError(message))
			Expect(err.Error()).NotTo(ContainSubstring("secret"))
		},
		Entry("a user token", Config{Token: "xoxp-1-secret", Channel: "C0123456789"}, "the Slack token is not the bot token of an app"),
		Entry("a channel name", Config{Token: token, Channel: "#infrastructure"}, "the Slack channel is not a channel ID"),
	)
})
