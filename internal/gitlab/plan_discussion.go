package gitlab

import (
	"context"
	"fmt"
	"slices"
	"strings"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

// Keeps the plan of a merge request in one plain note, rewritten in place from the
// preview before the merge to the plan after it, and returns the id of the discussion
// the note roots so every apply can reply to it.
//
// A plain note is never resolvable, so it can not hold up a merge behind a required
// resolution. The first reply turns it into a resolvable thread, but replies only come
// from an apply, after the merge.
func UpsertPlanDiscussion(
	ctx context.Context,
	client ReportAdapter,
	config MergeRequestReportConfig,
	body string,
) (string, error) {
	if config.Identifier == "" {
		return "", fmt.Errorf("merge request report identifier can not be empty")
	}

	marker := mergeRequestReportMarker(config.Identifier)
	if !strings.Contains(body, marker) {
		body = fmt.Sprintf("%s\n\n%s", strings.TrimRight(body, "\n"), marker)
	}

	markers := []string{marker}
	for _, legacy := range config.LegacyIdentifiers {
		if legacy == "" || legacy == config.Identifier {
			continue
		}

		markers = append(markers, mergeRequestReportMarker(legacy))
	}

	list := func() ([]*clientgitlab.Discussion, error) {
		listed := []*clientgitlab.Discussion{}
		page := int64(1)

		for {
			discussions, response, err := client.ListMergeRequestDiscussions(
				config.ProjectId,
				config.MergeRequestIid,
				&clientgitlab.ListMergeRequestDiscussionsOptions{
					ListOptions: clientgitlab.ListOptions{
						Page:    page,
						PerPage: 100,
					},
				},
				clientgitlab.WithContext(ctx),
			)
			if err != nil {
				return nil, fmt.Errorf("list GitLab merge request discussions: %w", err)
			}

			listed = append(listed, discussions...)

			if response == nil || response.NextPage == 0 {
				break
			}

			page = response.NextPage
		}

		return listed, nil
	}

	listed, err := list()
	if err != nil {
		return "", err
	}

	// only the root of a discussion is ever the report: a reply or a comment on the diff
	// quoting the marker belongs to someone else.
	roots := []*clientgitlab.Discussion{}
	for _, discussion := range listed {
		if discussion == nil || len(discussion.Notes) == 0 || discussion.Notes[0] == nil {
			continue
		}

		if root := discussion.Notes[0]; !root.System &&
			slices.Contains([]clientgitlab.NoteTypeValue{"", clientgitlab.GenericNote, clientgitlab.DiscussionNote}, root.Type) {
			roots = append(roots, discussion)
		}
	}

	// the current marker always wins, wherever it sits in the listing: falling back to a
	// legacy marker early would strand the note this job already owns.
	for _, candidate := range markers {
		index := slices.IndexFunc(roots, func(discussion *clientgitlab.Discussion) bool {
			return strings.Contains(discussion.Notes[0].Body, candidate)
		})
		if index < 0 {
			continue
		}

		if _, _, err := client.UpdateMergeRequestNote(
			config.ProjectId,
			config.MergeRequestIid,
			roots[index].Notes[0].ID,
			&clientgitlab.UpdateMergeRequestNoteOptions{
				Body: new(body),
			},
			clientgitlab.WithContext(ctx),
		); err != nil {
			return "", fmt.Errorf("update GitLab merge request plan note: %w", err)
		}

		return roots[index].ID, nil
	}

	created, _, err := client.CreateMergeRequestNote(
		config.ProjectId,
		config.MergeRequestIid,
		&clientgitlab.CreateMergeRequestNoteOptions{
			Body: new(body),
		},
		clientgitlab.WithContext(ctx),
	)
	if err != nil {
		return "", fmt.Errorf("create GitLab merge request plan note: %w", err)
	}

	// a created note does not carry the id of its discussion, so it is read back from the
	// listing.
	listed, err = list()
	if err != nil {
		return "", err
	}

	index := slices.IndexFunc(listed, func(discussion *clientgitlab.Discussion) bool {
		return discussion != nil && len(discussion.Notes) > 0 && discussion.Notes[0] != nil &&
			discussion.Notes[0].ID == created.ID
	})
	if index < 0 {
		return "", fmt.Errorf("find the GitLab merge request discussion of plan note %d", created.ID)
	}

	return listed[index].ID, nil
}

// Every attempt leaves a reply of its own, so a failed apply stays on record under the
// plan after the retry that fixed it. GitLab turns a plain note into a thread on its
// first reply and keeps the id of its discussion.
func ReplyDeployResult(
	ctx context.Context,
	client ReportAdapter,
	config MergeRequestReportConfig,
	discussionID string,
	body string,
) error {
	if discussionID == "" {
		return fmt.Errorf("merge request plan discussion id can not be empty")
	}

	if _, _, err := client.AddMergeRequestDiscussionNote(
		config.ProjectId,
		config.MergeRequestIid,
		discussionID,
		&clientgitlab.AddMergeRequestDiscussionNoteOptions{
			Body: new(body),
		},
		clientgitlab.WithContext(ctx),
	); err != nil {
		return fmt.Errorf("reply to GitLab merge request plan discussion %s: %w", discussionID, err)
	}

	return nil
}
