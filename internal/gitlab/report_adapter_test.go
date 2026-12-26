package gitlab

import (
	"context"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

var _ = Describe("Report adapter", func() {
	It("finds the named deploy job on a later page", func() {
		server := ghttp.NewServer()
		DeferCleanup(server.Close)
		server.AppendHandlers(
			ghttp.RespondWithJSONEncoded(http.StatusOK, []clientgitlab.Job{{Name: "plan"}}, http.Header{"X-Next-Page": {"2"}}),
			ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodGet, "/api/v4/projects/3/pipelines/42/jobs", "page=2&per_page=100"),
				ghttp.RespondWithJSONEncoded(http.StatusOK, []clientgitlab.Job{{Name: "deploy", ID: 123}}),
			),
		)
		adapter, err := NewReportAdapter(MergeRequestReportConfig{Token: "fixture", ApiUrl: server.URL() + "/api/v4"})
		Expect(err).NotTo(HaveOccurred())

		job, err := PipelineJob(context.Background(), adapter, "3", "42", "deploy")
		Expect(err).NotTo(HaveOccurred())
		Expect(job).To(HaveField("ID", int64(123)))
	})

	It("reaches the commit, the pipeline and the notes with the token of the report", func() {
		server := ghttp.NewServer()
		DeferCleanup(server.Close)

		for _, path := range []string{
			"/api/v4/projects/3/repository/commits/abc/merge_requests",
			"/api/v4/projects/3/pipelines/42/jobs",
			"/api/v4/projects/3/merge_requests/7/notes",
		} {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodGet, path),
				ghttp.VerifyHeaderKV("Private-Token", "fixture"),
				ghttp.RespondWithJSONEncoded(http.StatusOK, []any{}),
			))
		}

		adapter, err := NewReportAdapter(MergeRequestReportConfig{Token: "fixture", ApiUrl: server.URL() + "/api/v4"})
		Expect(err).NotTo(HaveOccurred())
		Expect(server.ReceivedRequests()).To(BeEmpty())

		_, err = MergedMergeRequests(context.Background(), adapter, "3", "abc", "main")
		Expect(err).NotTo(HaveOccurred())
		_, _, err = adapter.ListPipelineJobs("3", 42, &clientgitlab.ListJobsOptions{})
		Expect(err).NotTo(HaveOccurred())
		_, _, err = adapter.ListMergeRequestNotes("3", 7, &clientgitlab.ListMergeRequestNotesOptions{})
		Expect(err).NotTo(HaveOccurred())

		Expect(server.ReceivedRequests()).To(HaveLen(3))
	})
})
