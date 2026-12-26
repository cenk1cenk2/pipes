package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

var _ = Describe("Plan discussion", func() {
	var (
		config = MergeRequestReportConfig{
			ProjectId:         "3",
			MergeRequestIid:   7,
			Identifier:        "plan:cache",
			LegacyIdentifiers: []string{"plan:cache:deploy-planned", "plan"},
		}
		marker      = mergeRequestReportMarker("plan:cache")
		discussions = "/api/v4/projects/3/merge_requests/7/discussions"
		notes       = "/api/v4/projects/3/merge_requests/7/notes"
	)

	var (
		server *ghttp.Server
		client ReportAdapter
	)

	BeforeEach(func() {
		server = ghttp.NewServer()
		DeferCleanup(server.Close)

		var err error
		client, err = NewReportAdapter(MergeRequestReportConfig{Token: "fixture", ApiUrl: server.URL() + "/api/v4"})
		Expect(err).NotTo(HaveOccurred())
	})

	individual := func(id string, note int64, body string) *clientgitlab.Discussion {
		return &clientgitlab.Discussion{
			ID:             id,
			IndividualNote: true,
			Notes:          []*clientgitlab.Note{{ID: note, Body: body}},
		}
	}

	thread := func(id string, notes ...*clientgitlab.Note) *clientgitlab.Discussion {
		return &clientgitlab.Discussion{ID: id, Notes: notes}
	}

	listing := func(pages ...[]*clientgitlab.Discussion) {
		for index, page := range pages {
			header := http.Header{}
			if index+1 < len(pages) {
				header.Set("X-Next-Page", fmt.Sprint(index+2))
			}

			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodGet, discussions),
				ghttp.VerifyForm(url.Values{"page": {fmt.Sprint(index + 1)}, "per_page": {"100"}}),
				ghttp.RespondWithJSONEncoded(http.StatusOK, page, header),
			))
		}
	}

	updates := func(note int64, body string) {
		server.AppendHandlers(ghttp.CombineHandlers(
			ghttp.VerifyRequest(http.MethodPut, fmt.Sprintf("%s/%d", notes, note)),
			ghttp.VerifyJSONRepresenting(map[string]string{"body": body}),
			ghttp.RespondWithJSONEncoded(http.StatusOK, &clientgitlab.Note{ID: note}),
		))
	}

	Describe("upsert", func() {
		It("posts a plain note that can not hold up the merge and returns the discussion it roots", func() {
			listing([]*clientgitlab.Discussion{})
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, notes),
				ghttp.VerifyJSONRepresenting(map[string]string{"body": "preview\n\n" + marker}),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 11}),
			))
			listing(
				[]*clientgitlab.Discussion{individual("human", 10, "looks good")},
				[]*clientgitlab.Discussion{individual("preview", 11, "preview\n\n"+marker)},
			)

			id, err := UpsertPlanDiscussion(context.Background(), client, config, "preview\n")

			Expect(err).NotTo(HaveOccurred())
			Expect(id).To(Equal("preview"))
			Expect(server.ReceivedRequests()).To(HaveLen(4))
		})

		It("rewrites the preview with the plan after the merge and lets the apply reply to it", func() {
			listing(
				[]*clientgitlab.Discussion{individual("human", 10, "looks good")},
				[]*clientgitlab.Discussion{individual("preview", 11, "preview\n\n"+marker)},
			)
			updates(11, "merged\n\n"+marker)
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/preview/notes"),
				ghttp.VerifyJSONRepresenting(map[string]string{"body": "applied"}),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 12}),
			))

			id, err := UpsertPlanDiscussion(context.Background(), client, config, "merged")
			Expect(err).NotTo(HaveOccurred())
			Expect(id).To(Equal("preview"))

			Expect(ReplyDeployResult(context.Background(), client, config, id, "applied")).To(Succeed())
			Expect(server.ReceivedRequests()).To(HaveLen(4))
		})

		It("prefers the current marker over a legacy one listed before it", func() {
			listing(
				[]*clientgitlab.Discussion{individual("legacy", 10, "old\n\n"+mergeRequestReportMarker("plan"))},
				[]*clientgitlab.Discussion{individual("current", 11, "preview\n\n"+marker)},
			)
			updates(11, "plan\n\n"+marker)

			Expect(UpsertPlanDiscussion(context.Background(), client, config, "plan")).To(Equal("current"))
		})

		DescribeTable(
			"adopts the note of a legacy identifier",
			func(discussion *clientgitlab.Discussion) {
				listing([]*clientgitlab.Discussion{discussion})
				updates(discussion.Notes[0].ID, "plan\n\n"+marker)

				Expect(UpsertPlanDiscussion(context.Background(), client, config, "plan")).To(Equal(discussion.ID))
			},
			Entry("a deploy plan thread that already has replies", thread(
				"deploy-planned",
				&clientgitlab.Note{ID: 20, Type: clientgitlab.DiscussionNote, Body: "plan\n\n" + mergeRequestReportMarker("plan:cache:deploy-planned")},
				&clientgitlab.Note{ID: 21, Type: clientgitlab.DiscussionNote, Body: "applied"},
			)),
			Entry("a preview named after the job alone", individual("job", 30, "preview\n\n"+mergeRequestReportMarker("plan"))),
		)

		It("leaves notes that only quote the marker to whoever wrote them", func() {
			unrelated := []*clientgitlab.Discussion{
				thread(
					"quoted",
					&clientgitlab.Note{ID: 40, Type: clientgitlab.DiscussionNote, Body: "question"},
					&clientgitlab.Note{ID: 41, Type: clientgitlab.DiscussionNote, Body: "reply quoting " + marker},
				),
				thread("diff", &clientgitlab.Note{ID: 42, Type: clientgitlab.DiffNote, Body: "on the diff " + marker}),
				{ID: "system", IndividualNote: true, Notes: []*clientgitlab.Note{{ID: 43, System: true, Body: "mentioned in " + marker}}},
			}

			listing(unrelated)
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, notes),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 44}),
			))
			listing(append(unrelated, individual("plan", 44, "plan\n\n"+marker)))

			Expect(UpsertPlanDiscussion(context.Background(), client, config, "plan")).To(Equal("plan"))
			Expect(server.ReceivedRequests()).To(HaveLen(3))
		})

		It("fails when the created note does not show up in a discussion", func() {
			listing([]*clientgitlab.Discussion{})
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, notes),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 11}),
			))
			listing([]*clientgitlab.Discussion{})

			_, err := UpsertPlanDiscussion(context.Background(), client, config, "plan")

			Expect(err).To(MatchError(ContainSubstring("plan note 11")))
		})

		It("posts nothing when the discussions can not be listed", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodGet, discussions),
				ghttp.RespondWith(http.StatusForbidden, `{"message":"403 Forbidden"}`),
			))

			_, err := UpsertPlanDiscussion(context.Background(), client, config, "plan")

			Expect(err).To(MatchError(ContainSubstring("list GitLab merge request discussions")))
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		It("refuses a plan without an identifier to find it again by", func() {
			_, err := UpsertPlanDiscussion(context.Background(), client, MergeRequestReportConfig{ProjectId: "3", MergeRequestIid: 7}, "plan")

			Expect(err).To(HaveOccurred())
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})
	})

	Describe("reply", func() {
		It("adds a reply to the discussion for every attempt", func() {
			for _, body := range []string{"failed", "applied"} {
				server.AppendHandlers(ghttp.CombineHandlers(
					ghttp.VerifyRequest(http.MethodPost, discussions+"/thread/notes"),
					ghttp.VerifyJSONRepresenting(map[string]string{"body": body}),
					ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 2}),
				))
			}

			Expect(ReplyDeployResult(context.Background(), client, config, "thread", "failed")).To(Succeed())
			Expect(ReplyDeployResult(context.Background(), client, config, "thread", "applied")).To(Succeed())
			Expect(server.ReceivedRequests()).To(HaveLen(2))
		})

		It("fails when GitLab rejects the reply", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/gone/notes"),
				ghttp.RespondWith(http.StatusNotFound, `{"message":"404 Not found"}`),
			))

			Expect(ReplyDeployResult(context.Background(), client, config, "gone", "applied")).
				To(MatchError(ContainSubstring("gone")))
		})

		It("refuses a reply without a discussion to post it in", func() {
			Expect(ReplyDeployResult(context.Background(), client, config, "", "applied")).NotTo(Succeed())
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})
	})
})
