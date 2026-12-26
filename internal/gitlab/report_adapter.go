package gitlab

import (
	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

type CommitsAdapter interface {
	ListMergeRequestsByCommit(
		pid any,
		sha string,
		options ...clientgitlab.RequestOptionFunc,
	) ([]*clientgitlab.BasicMergeRequest, *clientgitlab.Response, error)
}

// Every call a report makes, over one client: its notes, the discussion a plan collects
// its apply results in, the merge requests its commit came from and the jobs
// and trigger jobs of a pipeline. Signatures mirror clientgitlab.DiscussionsService,
// clientgitlab.CommitsService and clientgitlab.JobsService exactly.
type ReportAdapter interface {
	NotesAdapter
	CommitsAdapter
	BridgesAdapter
	ListMergeRequestDiscussions(
		pid any,
		mergeRequest int64,
		opt *clientgitlab.ListMergeRequestDiscussionsOptions,
		options ...clientgitlab.RequestOptionFunc,
	) ([]*clientgitlab.Discussion, *clientgitlab.Response, error)
	AddMergeRequestDiscussionNote(
		pid any,
		mergeRequest int64,
		discussion string,
		opt *clientgitlab.AddMergeRequestDiscussionNoteOptions,
		options ...clientgitlab.RequestOptionFunc,
	) (*clientgitlab.Note, *clientgitlab.Response, error)
	ListPipelineJobs(
		pid any,
		pipelineID int64,
		opts *clientgitlab.ListJobsOptions,
		options ...clientgitlab.RequestOptionFunc,
	) ([]*clientgitlab.Job, *clientgitlab.Response, error)
}

func NewReportAdapter(config MergeRequestReportConfig) (ReportAdapter, error) {
	return newClient(config.Token, config.ApiUrl)
}
