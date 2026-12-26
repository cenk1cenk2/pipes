package terraform

import (
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

const (
	handoffSuffix = ".report.json"
	handoffMax    = 1 << 16
)

var (
	discussionId = regexp.MustCompile(`^[0-9a-f]{40}$`)
	slackThread  = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
)

type (
	// the run a handoff belongs to, so an apply never replies under the plan of another.
	handoffRun struct {
		Project  string `json:"project"`
		Pipeline string `json:"pipeline"`
		Commit   string `json:"commit"`
		Target   string `json:"target"`
	}

	handoffSlack struct {
		Channel string `json:"channel"`
		Thread  string `json:"thread"`
	}

	// what the plan of the default branch leaves next to its plan file, for the job that
	// applies it to reply under. It only ever names the parent of a reply: which merge
	// requests and which channel are told comes from GitLab and the flags of the apply.
	handoff struct {
		Run handoffRun `json:"run"`
		// the discussion of the plan by the iid of its merge request.
		Discussions map[int64]string `json:"discussions,omitempty"`
		Slack       handoffSlack     `json:"slack,omitzero"`
	}
)

func (h handoff) validate(run handoffRun) error {
	if run.Project == "" || run.Pipeline == "" || run.Commit == "" {
		return errors.New("the report handoff needs the project, the pipeline and the commit it belongs to")
	}

	if h.Run != run {
		return errors.New("the report handoff belongs to another run")
	}

	for mergeRequest, discussion := range h.Discussions {
		if mergeRequest <= 0 || !discussionId.MatchString(discussion) {
			return errors.New("the report handoff names an invalid discussion")
		}
	}

	if h.Slack != (handoffSlack{}) && (h.Slack.Channel == "" || !slackThread.MatchString(h.Slack.Thread)) {
		return errors.New("the report handoff names an invalid Slack thread")
	}

	return nil
}

func (s *Source) handoffRun() handoffRun {
	return handoffRun{
		Project:  s.MergeRequest.ProjectId,
		Pipeline: s.Metadata.PipelineId,
		Commit:   s.Metadata.CommitSha,
		Target:   s.Metadata.Target,
	}
}

func (s *Source) handoffPath() string {
	path := s.PlanOutput + handoffSuffix
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.Cwd, path)
	}

	return path
}

// writeHandoff replaces what an earlier attempt left, even when there is nothing to
// reply under anymore.
func (s *Source) writeHandoff(parents handoff) error {
	if s.PlanOutput == "" {
		return nil
	}

	path := s.handoffPath()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the earlier report handoff: %w", err)
	}

	if len(parents.Discussions) == 0 && parents.Slack == (handoffSlack{}) {
		return nil
	}

	parents.Run = s.handoffRun()
	if err := parents.validate(parents.Run); err != nil {
		return err
	}

	body, err := json.Marshal(parents)
	if err != nil {
		return fmt.Errorf("encode the report handoff: %w", err)
	}

	// O_EXCL refuses a symlink put in the place of the removed file instead of following it.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create the report handoff: %w", err)
	}

	_, err = file.Write(body)
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("write the report handoff: %w", err)
	}

	return nil
}

// readHandoff fails with fs.ErrNotExist for a plan that left none.
func (s *Source) readHandoff() (handoff, error) {
	if s.PlanOutput == "" {
		return handoff{}, fs.ErrNotExist
	}

	path := s.handoffPath()

	info, err := os.Lstat(path)
	if err != nil {
		return handoff{}, fmt.Errorf("read the report handoff: %w", err)
	}

	if !info.Mode().IsRegular() || info.Size() > handoffMax {
		return handoff{}, errors.New("the report handoff is not a small regular file")
	}

	body, err := os.ReadFile(path)
	if err != nil {
		return handoff{}, fmt.Errorf("read the report handoff: %w", err)
	}

	var parents handoff
	if err := json.Unmarshal(body, &parents); err != nil {
		return handoff{}, errors.New("the report handoff is not readable")
	}

	if err := parents.validate(s.handoffRun()); err != nil {
		return handoff{}, err
	}

	return parents, nil
}
