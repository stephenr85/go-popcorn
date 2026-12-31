package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
)

var bg = context.Background()

func k(s string) Key { return MustParseKey(s) }

func mustRegister[T any](t *testing.T, r Registry[T], key string, entry T) {
	t.Helper()

	if err := r.Register(bg, k(key), entry); err != nil {
		t.Fatalf("Register(%q): %v", key, err)
	}
}

func TestResolveExact(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "beam.realm", "realm")

	got, err := r.Resolve(bg, k("beam.realm"))
	if err != nil || got != "realm" {
		t.Fatalf("Resolve = %q, %v", got, err)
	}

	if !r.Has(bg, k("beam.realm")) || r.Has(bg, k("beam")) || r.Has(bg, k("beam.realm.x")) {
		t.Fatal("Has answers other than exactly the key")
	}

	// Resolution never walks up a key.
	if _, err := r.Resolve(bg, k("beam.realm.overlays")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve below an entry = %v; want ErrNotFound", err)
	}
}

func TestMissAgainstAmbiguity(t *testing.T) {
	r := NewBasicRegistry[int](Admit)
	mustRegister[int](t, r, "beam.realm", 1)
	mustRegister[int](t, r, "beam.realm", 2)

	_, missErr := r.Resolve(bg, k("beam.other"))
	_, ambErr := r.Resolve(bg, k("beam.realm"))

	if !errors.Is(missErr, ErrNotFound) || errors.Is(missErr, ErrAmbiguousKey) {
		t.Fatalf("miss = %v; want ErrNotFound only", missErr)
	}

	if !errors.Is(ambErr, ErrAmbiguousKey) || errors.Is(ambErr, ErrNotFound) {
		t.Fatalf("ambiguity = %v; want ErrAmbiguousKey only", ambErr)
	}

	var amb *AmbiguousKeyError
	if !errors.As(ambErr, &amb) || amb.Branch || !slices.Equal(amb.Candidates, []Key{k("beam.realm"), k("beam.realm")}) {
		t.Fatalf("ambiguity detail = %#v", ambErr)
	}

	var miss *NotFoundError
	if !errors.As(missErr, &miss) || miss.Key != k("beam.other") {
		t.Fatalf("miss detail = %#v", missErr)
	}
}

func TestResolveBranchIsAmbiguous(t *testing.T) {
	r := NewBasicRegistry[string](Reject)
	mustRegister[string](t, r, "beam.resources.a", "a")
	mustRegister[string](t, r, "beam.resources.b", "b")

	_, err := r.Resolve(bg, k("beam.resources"))

	var amb *AmbiguousKeyError
	if !errors.As(err, &amb) || !amb.Branch || len(amb.Candidates) != 2 {
		t.Fatalf("Resolve at a branch = %v; want a branch ambiguity", err)
	}

	// The same holds for one entry under the branch: it is not what was asked for.
	one := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, one, "beam.resources.a", "a")

	if _, err := one.Resolve(bg, k("beam.resources")); !errors.Is(err, ErrAmbiguousKey) {
		t.Fatalf("Resolve at a one-entry branch = %v; want ErrAmbiguousKey", err)
	}

	// Segment-wise: a sibling spelled with the same prefix is not under it, so this is a miss.
	if _, err := one.Resolve(bg, k("beam.resource")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve at a string prefix = %v; want ErrNotFound", err)
	}
}

func TestTryResolve(t *testing.T) {
	r := NewBasicRegistry[int](Admit)
	mustRegister[int](t, r, "a", 1)
	mustRegister[int](t, r, "b", 2)
	mustRegister[int](t, r, "b", 3)

	if v, ok, err := r.TryResolve(bg, k("a")); v != 1 || !ok || err != nil {
		t.Fatalf("TryResolve hit = %v, %v, %v", v, ok, err)
	}

	if v, ok, err := r.TryResolve(bg, k("c")); v != 0 || ok || err != nil {
		t.Fatalf("TryResolve miss = %v, %v, %v; want 0, false, nil", v, ok, err)
	}

	if _, ok, err := r.TryResolve(bg, k("b")); ok || !errors.Is(err, ErrAmbiguousKey) {
		t.Fatalf("TryResolve ambiguity = %v, %v; want false, ErrAmbiguousKey", ok, err)
	}
}

func TestMatches(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "beam.realm.b", "b1")
	mustRegister[string](t, r, "beam.realms.x", "realms")
	mustRegister[string](t, r, "beam.realm", "realm")
	mustRegister[string](t, r, "beam.realm.a", "a")
	mustRegister[string](t, r, "other", "other")
	mustRegister[string](t, r, "beam.realm.b", "b2") // supersedes b1 in its place

	got := r.Matches(bg, k("beam.realm"))
	want := []string{"b2", "realm", "a"}

	if !slices.Equal(got, want) {
		t.Fatalf("Matches(beam.realm) = %q; want %q (registration order, segment-wise, superseded left out)", got, want)
	}

	if got := r.Matches(bg, k("nothing")); len(got) != 0 {
		t.Fatalf("Matches(nothing) = %q", got)
	}

	if got := r.Matches(bg, Key{}); len(got) != 5 {
		t.Fatalf("Matches(root) = %q; want every live entry", got)
	}
}

func TestSupersede(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "operator", "op1")
	mustRegister[string](t, r, "tenant", "tenant")
	mustRegister[string](t, r, "operator", "op2")
	mustRegister[string](t, r, "operator", "op3")

	if v, err := r.Resolve(bg, k("operator")); v != "op3" || err != nil {
		t.Fatalf("Resolve = %q, %v; want the last write", v, err)
	}

	if got := r.Keys(bg); !slices.Equal(got, []Key{k("operator"), k("tenant")}) {
		t.Fatalf("Keys = %v; want the replacement in the first registration's place", got)
	}

	if got := r.Superseded(k("operator")); !slices.Equal(got, []string{"op1", "op2"}) {
		t.Fatalf("Superseded = %q; want the displaced entries, oldest first", got)
	}

	if got := r.Matches(bg, k("operator")); !slices.Equal(got, []string{"op3"}) {
		t.Fatalf("Matches = %q; superseded entries are never read", got)
	}

	// The zero value is a Supersede registry.
	var zero BasicRegistry[int]
	if zero.OnKeyDuplicate() != Supersede {
		t.Fatalf("zero value rule = %v", zero.OnKeyDuplicate())
	}
}

func TestReject(t *testing.T) {
	r := NewBasicRegistry[string](Reject)
	mustRegister[string](t, r, "lens", "first")

	err := r.Register(bg, k("lens"), "second")

	var dup *DuplicateKeyError
	if !errors.Is(err, ErrDuplicateKey) || !errors.As(err, &dup) || dup.Key != k("lens") {
		t.Fatalf("duplicate Register = %v; want a DuplicateKeyError", err)
	}

	if v, err := r.Resolve(bg, k("lens")); v != "first" || err != nil {
		t.Fatalf("Resolve after a rejected duplicate = %q, %v; want the first entry", v, err)
	}

	if len(r.Superseded(k("lens"))) != 0 {
		t.Fatal("Reject recorded a supersession")
	}
}

func TestAdmit(t *testing.T) {
	r := NewBasicRegistry[string](Admit)
	mustRegister[string](t, r, "alias", "one")
	mustRegister[string](t, r, "x", "x")
	mustRegister[string](t, r, "alias", "two")

	if !r.Has(bg, k("alias")) {
		t.Fatal("Has = false with two entries")
	}

	if got := r.Matches(bg, k("alias")); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("Matches = %q; want both, in registration order", got)
	}

	if got := r.Matches(bg, Key{}); !slices.Equal(got, []string{"one", "x", "two"}) {
		t.Fatalf("Matches(root) = %q; want each in its own place", got)
	}

	if got := r.Keys(bg); !slices.Equal(got, []Key{k("alias"), k("x")}) {
		t.Fatalf("Keys = %v; want each key once", got)
	}
}

func TestRegisterRefusesRoot(t *testing.T) {
	r := NewBasicRegistry[int](Supersede)
	if err := r.Register(bg, Key{}, 1); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("Register(root) = %v; want ErrInvalidKey", err)
	}
}

func TestUnfilteredSharesEntries(t *testing.T) {
	r := NewBasicRegistry[int](Supersede)
	u := r.Unfiltered()

	mustRegister[int](t, u, "a", 1)
	mustRegister[int](t, r, "b", 2)

	if v, err := u.Resolve(bg, k("b")); v != 2 || err != nil {
		t.Fatalf("Unfiltered().Resolve = %v, %v", v, err)
	}

	if !slices.Equal(r.Keys(bg), u.Keys(bg)) || !r.Has(bg, k("a")) {
		t.Fatal("the unfiltered view is not the same registry")
	}
}

type embedded struct {
	BasicRegistry[string]
}

func TestEmbedding(t *testing.T) {
	var e embedded

	var r Registry[string] = &e
	mustRegister[string](t, r, "beam", "beam")

	if v, err := e.Resolve(bg, k("beam")); v != "beam" || err != nil {
		t.Fatalf("embedded Resolve = %q, %v", v, err)
	}
}

// Run under -race: concurrent writers and readers of one registry, under each rule.
func TestConcurrentRegisterAndResolve(t *testing.T) {
	for _, rule := range []OnKeyDuplicate{Supersede, Reject, Admit} {
		t.Run(rule.String(), func(t *testing.T) {
			r := NewBasicRegistry[int](rule)

			const writers, perWriter = 8, 50

			var wg sync.WaitGroup

			for w := range writers {
				wg.Add(2)

				go func() {
					defer wg.Done()

					for i := range perWriter {
						key := k(fmt.Sprintf("w%d.e%d", w%4, i))
						err := r.Register(bg, key, w*perWriter+i)

						if err != nil && !(rule == Reject && errors.Is(err, ErrDuplicateKey)) {
							t.Errorf("Register(%s): %v", key, err)
						}
					}
				}()

				go func() {
					defer wg.Done()

					for i := range perWriter {
						key := k(fmt.Sprintf("w%d.e%d", w%4, i))
						_, _, err := r.TryResolve(bg, key)

						if err != nil && !(rule == Admit && errors.Is(err, ErrAmbiguousKey)) {
							t.Errorf("TryResolve(%s): %v", key, err)
						}

						r.Has(bg, key)
						r.Matches(bg, k(fmt.Sprintf("w%d", w%4)))
						r.Keys(bg)
						r.Superseded(key)
					}
				}()
			}

			wg.Wait()

			if got, want := len(r.Keys(bg)), 4*perWriter; got != want {
				t.Fatalf("Keys = %d; want %d", got, want)
			}
		})
	}
}
