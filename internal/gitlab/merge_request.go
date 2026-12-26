package gitlab

import (
	"context"
	"fmt"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

type MergeRequestConfig struct {
	Token        string `validate:"required"`
	ApiUrl       string `validate:"required"`
	ProjectId    string `validate:"required"`
	SourceBranch string `validate:"required"`
	TargetBranch string `validate:"required"`
	Title        string `validate:"required"`
	Assignees    []string
	Reviewers    []string
}

type MergeRequestResult struct {
	MergeRequestIid int64
	WebUrl          string
	Created         bool
}

// Reads as the past tense of what happened to the merge request, for the job log.
func (r MergeRequestResult) Action() string {
	if r.Created {
		return "created"
	}

	return "updated"
}

// MergeRequestPublisher keeps the one merge request open from the source onto the target
// branch of its configuration.
type MergeRequestPublisher struct {
	client MergeRequestsAdapter
	config MergeRequestConfig
}

func NewMergeRequestPublisher(client MergeRequestsAdapter, config MergeRequestConfig) MergeRequestPublisher {
	return MergeRequestPublisher{client: client, config: config}
}

// Upsert updates the open merge request, or creates it when there is none.
//
// GitLab allows a single open merge request per source and target branch pair, so
// the pair alone identifies the merge request to update. A merged or closed one is
// never listed and gets a fresh merge request instead of an update. An update
// replaces the title and the description, so both always describe the latest run.
//
// Configured assignees and reviewers replace whatever the merge request has on every
// run, while an empty list leaves them as they are.
func (p MergeRequestPublisher) Upsert(ctx context.Context, description string) (*MergeRequestResult, error) {
	assignees, err := resolveUsers(ctx, p.client, p.config.Assignees)
	if err != nil {
		return nil, err
	}

	reviewers, err := resolveUsers(ctx, p.client, p.config.Reviewers)
	if err != nil {
		return nil, err
	}

	existing, _, err := p.client.ListProjectMergeRequests(
		p.config.ProjectId,
		&clientgitlab.ListProjectMergeRequestsOptions{
			State:        new("opened"),
			SourceBranch: new(p.config.SourceBranch),
			TargetBranch: new(p.config.TargetBranch),
		},
		clientgitlab.WithContext(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("list GitLab merge requests: %w", err)
	}

	if len(existing) > 0 {
		updated, _, err := p.client.UpdateMergeRequest(
			p.config.ProjectId,
			existing[0].IID,
			&clientgitlab.UpdateMergeRequestOptions{
				Title:       new(p.config.Title),
				Description: new(description),
				AssigneeIDs: assignees,
				ReviewerIDs: reviewers,
			},
			clientgitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, fmt.Errorf("update GitLab merge request: %w", err)
		}

		return &MergeRequestResult{
			MergeRequestIid: updated.IID,
			WebUrl:          updated.WebURL,
		}, nil
	}

	created, _, err := p.client.CreateMergeRequest(
		p.config.ProjectId,
		&clientgitlab.CreateMergeRequestOptions{
			Title:        new(p.config.Title),
			Description:  new(description),
			SourceBranch: new(p.config.SourceBranch),
			TargetBranch: new(p.config.TargetBranch),
			AssigneeIDs:  assignees,
			ReviewerIDs:  reviewers,
		},
		clientgitlab.WithContext(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("create GitLab merge request: %w", err)
	}

	return &MergeRequestResult{
		MergeRequestIid: created.IID,
		WebUrl:          created.WebURL,
		Created:         true,
	}, nil
}

// Close leaves the comment on every merge request open from the source onto the target
// branch and closes it, and returns the ones it closed.
func (p MergeRequestPublisher) Close(ctx context.Context, comment string) ([]int64, error) {
	existing, _, err := p.client.ListProjectMergeRequests(
		p.config.ProjectId,
		&clientgitlab.ListProjectMergeRequestsOptions{
			State:        new("opened"),
			SourceBranch: new(p.config.SourceBranch),
			TargetBranch: new(p.config.TargetBranch),
		},
		clientgitlab.WithContext(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("list GitLab merge requests: %w", err)
	}

	closed := []int64{}
	for _, mergeRequest := range existing {
		if _, _, err := p.client.CreateMergeRequestNote(
			p.config.ProjectId,
			mergeRequest.IID,
			&clientgitlab.CreateMergeRequestNoteOptions{Body: new(comment)},
			clientgitlab.WithContext(ctx),
		); err != nil {
			return nil, fmt.Errorf("comment on GitLab merge request %d: %w", mergeRequest.IID, err)
		}

		if _, _, err := p.client.UpdateMergeRequest(
			p.config.ProjectId,
			mergeRequest.IID,
			&clientgitlab.UpdateMergeRequestOptions{StateEvent: new("close")},
			clientgitlab.WithContext(ctx),
		); err != nil {
			return nil, fmt.Errorf("close GitLab merge request %d: %w", mergeRequest.IID, err)
		}

		closed = append(closed, mergeRequest.IID)
	}

	return closed, nil
}

// The merge requests that brought the commit into the target branch, which a pipeline
// of that branch reports back to once it acted on what they merged.
func MergedMergeRequests(
	ctx context.Context,
	commits CommitsAdapter,
	project string,
	sha string,
	target string,
) ([]*clientgitlab.BasicMergeRequest, error) {
	listed, _, err := commits.ListMergeRequestsByCommit(project, sha, clientgitlab.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("list GitLab merge requests of the commit %s: %w", sha, err)
	}

	merged := []*clientgitlab.BasicMergeRequest{}
	for _, mergeRequest := range listed {
		if mergeRequest.State == "merged" && mergeRequest.TargetBranch == target {
			merged = append(merged, mergeRequest)
		}
	}

	return merged, nil
}

// GitLab matches the username exactly, so anything but a hit is a username that does
// not exist and fails the upsert instead of opening the merge request without it.
func resolveUsers(
	ctx context.Context,
	users MergeRequestsAdapter,
	usernames []string,
) (*[]int64, error) {
	if len(usernames) == 0 {
		return nil, nil
	}

	ids := []int64{}
	for _, username := range usernames {
		found, _, err := users.ListUsers(
			&clientgitlab.ListUsersOptions{Username: new(username)},
			clientgitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, fmt.Errorf("resolve GitLab user %s: %w", username, err)
		}

		if len(found) == 0 {
			return nil, fmt.Errorf("resolve GitLab user %s: no user with this username", username)
		}

		ids = append(ids, found[0].ID)
	}

	return &ids, nil
}
