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
				ghttp.VerifyJSONRepresenting(map[string]string{"body": "preview\n\n" + previewMarker + "\n\n" + marker}),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 11}),
			))
			listing(
				[]*clientgitlab.Discussion{individual("human", 10, "looks good")},
				[]*clientgitlab.Discussion{individual("preview", 11, "preview\n\n"+marker)},
			)

			id, err := NewPlanDiscussion(client, config).Upsert(context.Background(), "preview\n", "")

			Expect(err).NotTo(HaveOccurred())
			Expect(id).To(Equal("preview"))
			Expect(server.ReceivedRequests()).To(HaveLen(4))
		})

		It("rewrites the preview with the plan after the merge and lets the apply reply to it", func() {
			listing(
				[]*clientgitlab.Discussion{individual("human", 10, "looks good")},
				[]*clientgitlab.Discussion{individual("preview", 11, "preview\n\n"+marker)},
			)
			updates(11, "merged\n\n"+deploymentMarker("42")+"\n\n"+marker)
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/preview/notes"),
				ghttp.VerifyJSONRepresenting(map[string]string{"body": "applied"}),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 12}),
			))

			id, err := NewPlanDiscussion(client, config).Upsert(context.Background(), "merged", "42")
			Expect(err).NotTo(HaveOccurred())
			Expect(id).To(Equal("preview"))

			Expect(NewPlanDiscussion(client, config).Reply(context.Background(), id, "applied")).To(Equal(int64(12)))
			Expect(server.ReceivedRequests()).To(HaveLen(4))
		})

		It("archives the preview in a reply without its quick actions before the plan after the merge takes its place", func() {
			preview := "## Preview\n\n/merge\n  /approve\n\n```diff\n/keep\n```\n\n````\n```\n/inside\n````\n/label ~x"
			listing([]*clientgitlab.Discussion{individual("preview", 11, preview+"\n\n"+previewMarker+"\n\n"+marker)})
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/preview/notes"),
				ghttp.VerifyJSONRepresenting(map[string]string{
					"body": "**Merge request preview**\n\n## Preview\n\n\\/merge\n  /approve\n\n```diff\n/keep\n```\n\n````\n```\n/inside\n````\n\\/label ~x",
				}),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 12}),
			))
			updates(11, "counts\n\n"+deploymentMarker("42")+"\n\n"+marker)

			Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "counts", "42")).To(Equal("preview"))
			Expect(server.ReceivedRequests()).To(HaveLen(3))
		})

		It("keeps the plan after the merge when the preview runs again", func() {
			listing([]*clientgitlab.Discussion{individual("plan", 11, "counts\n\n"+deploymentMarker("42")+"\n\n"+marker)})

			Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "preview", "")).To(Equal("plan"))
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		It("archives nothing once the plan after the merge is rewritten by another pipeline", func() {
			listing([]*clientgitlab.Discussion{individual("plan", 11, "counts\n\n"+deploymentMarker("42")+"\n\n"+marker)})
			updates(11, "newer\n\n"+deploymentMarker("43")+"\n\n"+marker)

			Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "newer", "43")).To(Equal("plan"))
			Expect(server.ReceivedRequests()).To(HaveLen(2))
		})

		It("prefers the current marker over a legacy one listed before it", func() {
			listing(
				[]*clientgitlab.Discussion{individual("legacy", 10, "old\n\n"+mergeRequestReportMarker("plan"))},
				[]*clientgitlab.Discussion{individual("current", 11, "preview\n\n"+marker)},
			)
			updates(11, "plan\n\n"+previewMarker+"\n\n"+marker)

			Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "plan", "")).To(Equal("current"))
		})

		DescribeTable(
			"adopts the note of a legacy identifier",
			func(discussion *clientgitlab.Discussion) {
				listing([]*clientgitlab.Discussion{discussion})
				updates(discussion.Notes[0].ID, "plan\n\n"+previewMarker+"\n\n"+marker)

				Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "plan", "")).To(Equal(discussion.ID))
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

			Expect(NewPlanDiscussion(client, config).Upsert(context.Background(), "plan", "")).To(Equal("plan"))
			Expect(server.ReceivedRequests()).To(HaveLen(3))
		})

		It("fails when the created note does not show up in a discussion", func() {
			listing([]*clientgitlab.Discussion{})
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, notes),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 11}),
			))
			listing([]*clientgitlab.Discussion{})

			_, err := NewPlanDiscussion(client, config).Upsert(context.Background(), "plan", "")

			Expect(err).To(MatchError(ContainSubstring("plan note 11")))
		})

		It("posts nothing when the discussions can not be listed", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodGet, discussions),
				ghttp.RespondWith(http.StatusForbidden, `{"message":"403 Forbidden"}`),
			))

			_, err := NewPlanDiscussion(client, config).Upsert(context.Background(), "plan", "")

			Expect(err).To(MatchError(ContainSubstring("list GitLab merge request discussions")))
			Expect(server.ReceivedRequests()).To(HaveLen(1))
		})

		It("refuses a plan without an identifier to find it again by", func() {
			_, err := NewPlanDiscussion(client, MergeRequestReportConfig{ProjectId: "3", MergeRequestIid: 7}).Upsert(context.Background(), "plan", "")

			Expect(err).To(HaveOccurred())
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})
	})

	Describe("update deployment", func() {
		other := mergeRequestReportMarker("deploy:cache")

		It("rewrites the root with the deploy while it names the pipeline, keeping its marker", func() {
			listing([]*clientgitlab.Discussion{
				individual("human", 10, "counts\n\n"+deploymentMarker("42")+"\n\n"+other),
				individual("plan", 11, "counts\n\n"+deploymentMarker("42")+"\n\n"+other),
			})
			updates(11, "applied\n\n"+deploymentMarker("42")+"\n\n"+other)

			Expect(NewPlanDiscussion(client, config).UpdateDeployment(context.Background(), "plan", "42", "", "applied\n")).To(Succeed())
			Expect(server.ReceivedRequests()).To(HaveLen(2))
		})

		DescribeTable(
			"does not link a reply once the root changed",
			func(body string) {
				listing([]*clientgitlab.Discussion{individual("plan", 11, body)})

				Expect(NewPlanDiscussion(client, config).UpdateDeployment(context.Background(), "plan", "42", "counts", "linked")).To(Succeed())
				Expect(server.ReceivedRequests()).To(HaveLen(1))
			},
			Entry("another pipeline planned", "counts\n\n"+deploymentMarker("43")+"\n\n"+marker),
			Entry("the deploy finished", "applied\n\n"+deploymentMarker("42")+"\n\n"+marker),
			Entry("the identifier changed", "counts\n\n"+deploymentMarker("42")+"\n\n"+other),
		)

		DescribeTable(
			"leaves the root alone",
			func(body string) {
				listing([]*clientgitlab.Discussion{individual("plan", 11, body)})

				Expect(NewPlanDiscussion(client, config).UpdateDeployment(context.Background(), "plan", "42", "", "applied")).To(Succeed())
				Expect(server.ReceivedRequests()).To(HaveLen(1))
			},
			Entry("once a newer pipeline planned", "newer\n\n"+deploymentMarker("43")+"\n\n"+marker),
			Entry("for a preview", "preview\n\n"+previewMarker+"\n\n"+marker),
			Entry("when more than its marker follows the pipeline", "counts\n\n"+deploymentMarker("42")+"\n\n"+marker+"\n/merge"),
		)

		It("needs no identifier to rewrite the root and reply to it, which an apply does not have", func() {
			apply := MergeRequestReportConfig{ProjectId: "3", MergeRequestIid: 7}
			listing([]*clientgitlab.Discussion{individual("plan", 11, "counts\n\n"+deploymentMarker("42")+"\n\n"+marker)})
			updates(11, "applied\n\n"+deploymentMarker("42")+"\n\n"+marker)
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/plan/notes"),
				ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{ID: 12}),
			))

			Expect(NewPlanDiscussion(client, apply).UpdateDeployment(context.Background(), "plan", "42", "", "applied")).To(Succeed())
			Expect(NewPlanDiscussion(client, apply).Reply(context.Background(), "plan", "applied")).To(Equal(int64(12)))
			Expect(server.ReceivedRequests()).To(HaveLen(3))
		})

		It("asks nothing without a pipeline to match", func() {
			Expect(NewPlanDiscussion(client, config).UpdateDeployment(context.Background(), "plan", "", "", "applied")).To(Succeed())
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

			Expect(NewPlanDiscussion(client, config).Reply(context.Background(), "thread", "failed")).To(Equal(int64(2)))
			Expect(NewPlanDiscussion(client, config).Reply(context.Background(), "thread", "applied")).To(Equal(int64(2)))
			Expect(server.ReceivedRequests()).To(HaveLen(2))
		})

		It("fails when GitLab rejects the reply", func() {
			server.AppendHandlers(ghttp.CombineHandlers(
				ghttp.VerifyRequest(http.MethodPost, discussions+"/gone/notes"),
				ghttp.RespondWith(http.StatusNotFound, `{"message":"404 Not found"}`),
			))

			_, err := NewPlanDiscussion(client, config).Reply(context.Background(), "gone", "applied")
			Expect(err).To(MatchError(ContainSubstring("gone")))
		})

		It("rejects a reply without a note id", func() {
			server.AppendHandlers(ghttp.RespondWithJSONEncoded(http.StatusCreated, &clientgitlab.Note{}))

			_, err := NewPlanDiscussion(client, config).Reply(context.Background(), "thread", "plan")
			Expect(err).To(MatchError(ContainSubstring("no note id")))
		})

		It("refuses a reply without a discussion to post it in", func() {
			_, err := NewPlanDiscussion(client, config).Reply(context.Background(), "", "applied")
			Expect(err).To(HaveOccurred())
			Expect(server.ReceivedRequests()).To(BeEmpty())
		})
	})
})
