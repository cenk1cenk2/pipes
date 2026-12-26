package slack

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Slack webhook", func() {
	It("posts the text as the JSON body of the webhook", func() {
		var body string
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			body = string(data)
		}))
		defer server.Close()

		poster, err := newWebhook(Config{WebhookUrl: server.URL + "/services/secret"}, server.Client())
		Expect(err).NotTo(HaveOccurred())
		Expect(poster.Post(context.Background(), "a <b>")).To(Succeed())
		Expect(body).To(Equal(`{"text":"a <b>"}`))
	})

	It("never names the webhook in a failure", func() {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "invalid_token for /services/secret", http.StatusForbidden)
		}))
		defer server.Close()

		poster, err := newWebhook(Config{WebhookUrl: server.URL + "/services/secret"}, server.Client())
		Expect(err).NotTo(HaveOccurred())
		Expect(poster.Post(context.Background(), "text")).To(MatchError("Slack answered with status 403"))

		server.Close()
		err = poster.Post(context.Background(), "text")
		Expect(err).To(MatchError("the connection to Slack failed"))
	})

	It("takes only an https webhook", func() {
		for _, url := range []string{"", "http://hooks.slack.test/services/secret", "hooks.slack.test/services/secret"} {
			_, err := NewWebhook(Config{WebhookUrl: url})
			Expect(err).To(MatchError("the Slack webhook URL is not an https URL"))
			Expect(err.Error()).NotTo(ContainSubstring("secret"))
		}
	})

	It("escapes markup and links only http URLs", func() {
		Expect(Escape("<!channel> & <@U1>")).To(Equal("&lt;!channel&gt; &amp; &lt;@U1&gt;"))
		Expect(Link("https://gitlab.test/-/jobs/1?a=1&b=2", "Open|<job>")).To(Equal("<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open¦&lt;job&gt;>"))
		Expect(Link("javascript:alert(1)", "Open")).To(Equal("Open"))
		Expect(Link("https://gitlab.test/a|b", "Open")).To(Equal("Open"))
	})
})
