package ladder

import (
	"context"
	"errors"
	"slices"
	"testing"
)

var bg = context.Background()

// sure answers with a fixed confidence, counting its attempts.
func sure(name string, confidence float64, calls *int) Rung[string, string] {
	return RungFunc(name, func(_ context.Context, in string) (RungResult[string], bool, error) {
		*calls++

		return RungResult[string]{Value: name + ":" + in, Confidence: confidence}, true, nil
	})
}

func abstain(name string, calls *int) Rung[string, string] {
	return RungFunc(name, func(context.Context, string) (RungResult[string], bool, error) {
		*calls++

		return RungResult[string]{}, false, nil
	})
}

func TestFirstAcceptingRungWins(t *testing.T) {
	var a, b, c int

	l := New(abstain("exact", &a), sure("strong", 0.9, &b), sure("weak", 1, &c))

	got, err := l.Climb(bg, "x", 0.8)
	if err != nil {
		t.Fatal(err)
	}

	if got.Value != "strong:x" || got.Rung != "strong" || got.Confidence != 0.9 {
		t.Fatalf("Climb = %+v; want the strong rung's result", got)
	}

	if a != 1 || b != 1 || c != 0 {
		t.Fatalf("attempts = %d %d %d; a later rung ran after one accepted", a, b, c)
	}

	if !slices.Equal(l.Rungs(), []string{"exact", "strong", "weak"}) {
		t.Fatalf("Rungs = %q", l.Rungs())
	}
}

func TestThresholdIsInclusive(t *testing.T) {
	var n int

	got, err := New(sure("edge", 0.5, &n)).Climb(bg, "x", 0.5)
	if err != nil || got.Rung != "edge" {
		t.Fatalf("Climb at exactly the threshold = %+v, %v; want accepted (>=)", got, err)
	}
}

func TestBelowThresholdIsPassedOver(t *testing.T) {
	var a, b int

	got, err := New(sure("strong", 0.4, &a), sure("weak", 0.7, &b)).Climb(bg, "x", 0.6)
	if err != nil || got.Rung != "weak" {
		t.Fatalf("Climb = %+v, %v; want the weak rung after the strong fell short", got, err)
	}
}

func TestNoRungAccepted(t *testing.T) {
	var a, b, c int

	_, err := New(sure("one", 0.3, &a), abstain("two", &b), sure("three", 0.5, &c)).Climb(bg, "x", 0.9)

	var none *NoRungAcceptedError[string]
	if !errors.Is(err, ErrNoRungAccepted) || !errors.As(err, &none) {
		t.Fatalf("Climb = %v; want a NoRungAcceptedError", err)
	}

	if none.Best == nil || none.Best.Rung != "three" || none.Best.Confidence != 0.5 {
		t.Fatalf("Best = %+v; want the highest confidence seen", none.Best)
	}

	want := []Outcome{{Rung: "one", Confidence: 0.3}, {Rung: "two", Abstained: true}, {Rung: "three", Confidence: 0.5}}
	if !slices.Equal(none.Outcomes, want) {
		t.Fatalf("Outcomes = %+v; want %+v", none.Outcomes, want)
	}
}

func TestEveryRungAbstains(t *testing.T) {
	var a, b int

	_, err := New(abstain("one", &a), abstain("two", &b)).Climb(bg, "x", 0)

	var none *NoRungAcceptedError[string]
	if !errors.As(err, &none) || none.Best != nil || len(none.Outcomes) != 2 || !none.Outcomes[1].Abstained {
		t.Fatalf("Climb = %v (%+v); want no best and two abstentions", err, none)
	}

	if _, err := New[string, string]().Climb(bg, "x", 0); !errors.Is(err, ErrNoRungAccepted) {
		t.Fatalf("an empty ladder = %v; want ErrNoRungAccepted", err)
	}
}

func TestErrorStopsTheClimb(t *testing.T) {
	boom := errors.New("boom")

	var after int

	failing := RungFunc("broken", func(context.Context, string) (RungResult[string], bool, error) {
		return RungResult[string]{}, false, boom
	})

	_, err := New(failing, sure("next", 1, &after)).Climb(bg, "x", 0)

	var rungErr *RungError
	if !errors.Is(err, boom) || !errors.As(err, &rungErr) || rungErr.Rung != "broken" {
		t.Fatalf("Climb = %v; want boom wrapped with the rung's name", err)
	}

	if after != 0 {
		t.Fatal("a rung ran after an error")
	}
}

func TestConfidenceOutOfRange(t *testing.T) {
	for _, c := range []float64{-0.1, 1.1} {
		var n int

		_, err := New(sure("wild", c, &n)).Climb(bg, "x", 0)
		if !errors.Is(err, ErrConfidenceRange) {
			t.Errorf("confidence %v: %v; want ErrConfidenceRange", c, err)
		}
	}
}

func TestCancellationStopsBetweenRungs(t *testing.T) {
	ctx, cancel := context.WithCancel(bg)

	var after int

	cancelling := RungFunc("cancels", func(context.Context, string) (RungResult[string], bool, error) {
		cancel()

		return RungResult[string]{}, false, nil
	})

	_, err := New(cancelling, sure("next", 1, &after)).Climb(ctx, "x", 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Climb = %v; want context.Canceled", err)
	}

	if after != 0 {
		t.Fatal("a rung ran after cancellation")
	}

	var first int

	if _, err := New(sure("first", 1, &first)).Climb(ctx, "x", 0); !errors.Is(err, context.Canceled) || first != 0 {
		t.Fatalf("Climb on a cancelled ctx = %v, %d attempts; want no rung run", err, first)
	}
}

func TestResultKeepsItsOwnRungName(t *testing.T) {
	named := RungFunc("outer", func(context.Context, string) (RungResult[string], bool, error) {
		return RungResult[string]{Value: "v", Confidence: 1, Rung: "inner"}, true, nil
	})

	got, err := New(named).Climb(bg, "x", 0)
	if err != nil || got.Rung != "inner" {
		t.Fatalf("Climb = %+v, %v; want the rung's own name kept", got, err)
	}
}
