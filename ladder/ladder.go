// Package ladder runs rungs strongest-first and takes the first result that clears a confidence threshold.
//
// A weaker rung is tried only when the stronger ones abstain or fall short. A strong rung that cannot be sure steps
// aside rather than guessing. Demoting per region (a clean front by the strong rung, an ambiguous tail by a weaker
// one) is calling Climb per region.
package ladder

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrNoRungAccepted: every rung abstained or fell short of the threshold. Check it with errors.Is; the
// *NoRungAcceptedError that wraps it carries the best result seen and each rung's outcome.
var ErrNoRungAccepted = errors.New("popcorn: no rung accepted")

// ErrConfidenceRange: a rung reported a confidence outside 0 to 1, or not a number.
var ErrConfidenceRange = errors.New("popcorn: confidence outside 0 to 1")

// RungResult is what a rung produced: a value, how confident it is (0 to 1), and the name of the rung that found it.
type RungResult[Out any] struct {
	Value      Out
	Confidence float64
	Rung       string
}

// Rung is one rung of a Ladder.
type Rung[In, Out any] interface {
	// Name names the rung, in results and errors.
	Name() string

	// Attempt answers ok false to abstain, so the ladder tries the next rung. An error stops the climb.
	Attempt(ctx context.Context, in In) (result RungResult[Out], ok bool, err error)
}

// RungFunc makes a Rung of a name and a function.
func RungFunc[In, Out any](name string, attempt func(ctx context.Context, in In) (RungResult[Out], bool, error)) Rung[In, Out] {
	return funcRung[In, Out]{name: name, attempt: attempt}
}

type funcRung[In, Out any] struct {
	name    string
	attempt func(context.Context, In) (RungResult[Out], bool, error)
}

func (f funcRung[In, Out]) Name() string { return f.name }

func (f funcRung[In, Out]) Attempt(ctx context.Context, in In) (RungResult[Out], bool, error) {
	return f.attempt(ctx, in)
}

// Outcome is what one rung did during a climb that no rung won.
type Outcome struct {
	Rung string
	// Abstained is true when the rung answered not ok; Confidence is then 0.
	Abstained  bool
	Confidence float64
}

// NoRungAcceptedError says no rung accepted. Best is the highest-confidence result seen, the earliest on a tie, or
// nil when every rung abstained. Outcomes has one entry per rung, in order. It wraps ErrNoRungAccepted.
type NoRungAcceptedError[Out any] struct {
	AcceptAbove float64
	Best        *RungResult[Out]
	Outcomes    []Outcome
}

func (e *NoRungAcceptedError[Out]) Error() string {
	parts := make([]string, len(e.Outcomes))
	for i, o := range e.Outcomes {
		if o.Abstained {
			parts[i] = o.Rung + " abstained"
		} else {
			parts[i] = fmt.Sprintf("%s %.3g", o.Rung, o.Confidence)
		}
	}

	return fmt.Sprintf("popcorn: no rung reached confidence %.3g (%s)", e.AcceptAbove, strings.Join(parts, ", "))
}

func (e *NoRungAcceptedError[Out]) Unwrap() error { return ErrNoRungAccepted }

// RungError is a rung's error, which stopped the climb, wrapped with the rung's name.
type RungError struct {
	Rung string
	Err  error
}

func (e *RungError) Error() string { return fmt.Sprintf("popcorn: rung %q: %v", e.Rung, e.Err) }

func (e *RungError) Unwrap() error { return e.Err }

// Ladder is rungs in order, strongest first. A Ladder is immutable and safe for concurrent use when its rungs are.
type Ladder[In, Out any] struct {
	rungs []Rung[In, Out]
}

// New returns a ladder of rungs, tried in the order given.
func New[In, Out any](rungs ...Rung[In, Out]) *Ladder[In, Out] {
	return &Ladder[In, Out]{rungs: append([]Rung[In, Out](nil), rungs...)}
}

// Rungs returns the rung names, strongest first.
func (l *Ladder[In, Out]) Rungs() []string {
	names := make([]string, len(l.rungs))
	for i, r := range l.rungs {
		names[i] = r.Name()
	}

	return names
}

// Climb tries each rung in order and returns the first result whose confidence is at or above acceptAbove. A result
// that leaves Rung empty is given the rung's name.
//
// When every rung abstains or falls short it returns a *NoRungAcceptedError. A rung's error, or a confidence outside
// 0 to 1, stops the climb and is returned as a *RungError. A cancelled ctx stops the climb before the next rung and
// returns an error wrapping ctx.Err(); a rung already running is the rung's to stop.
func (l *Ladder[In, Out]) Climb(ctx context.Context, in In, acceptAbove float64) (RungResult[Out], error) {
	var zero RungResult[Out]

	var best *RungResult[Out]

	outcomes := make([]Outcome, 0, len(l.rungs))

	for _, r := range l.rungs {
		name := r.Name()

		if err := ctx.Err(); err != nil {
			return zero, fmt.Errorf("popcorn: ladder stopped before rung %q: %w", name, err)
		}

		result, ok, err := r.Attempt(ctx, in)
		if err != nil {
			return zero, &RungError{Rung: name, Err: err}
		}

		if !ok {
			outcomes = append(outcomes, Outcome{Rung: name, Abstained: true})

			continue
		}

		if math.IsNaN(result.Confidence) || result.Confidence < 0 || result.Confidence > 1 {
			return zero, &RungError{Rung: name, Err: fmt.Errorf("%w: %v", ErrConfidenceRange, result.Confidence)}
		}

		if result.Rung == "" {
			result.Rung = name
		}

		if result.Confidence >= acceptAbove {
			return result, nil
		}

		outcomes = append(outcomes, Outcome{Rung: name, Confidence: result.Confidence})

		if best == nil || result.Confidence > best.Confidence {
			kept := result
			best = &kept
		}
	}

	return zero, &NoRungAcceptedError[Out]{AcceptAbove: acceptAbove, Best: best, Outcomes: outcomes}
}
