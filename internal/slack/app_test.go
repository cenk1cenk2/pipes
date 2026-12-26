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

			path, ok := strings.CutPrefix(apiUrl, "https://slack.com/")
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
			func(failed bool, succeeded bool, color string) {
				reply := sent
				reply.ThreadTS = parent
				reply.Failed = failed
				reply.Succeeded = succeeded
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
			Entry("success", false, true, colorSucceeded),
			Entry("failure", true, false, colorFailed),
			Entry("failure over success", true, true, colorFailed),
			Entry("a plan without an outcome", false, false, colorDestructive),
		)

		It("updates the message through chat.update", func() {
			expected := maps.Clone(rendered)
			delete(expected, "unfurl_links")
			delete(expected, "unfurl_media")
			expected["channel"] = "C0123456789"
			expected["ts"] = parent
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, "/api/chat.update"),
				ghttp.VerifyHeaderKV("Authorization", "Bearer "+token),
				ghttp.VerifyJSONRepresenting(expected),
				ghttp.RespondWithJSONEncoded(http.StatusOK, map[string]any{"ok": true, "channel": "C0123456789", "ts": parent}),
			))
			message := sent
			message.UpdateTS = parent

			ts, err := subject.Send(context.Background(), message)

			Expect(err).NotTo(HaveOccurred())
			Expect(ts).To(Equal(parent))
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		DescribeTable(
			"reports a failed update without posting a new message",
			func(answer map[string]any, message string) {
				update := sent
				update.UpdateTS = parent
				server.AppendHandlers(ghttp.CombineHandlers(
					ghttp.VerifyRequest(http.MethodPost, "/api/chat.update"),
					ghttp.RespondWithJSONEncoded(http.StatusOK, answer),
				))

				ts, err := subject.Send(context.Background(), update)

				Expect(err).To(MatchError(message))
				Expect(ts).To(BeEmpty())
				Expect(server.ReceivedRequests()).To(HaveLen(1))
			},
			Entry("refused by Slack", map[string]any{"ok": false, "error": "message_not_found"}, "Slack refused the message: message_not_found"),
			Entry("another message", map[string]any{"ok": true, "ts": posted}, "Slack updated another message than the one it was asked to"),
			Entry("no timestamp", map[string]any{"ok": true}, "Slack updated another message than the one it was asked to"),
		)

		DescribeTable(
			"sends nothing for an unusable update",
			func(updateTS string, threadTS string, message string) {
				update := sent
				update.UpdateTS = updateTS
				update.ThreadTS = threadTS

				_, err := subject.Send(context.Background(), update)

				Expect(err).To(MatchError(message))
				Expect(err.Error()).NotTo(ContainSubstring(token))
				Expect(server.ReceivedRequests()).To(BeEmpty())
			},
			Entry("a malformed timestamp", token, "", "the Slack message to update is not a message timestamp"),
			Entry("a timestamp with markup", parent+"<!here>", "", "the Slack message to update is not a message timestamp"),
			Entry("a reply", parent, parent, "a Slack message can not be updated and posted as a reply at once"),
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
