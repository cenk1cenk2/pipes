package gitlab

import (
	"fmt"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

// Every call the package makes, which its constructors narrow to the adapter they return.
type client interface {
	MergeRequestsAdapter
	ReportAdapter
}

type services struct {
	clientgitlab.MergeRequestsServiceInterface
	clientgitlab.NotesServiceInterface
	clientgitlab.DiscussionsServiceInterface
	clientgitlab.UsersServiceInterface
	clientgitlab.CommitsServiceInterface
	clientgitlab.JobsServiceInterface
}

func newClient(token string, apiUrl string) (client, error) {
	api, err := clientgitlab.NewClient(token, clientgitlab.WithBaseURL(apiUrl))
	if err != nil {
		return nil, fmt.Errorf("create GitLab client: %w", err)
	}

	return services{
		MergeRequestsServiceInterface: api.MergeRequests,
		NotesServiceInterface:         api.Notes,
		DiscussionsServiceInterface:   api.Discussions,
		UsersServiceInterface:         api.Users,
		CommitsServiceInterface:       api.Commits,
		JobsServiceInterface:          api.Jobs,
	}, nil
}
