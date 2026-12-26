package gitlab

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	clientgitlab "gitlab.com/gitlab-org/api/client-go/v3"
)

// PipelineJob returns nil without an error for a missing job so the report can link the pipeline instead.
func PipelineJob(ctx context.Context, client ReportAdapter, project string, pipelineID string, name string) (*clientgitlab.Job, error) {
	pipeline, err := strconv.ParseInt(pipelineID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("Can not parse the pipeline id: %s -> %w", pipelineID, err)
	}

	for page := int64(1); page != 0; {
		jobs, response, err := client.ListPipelineJobs(
			project,
			pipeline,
			&clientgitlab.ListJobsOptions{ListOptions: clientgitlab.ListOptions{Page: page, PerPage: 100}},
			clientgitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, fmt.Errorf("list GitLab jobs of the pipeline %d: %w", pipeline, err)
		}

		if i := slices.IndexFunc(jobs, func(job *clientgitlab.Job) bool { return job.Name == name }); i >= 0 {
			return jobs[i], nil
		}
		if response == nil {
			break
		}
		page = response.NextPage
	}

	return nil, nil
}
