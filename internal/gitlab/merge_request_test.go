package gitlab

import (
	"context"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/stretchr/testify/mock"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	mockgitlab "gitlab.kilic.dev/devops/pipes/internal/test/mocks/gitlab"
)

var _ = Describe("Merge request upsert", func() {
	config := MergeRequestConfig{
		ProjectId:    "3",
		SourceBranch: "sync/source-generate",
		TargetBranch: "next",
		Title:        "chore: sync generated sources",
	}

	var (
		mergeRequests *mockgitlab.MockMergeRequestsAdapter
		open          []*clientgitlab.BasicMergeRequest
		listed        []*clientgitlab.ListProjectMergeRequestsOptions
		created       []*clientgitlab.CreateMergeRequestOptions
		updated       map[int64]*clientgitlab.UpdateMergeRequestOptions
	)

	BeforeEach(func() {
		mergeRequests = mockgitlab.NewMockMergeRequestsAdapter(GinkgoT())
		open = nil
		listed = nil
		created = nil
		updated = map[int64]*clientgitlab.UpdateMergeRequestOptions{}
	})

	mergeRequest := func(iid int64, state string) *clientgitlab.BasicMergeRequest {
		return &clientgitlab.BasicMergeRequest{IID: iid, State: state}
	}

	// answers the listing the way the API filters it, so only merge requests in the
	// requested state ever reach the upsert.
	listing := func() {
		mergeRequests.EXPECT().
			ListProjectMergeRequests(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				opt *clientgitlab.ListProjectMergeRequestsOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
				listed = append(listed, opt)

				filtered := []*clientgitlab.BasicMergeRequest{}
				for _, mergeRequest := range open {
					if opt.State == nil || mergeRequest.State == *opt.State {
						filtered = append(filtered, mergeRequest)
					}
				}

				return filtered, &clientgitlab.Response{}, nil
			})
	}

	listingFails := func(err error) {
		mergeRequests.EXPECT().
			ListProjectMergeRequests(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				opt *clientgitlab.ListProjectMergeRequestsOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error) {
				listed = append(listed, opt)

				return nil, nil, err
			})
	}

	creating := func() {
		mergeRequests.EXPECT().
			CreateMergeRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				opt *clientgitlab.CreateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				created = append(created, opt)

				return &clientgitlab.MergeRequest{
					BasicMergeRequest: clientgitlab.BasicMergeRequest{IID: 99, WebURL: "https://gitlab.test/-/merge_requests/99"},
				}, nil, nil
			})
	}

	creatingFails := func(err error) {
		mergeRequests.EXPECT().
			CreateMergeRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				opt *clientgitlab.CreateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				created = append(created, opt)

				return nil, nil, err
			})
	}

	updating := func() {
		mergeRequests.EXPECT().
			UpdateMergeRequest(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				mergeRequest int64,
				opt *clientgitlab.UpdateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				updated[mergeRequest] = opt

				return &clientgitlab.MergeRequest{
					BasicMergeRequest: clientgitlab.BasicMergeRequest{IID: mergeRequest},
				}, nil, nil
			})
	}

	updatingFails := func(err error) {
		mergeRequests.EXPECT().
			UpdateMergeRequest(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ any,
				mergeRequest int64,
				opt *clientgitlab.UpdateMergeRequestOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) (*clientgitlab.MergeRequest, *clientgitlab.Response, error) {
				updated[mergeRequest] = opt

				return nil, nil, err
			})
	}

	// answers the username filter the way the API does, with an empty list for a
	// username nobody has.
	resolving := func(users map[string]int64) {
		mergeRequests.EXPECT().
			ListUsers(mock.Anything, mock.Anything).
			RunAndReturn(func(
				opt *clientgitlab.ListUsersOptions,
				_ ...clientgitlab.RequestOptionFunc,
			) ([]*clientgitlab.User, *clientgitlab.Response, error) {
				id, ok := users[*opt.Username]
				if !ok {
					return []*clientgitlab.User{}, &clientgitlab.Response{}, nil
				}

				return []*clientgitlab.User{{ID: id, Username: *opt.Username}}, &clientgitlab.Response{}, nil
			})
	}

	resolvingFails := func(err error) {
		mergeRequests.EXPECT().
			ListUsers(mock.Anything, mock.Anything).
			Return(nil, nil, err)
	}

	upsert := func() (*MergeRequestResult, error) {
		return NewMergeRequestPublisher(mergeRequests, config).Upsert(context.Background(), "sync body")
	}

	It("lists the open merge requests of the branch pair", func() {
		listing()
		creating()

		_, err := upsert()
		Expect(err).NotTo(HaveOccurred())
		Expect(listed).To(HaveLen(1))
		Expect(*listed[0].State).To(Equal("opened"))
		Expect(*listed[0].SourceBranch).To(Equal(config.SourceBranch))
		Expect(*listed[0].TargetBranch).To(Equal(config.TargetBranch))
	})

	It("creates a merge request for the branch pair when none exists", func() {
		listing()
		creating()

		result, err := upsert()
		Expect(err).NotTo(HaveOccurred())
		Expect(result.MergeRequestIid).To(Equal(int64(99)))
		Expect(result.WebUrl).To(Equal("https://gitlab.test/-/merge_requests/99"))
		Expect(result.Created).To(BeTrue())
		Expect(result.Action()).To(Equal("created"))
		Expect(created).To(HaveLen(1))
		Expect(*created[0].Title).To(Equal(config.Title))
		Expect(*created[0].Description).To(Equal("sync body"))
		Expect(*created[0].SourceBranch).To(Equal(config.SourceBranch))
		Expect(*created[0].TargetBranch).To(Equal(config.TargetBranch))
		Expect(updated).To(BeEmpty())
	})

	It("updates the title and the description of the open merge request", func() {
		open = []*clientgitlab.BasicMergeRequest{mergeRequest(7, "opened")}
		listing()
		updating()

		result, err := upsert()
		Expect(err).NotTo(HaveOccurred())
		Expect(result.MergeRequestIid).To(Equal(int64(7)))
		Expect(result.Created).To(BeFalse())
		Expect(result.Action()).To(Equal("updated"))
		Expect(updated).To(HaveKey(int64(7)))
		Expect(*updated[7].Title).To(Equal(config.Title))
		Expect(*updated[7].Description).To(Equal("sync body"))
		Expect(created).To(BeEmpty())
	})

	DescribeTable(
		"recreates instead of updating",
		func(state string) {
			open = []*clientgitlab.BasicMergeRequest{mergeRequest(7, state)}
			listing()
			creating()

			result, err := upsert()
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Created).To(BeTrue())
			Expect(updated).To(BeEmpty())
		},
		Entry("a merged prior merge request", "merged"),
		Entry("a closed prior merge request", "closed"),
	)

	It("surfaces a listing failure", func() {
		listingFails(fmt.Errorf("boom"))

		_, err := upsert()
		Expect(err).To(MatchError(ContainSubstring("list GitLab merge requests")))
		Expect(created).To(BeEmpty())
	})

	It("surfaces a create failure", func() {
		listing()
		creatingFails(fmt.Errorf("boom"))

		_, err := upsert()
		Expect(err).To(MatchError(ContainSubstring("create GitLab merge request")))
	})

	It("surfaces an update failure", func() {
		open = []*clientgitlab.BasicMergeRequest{mergeRequest(7, "opened")}
		listing()
		updatingFails(fmt.Errorf("boom"))

		_, err := upsert()
		Expect(err).To(MatchError(ContainSubstring("update GitLab merge request")))
	})

	Describe("assignees and reviewers", func() {
		var users map[string]int64

		BeforeEach(func() {
			users = map[string]int64{"alice": 11, "bob": 12, "carol": 13}
		})

		configured := func() (*MergeRequestResult, error) {
			config := config
			config.Assignees = []string{"alice", "bob"}
			config.Reviewers = []string{"carol"}

			return NewMergeRequestPublisher(mergeRequests, config).Upsert(context.Background(), "sync body")
		}

		It("creates the merge request with the resolved users", func() {
			resolving(users)
			listing()
			creating()

			_, err := configured()
			Expect(err).NotTo(HaveOccurred())
			Expect(created).To(HaveLen(1))
			Expect(*created[0].AssigneeIDs).To(Equal([]int64{11, 12}))
			Expect(*created[0].ReviewerIDs).To(Equal([]int64{13}))
		})

		It("replaces the users of the open merge request", func() {
			open = []*clientgitlab.BasicMergeRequest{mergeRequest(7, "opened")}
			resolving(users)
			listing()
			updating()

			_, err := configured()
			Expect(err).NotTo(HaveOccurred())
			Expect(*updated[7].AssigneeIDs).To(Equal([]int64{11, 12}))
			Expect(*updated[7].ReviewerIDs).To(Equal([]int64{13}))
		})

		It("leaves the users alone when none are configured", func() {
			listing()
			creating()
			updating()

			_, err := upsert()
			Expect(err).NotTo(HaveOccurred())
			Expect(created[0].AssigneeIDs).To(BeNil())
			Expect(created[0].ReviewerIDs).To(BeNil())

			open = []*clientgitlab.BasicMergeRequest{mergeRequest(7, "opened")}

			_, err = upsert()
			Expect(err).NotTo(HaveOccurred())
			Expect(updated[7].AssigneeIDs).To(BeNil())
			Expect(updated[7].ReviewerIDs).To(BeNil())
		})

		It("refuses a username nobody has, naming it", func() {
			delete(users, "carol")
			resolving(users)

			_, err := configured()
			Expect(err).To(MatchError(ContainSubstring("resolve GitLab user carol")))
			Expect(listed).To(BeEmpty())
			Expect(created).To(BeEmpty())
		})

		It("surfaces a lookup failure", func() {
			resolvingFails(fmt.Errorf("boom"))

			_, err := configured()
			Expect(err).To(MatchError(ContainSubstring("resolve GitLab user alice: boom")))
			Expect(created).To(BeEmpty())
		})
	})
})
