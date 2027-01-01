package sync

import (
	"context"
	"fmt"

	. "github.com/cenk1cenk2/plumber/v7"
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
)

// gitLabOutput leaves a note of its own on each merge request, next to the report of
// its branch.
type gitLabOutput struct{}

func (o gitLabOutput) Accepts() bool {
	return P.MergeRequestReport.Enabled && P.MergeRequestReport.ProjectId != ""
}

func (o gitLabOutput) Send(ctx context.Context, t *Task, mergeRequests []*clientgitlab.BasicMergeRequest) error {
	body, err := renderMerged()
	if err != nil {
		return err
	}

	// a merged sync merge request is what brought the output in, and is not told
	// about the sync it already is.
	for _, mergeRequest := range mergeRequests {
		if mergeRequest.SourceBranch == P.Branch {
			continue
		}

		config := P.MergeRequestReport
		config.MergeRequestIid = mergeRequest.IID
		config.Identifier = gitlab.ResolveReportIdentifier(config.Identifier, P.ReportMetadata.JobName, P.Target.Project, P.Target.Branch) + ":merged"

		notes, err := newNotes(config)
		if err != nil {
			return err
		}

		result, err := gitlab.NewReportNote(notes, config).Upsert(ctx, body)
		if err != nil {
			return err
		}

		t.Log.Info(fmt.Sprintf("Merged merge request note %s: %s!%d -> %d", result.Action(), config.ProjectId, mergeRequest.IID, result.NoteId))
	}

	return nil
}
