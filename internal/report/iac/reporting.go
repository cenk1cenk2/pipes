package iac

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	. "github.com/cenk1cenk2/plumber/v7"
)

// Reporting is the report of one run: its plan, and the places it is told.
type Reporting struct {
	*Source
	destinations []Destination
}

// NewReporting wires the destinations of a run onto its parsed flags, the ones of the job
// itself first, so a plan is on record there before anything remote can fail. It neither
// dials nor validates a transport, so a run that ends up reporting nothing needs none.
func NewReporting(src Source, destinations ...Destination) Reporting {
	return Reporting{
		Source: &src,
		destinations: append([]Destination{
			logDestination{src: &src},
			summaryDestination{src: &src},
			mergeRequestDestination{
				src:     &src,
				outputs: []mergeRequestOutput{gitLabOutput{src: &src}, slackOutput{src: &src}},
			},
		}, destinations...),
	}
}

func (r *Reporting) accepts(kind MessageKind) bool {
	return slices.ContainsFunc(r.destinations, func(destination Destination) bool { return destination.Accepts(kind) })
}

// send hands the message to one destination after the other. A plan stops at the first
// that fails, while the outcome of an apply is told to every one of them.
func (r *Reporting) send(ctx context.Context, t *Task, message Message) error {
	title, err := r.reportTitle(message)
	if err != nil {
		return err
	}
	message.Title = title

	var errs []error
	for _, destination := range r.destinations {
		if !destination.Accepts(message.Kind) {
			continue
		}

		if err := destination.Send(ctx, t, message); err != nil {
			if message.Kind != ApplyMessage {
				return err
			}

			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (r *Reporting) sendPlan(ctx context.Context, t *Task, kind MessageKind) error {
	report, err := r.Read(ctx, t)
	if err != nil {
		return err
	}

	parents := handoff{Discussions: map[int64]string{}}
	if err := r.send(ctx, t, Message{Kind: kind, Report: &report, parents: &parents}); err != nil {
		return err
	}

	// only a destination that is told of the apply has a reply to hand over.
	if kind == DeployPlanMessage && r.accepts(ApplyMessage) {
		// the plan is told by now, and failing it would have a retry tell Slack again.
		if err := r.writeHandoff(parents); err != nil {
			t.Log.Warn(fmt.Sprintf("The apply can not reply under this plan: %s", err))
		}
	}

	return nil
}

// Apply runs the apply of the plan the default branch saved, and then tells whether it
// went through and which resources it touched. A deploy is never failed by its report.
func (r *Reporting) Apply(ctx context.Context, t *Task, apply func(context.Context) error) error {
	if r.kind() != DeployPlanMessage || !r.accepts(ApplyMessage) {
		return apply(ctx)
	}

	message := Message{Kind: ApplyMessage}

	// read before the apply, since the stack state it changes is what the plan of a
	// Pulumi stack is compared against.
	if report, err := r.Read(ctx, t); err != nil {
		t.Log.Warn(fmt.Sprintf("Reporting the deploy without its summary, since the plan is not readable: %s", err))
	} else {
		message.Report = &report
	}

	parents, err := r.readHandoff()
	if errors.Is(err, fs.ErrNotExist) {
		t.Log.Debug("The plan left nothing to reply under.")
	} else if err != nil {
		t.Log.Warn(fmt.Sprintf("Can not reply under the plan: %s", err))
	}
	message.parents = &parents

	applied := apply(ctx)
	message.Failed = applied != nil
	message.Finished = time.Now()

	if err := r.send(ctx, t, message); err != nil {
		t.Log.Warn(fmt.Sprintf("Can not report the deploy: %s", err))
	}

	return applied
}
