package gitlab

import (
	"context"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Child pipeline lineage", func() {
	var server *ghttp.Server

	BeforeEach(func() {
		server = ghttp.NewServer()
		DeferCleanup(server.Close)
	})

	// reads the trigger jobs of the parent the way GitLab answers with them.
	verify := func(responses ...http.HandlerFunc) error {
		server.AppendHandlers(responses...)
		adapter, err := NewReportAdapter(MergeRequestReportConfig{Token: "fixture", ApiUrl: server.URL() + "/api/v4"})
		Expect(err).NotTo(HaveOccurred())

		return VerifyChildOfPush(context.Background(), adapter, "3", 41, 42, "abc", "main")
	}

	bridges := func(downstream int) http.HandlerFunc {
		return ghttp.CombineHandlers(
			ghttp.VerifyRequest(http.MethodGet, "/api/v4/projects/3/pipelines/41/bridges"),
			ghttp.VerifyHeaderKV("Private-Token", "fixture"),
			ghttp.RespondWithJSONEncoded(http.StatusOK, []any{map[string]any{
				"id": 1, "name": "infrastructure", "tag": false,
				"pipeline":            map[string]any{"id": 41, "project_id": 7, "source": "push", "ref": "main", "sha": "abc"},
				"downstream_pipeline": map[string]any{"id": downstream, "project_id": 7, "source": "parent_pipeline", "ref": "main", "sha": "abc"},
			}}),
		)
	}

	It("confirms a child that a trigger job of the push pipeline started", func() {
		Expect(verify(bridges(42))).To(Succeed())
	})

	It("refuses a child that no trigger job of the parent started", func() {
		Expect(verify(bridges(43))).To(MatchError(ErrPipelineLineage))
	})

	It("tells a GitLab that can not be asked apart from a lineage it does not confirm", func() {
		err := verify(ghttp.RespondWith(http.StatusForbidden, nil))

		Expect(err).To(HaveOccurred())
		Expect(err).NotTo(MatchError(ErrPipelineLineage))
	})
})
