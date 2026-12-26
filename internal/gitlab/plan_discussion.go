package gitlab

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

func PlanReply(title string, branch string, body string) string {
	heading := "**" + title + "**"
	if branch != "" {
		heading += " · <code>" + html.EscapeString(branch) + "</code>"
	}

	return heading + "\n\n" + body
}

// PlanDiscussion is the discussion a plan keeps on the one merge request of its
// configuration. Only Upsert needs the identifier, since the apply that replies goes by
// another one than the plan, or by none.
type PlanDiscussion struct {
	client ReportAdapter
	config MergeRequestReportConfig
}

func NewPlanDiscussion(client ReportAdapter, config MergeRequestReportConfig) PlanDiscussion {
	return PlanDiscussion{client: client, config: config}
}

// Upsert keeps the plan of a merge request in one plain note and returns the id of the
// discussion the note roots. The preview of the merge request stays a plain note, since
// a reply turns it into a resolvable thread that a required resolution would hold the
// merge behind. Only the plan after the merge, which names its pipeline, starts the
// thread: the preview it replaces is archived in a reply before it is overwritten.
func (d PlanDiscussion) Upsert(ctx context.Context, body string, deployPipeline string) (string, error) {
	if d.config.Identifier == "" {
		return "", fmt.Errorf("merge request report identifier can not be empty")
	}

	markers := d.config.markers()
	phase := previewMarker
	if deployPipeline != "" {
		phase = deploymentMarker(deployPipeline)
	}
	body = fmt.Sprintf("%s\n\n%s\n\n%s", strings.TrimRight(body, "\n"), phase, markers[0])

	listed, err := d.list(ctx)
	if err != nil {
		return "", err
	}

	// only the root of a discussion is ever the report: a reply or a comment on the diff
	// quoting the marker belongs to someone else.
	roots := slices.DeleteFunc(slices.Clone(listed), func(discussion *clientgitlab.Discussion) bool {
		return planRoot(discussion) == nil
	})

	// the current marker always wins, wherever it sits in the listing: falling back to a
	// legacy marker early would strand the note this job already owns.
	for _, candidate := range markers {
		index := slices.IndexFunc(roots, func(discussion *clientgitlab.Discussion) bool {
			return strings.HasSuffix(strings.TrimSpace(discussion.Notes[0].Body), candidate)
		})
		if index < 0 {
			continue
		}

		discussion, root := roots[index].ID, roots[index].Notes[0]
		// a preview that runs again after the merge must not take the place of the plan.
		if deployPipeline == "" && strings.Contains(root.Body, deployPrefix) {
			return discussion, nil
		}

		// archived first, since a failed reply after the update would lose the preview,
		// while a retry after a failed update only archives it again.
		if preview, ok := strings.CutSuffix(strings.TrimSpace(root.Body), previewMarker+"\n\n"+candidate); ok && deployPipeline != "" {
			archive := PlanReply("Merge request preview", d.config.SourceBranch, escapeQuickActions(strings.TrimSpace(preview)))
			if _, err := d.Reply(ctx, discussion, archive); err != nil {
				return "", err
			}
		}

		return discussion, d.updateRoot(ctx, root.ID, body)
	}

	created, _, err := d.client.CreateMergeRequestNote(
		d.config.ProjectId,
		d.config.MergeRequestIid,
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
	listed, err = d.list(ctx)
	if err != nil {
		return "", err
	}

	index := slices.IndexFunc(listed, func(discussion *clientgitlab.Discussion) bool {
		root := planRoot(discussion)

		return root != nil && root.ID == created.ID
	})
	if index < 0 {
		return "", fmt.Errorf("find the GitLab merge request discussion of plan note %d", created.ID)
	}

	return listed[index].ID, nil
}

// UpdateDeployment rewrites the root only while it names the pipeline of the deploy.
// When linking the plan reply, the expected summary must still be there too: even an
// apply of the same pipeline can have replaced it in the meantime.
func (d PlanDiscussion) UpdateDeployment(ctx context.Context, discussionID string, pipeline string, expected string, body string) error {
	if discussionID == "" || pipeline == "" {
		return nil
	}

	listed, err := d.list(ctx)
	if err != nil {
		return err
	}

	index := slices.IndexFunc(listed, func(discussion *clientgitlab.Discussion) bool {
		return planRoot(discussion) != nil && discussion.ID == discussionID
	})
	if index < 0 {
		return nil
	}

	// the job that deploys goes by another identifier than the one that planned, so the
	// marker is taken from the root, but only when it is the one line that follows the
	// pipeline: anything more is not what the plan left and is never written again.
	root := listed[index].Notes[0]
	phase := deploymentMarker(pipeline)
	current, marker, found := strings.Cut(strings.TrimSpace(root.Body), "\n\n"+phase+"\n\n")
	if !found || !reportMarker.MatchString(marker) {
		return nil
	}
	if expected != "" && (current != strings.TrimSpace(expected) || marker != mergeRequestReportMarker(d.config.Identifier)) {
		return nil
	}

	return d.updateRoot(ctx, root.ID, strings.TrimSpace(body)+"\n\n"+phase+"\n\n"+marker)
}

const (
	previewMarker = "<!-- gitlab-pipes:preview -->"
	deployPrefix  = "<!-- gitlab-pipes:deployment:"
)

var reportMarker = regexp.MustCompile(`^<!-- gitlab-pipes:mr-report:[^\n]*? -->$`)

// the pipeline is hex encoded, so whatever it holds can not close the comment.
func deploymentMarker(pipeline string) string {
	return fmt.Sprintf("%s%x -->", deployPrefix, pipeline)
}

// planRoot is the first note of a discussion that can be a report, or nil.
func planRoot(discussion *clientgitlab.Discussion) *clientgitlab.Note {
	if discussion == nil || len(discussion.Notes) == 0 || discussion.Notes[0] == nil {
		return nil
	}

	root := discussion.Notes[0]
	if root.System || !slices.Contains([]clientgitlab.NoteTypeValue{"", clientgitlab.GenericNote, clientgitlab.DiscussionNote}, root.Type) {
		return nil
	}

	return root
}

func (d PlanDiscussion) list(ctx context.Context) ([]*clientgitlab.Discussion, error) {
	listed := []*clientgitlab.Discussion{}
	page := int64(1)

	for {
		discussions, response, err := d.client.ListMergeRequestDiscussions(
			d.config.ProjectId,
			d.config.MergeRequestIid,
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

func (d PlanDiscussion) updateRoot(ctx context.Context, id int64, body string) error {
	if _, _, err := d.client.UpdateMergeRequestNote(
		d.config.ProjectId,
		d.config.MergeRequestIid,
		id,
		&clientgitlab.UpdateMergeRequestNoteOptions{
			Body: new(body),
		},
		clientgitlab.WithContext(ctx),
	); err != nil {
		return fmt.Errorf("update GitLab merge request plan note: %w", err)
	}

	return nil
}

// escapeQuickActions escapes the slash of every line outside a fenced code block that
// GitLab could read as a quick action, so text posted again never runs one with the
// permissions of the reporter. A backslash before a slash renders as the slash alone.
func escapeQuickActions(body string) string {
	lines := strings.Split(body, "\n")
	fence := ""
	for index, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)

		if fence != "" {
			if indent < 4 && strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]+" \t") == "" {
				fence = ""
			}

			continue
		}

		if marker := openingFence(trimmed); indent < 4 && marker != "" {
			fence = marker

			continue
		}

		// GitLab only reads a slash that starts the line.
		if strings.HasPrefix(line, "/") {
			lines[index] = "\\" + line
		}
	}

	return strings.Join(lines, "\n")
}

// openingFence is the run of backticks or tildes that opens a fenced code block.
func openingFence(line string) string {
	for _, char := range []string{"`", "~"} {
		run := line[:len(line)-len(strings.TrimLeft(line, char))]
		if len(run) >= 3 && (char == "~" || !strings.Contains(line[len(run):], "`")) {
			return run
		}
	}

	return ""
}

// Reply adds the body to the discussion and returns the id of its note.
func (d PlanDiscussion) Reply(ctx context.Context, discussionID string, body string) (int64, error) {
	if discussionID == "" {
		return 0, fmt.Errorf("merge request plan discussion id can not be empty")
	}

	note, _, err := d.client.AddMergeRequestDiscussionNote(
		d.config.ProjectId,
		d.config.MergeRequestIid,
		discussionID,
		&clientgitlab.AddMergeRequestDiscussionNoteOptions{
			Body: new(body),
		},
		clientgitlab.WithContext(ctx),
	)
	if err != nil {
		return 0, fmt.Errorf("reply to GitLab merge request plan discussion %s: %w", discussionID, err)
	}
	if note == nil || note.ID <= 0 {
		return 0, fmt.Errorf("GitLab returned no note id for the reply to plan discussion %s", discussionID)
	}

	return note.ID, nil
}
