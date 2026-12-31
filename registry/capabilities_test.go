package registry

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
)

type lens struct{ name string }

func TestIndexHoldsRegistriesOfThreeTypes(t *testing.T) {
	x := NewRegistryIndex()

	lenses := NewBasicRegistry[lens](Reject, WithName("lenses"))
	counts := NewBasicRegistry[int](Supersede)
	labels := NewBasicRegistry[string](Admit)

	mustRegister[lens](t, lenses, "beam.lenses.a", lens{"a"})
	mustRegister[int](t, counts, "beam.counts.x", 3)
	mustRegister[string](t, labels, "graph.labels.y", "y")

	for root, r := range map[string]Index{"beam.lenses": lenses, "beam.counts": counts, "graph.labels": labels} {
		mustRegister[Index](t, x, root, r)
	}

	if got := len(x.Keys(bg)); got != 3 {
		t.Fatalf("index Keys = %d; want 3", got)
	}

	root, idx, ok := x.RouteTo(bg, k("beam.lenses.a"))
	if !ok || root != k("beam.lenses") || idx.Name() != "lenses" || !idx.Has(bg, k("beam.lenses.a")) {
		t.Fatalf("RouteTo = %v, %v, %v", root, idx, ok)
	}

	// The caller resolves through the typed registry it owns; the index hands back the same one.
	if typed, isLenses := idx.(*BasicRegistry[lens]); !isLenses || typed != lenses {
		t.Fatalf("routed Index is %T, not the owner's registry", idx)
	}

	if _, idx, _ := x.RouteTo(bg, k("beam.counts.x")); idx.Name() != "registry of int" {
		t.Fatalf("default Name = %q", idx.Name())
	}

	var self Index = x
	if !self.Has(bg, k("graph.labels")) || x.Name() != "registry index" {
		t.Fatal("the index is not itself an Index")
	}
}

func TestRoutingCorpus(t *testing.T) {
	raw, err := os.ReadFile("testdata/conformance/registry-key.json")
	if err != nil {
		t.Fatal(err)
	}

	var c struct {
		Routing []struct {
			Roots []string `json:"roots"`
			Key   *string  `json:"key"`
			Owner *string  `json:"owner"`
			Why   string   `json:"why"`
		} `json:"routing"`
	}

	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}

	cases := 0

	for _, tc := range c.Routing {
		if tc.Roots == nil && tc.Key == nil && tc.Owner == nil {
			continue // the section's comment
		}

		cases++

		x := NewRegistryIndex()
		for _, root := range tc.Roots {
			mustRegister[Index](t, x, root, NewBasicRegistry[int](Supersede, WithName(root)))
		}

		var key Key
		if tc.Key != nil {
			key = k(*tc.Key)
		}

		root, idx, ok := x.RouteTo(bg, key)

		switch {
		case tc.Owner == nil:
			if ok {
				t.Errorf("RouteTo(%q) = %q; want no owner (%s)", key, root, tc.Why)
			}
		case *tc.Owner == "":
			if !ok || !root.IsRoot() || idx != Index(x) {
				t.Errorf("RouteTo(root) = %q, %v, %v; want the index itself (%s)", root, idx, ok, tc.Why)
			}
		default:
			if !ok || root.String() != *tc.Owner || idx.Name() != *tc.Owner {
				t.Errorf("RouteTo(%q) = %q, %v; want %q (%s)", key, root, ok, *tc.Owner, tc.Why)
			}
		}
	}

	if cases != 10 {
		t.Fatalf("drove %d routing cases; the corpus has 10", cases)
	}
}

// byActor shows "secret.*" only to the actor "admin".
var byActor = AuthorizerFunc(func(ctx context.Context, key Key) bool {
	actor, _ := ActorFrom(ctx)

	return !key.isAtOrUnder(k("secret")) || actor == "admin"
})

func TestGate(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "secret.before", "before")
	mustRegister[string](t, r, "open", "open")

	r.AuthorizeWith(byActor)
	mustRegister[string](t, r, "secret.after", "after")

	admin := WithActor(bg, "admin")
	guest := WithActor(bg, "guest")

	for _, key := range []string{"secret.before", "secret.after"} {
		if v, err := r.Resolve(admin, k(key)); err != nil || v == "" {
			t.Errorf("admin Resolve(%s) = %q, %v", key, v, err)
		}

		_, hidden := r.Resolve(guest, k(key))
		_, missing := r.Resolve(guest, k("secret.nothing"))

		if !errors.Is(hidden, ErrNotFound) || hidden.Error() != (&NotFoundError{Key: k(key)}).Error() {
			t.Errorf("guest Resolve(%s) = %v; want the plain miss", key, hidden)
		}

		if !errors.Is(missing, ErrNotFound) {
			t.Errorf("missing = %v", missing)
		}

		if r.Has(guest, k(key)) {
			t.Errorf("guest Has(%s) = true", key)
		}

		if _, ok, err := r.TryResolve(guest, k(key)); ok || err != nil {
			t.Errorf("guest TryResolve(%s) = %v, %v; want a miss", key, ok, err)
		}
	}

	// A branch whose entries are all hidden is a miss, not an ambiguity that would name them.
	if _, err := r.Resolve(guest, k("secret")); !errors.Is(err, ErrNotFound) {
		t.Errorf("guest Resolve(secret) = %v; want ErrNotFound", err)
	}

	if got := r.Keys(guest); !slices.Equal(got, []Key{k("open")}) {
		t.Errorf("guest Keys = %v", got)
	}

	if got := r.Keys(admin); len(got) != 3 {
		t.Errorf("admin Keys = %v", got)
	}

	if got := r.Matches(guest, Key{}); !slices.Equal(got, []string{"open"}) {
		t.Errorf("guest Matches = %q", got)
	}

	if got := r.Descendants(guest, Key{}); !slices.Equal(got, []Key{k("open")}) {
		t.Errorf("guest Descendants = %v; a hidden entry's branch leaked", got)
	}

	// No actor at all sees what the authorizer shows nobody.
	if r.Has(bg, k("secret.before")) {
		t.Error("a ctx with no actor saw a gated entry")
	}

	// Unfiltered bypasses the gate.
	u := r.Unfiltered()
	if v, err := u.Resolve(guest, k("secret.after")); v != "after" || err != nil {
		t.Errorf("Unfiltered Resolve = %q, %v", v, err)
	}

	if len(u.Keys(guest)) != 3 {
		t.Errorf("Unfiltered Keys = %v", u.Keys(guest))
	}

	// Removing the gate shows everything again.
	r.AuthorizeWith(nil)
	if !r.Has(guest, k("secret.before")) {
		t.Error("AuthorizeWith(nil) left the gate up")
	}

	gatedFromStart := NewBasicRegistry[int](Supersede, WithAuthorizer(byActor))
	mustRegister[int](t, gatedFromStart, "secret.x", 1)

	if gatedFromStart.Has(guest, k("secret.x")) {
		t.Error("WithAuthorizer did not gate")
	}
}

// The authorizer may read the registry it gates: reads filter outside the lock.
func TestAuthorizerMayReadItsRegistry(t *testing.T) {
	r := NewBasicRegistry[bool](Supersede)
	mustRegister[bool](t, r, "allow", true)
	mustRegister[bool](t, r, "thing", true)

	r.AuthorizeWith(AuthorizerFunc(func(ctx context.Context, key Key) bool {
		return key == k("allow") || r.Unfiltered().Has(ctx, k("allow"))
	}))

	if !r.Has(bg, k("thing")) {
		t.Fatal("re-entrant authorizer")
	}
}

func TestIndexRouteHiddenRoot(t *testing.T) {
	x := NewRegistryIndex(WithAuthorizer(byActor))
	mustRegister[Index](t, x, "secret", NewBasicRegistry[int](Supersede))
	mustRegister[Index](t, x, "secret.deep", NewBasicRegistry[int](Supersede, WithName("deep")))

	if _, _, ok := x.RouteTo(WithActor(bg, "guest"), k("secret.deep.x")); ok {
		t.Fatal("a hidden root routed, or handed its key to a shallower one")
	}

	if _, idx, ok := x.RouteTo(WithActor(bg, "admin"), k("secret.deep.x")); !ok || idx.Name() != "deep" {
		t.Fatalf("admin RouteTo = %v, %v", idx, ok)
	}
}

func TestForget(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "beam", "1")
	mustRegister[string](t, r, "beam", "2")
	mustRegister[string](t, r, "beam.child", "child")
	mustRegister[string](t, r, "other", "other")

	var f Forgettable = r
	f.Forget(k("beam"))

	if r.Has(bg, k("beam")) || len(r.Superseded(k("beam"))) != 0 {
		t.Fatal("Forget left the entry or its history")
	}

	if got := r.Keys(bg); !slices.Equal(got, []Key{k("beam.child"), k("other")}) {
		t.Fatalf("Keys after Forget = %v; entries under the key stay", got)
	}

	f.Forget(k("nothing"))

	admit := NewBasicRegistry[int](Admit)
	mustRegister[int](t, admit, "dup", 1)
	mustRegister[int](t, admit, "dup", 2)
	admit.Forget(k("dup"))

	if admit.Has(bg, k("dup")) {
		t.Fatal("Forget left an Admit duplicate")
	}
}

func TestNested(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)
	mustRegister[string](t, r, "beam.realm.overlays.article", "article")
	mustRegister[string](t, r, "beam.particle", "particle")
	mustRegister[string](t, r, "beam.realm.base", "base")
	mustRegister[string](t, r, "beam.realms", "realms")

	var n Nested = r

	if got, want := n.Children(bg, k("beam")), []Key{k("beam.realm"), k("beam.particle"), k("beam.realms")}; !slices.Equal(got, want) {
		t.Errorf("Children(beam) = %v; want %v", got, want)
	}

	wantDesc := []Key{
		k("beam.realm"), k("beam.realm.overlays"), k("beam.realm.overlays.article"),
		k("beam.particle"), k("beam.realm.base"), k("beam.realms"),
	}
	if got := n.Descendants(bg, k("beam")); !slices.Equal(got, wantDesc) {
		t.Errorf("Descendants(beam) = %v; want %v", got, wantDesc)
	}

	if got := n.Children(bg, k("beam.realm")); !slices.Equal(got, []Key{k("beam.realm.overlays"), k("beam.realm.base")}) {
		t.Errorf("Children(beam.realm) = %v; beam.realms is not under beam.realm", got)
	}

	// A derived branch is a key path, not an entry.
	if n.NodeAt(bg, k("beam.realm.overlays")) != Branch || r.Has(bg, k("beam.realm.overlays")) {
		t.Error("beam.realm.overlays reads as an entry")
	}

	if n.NodeAt(bg, k("beam.particle")) != Entry || n.NodeAt(bg, k("graph")) != Absent {
		t.Error("NodeAt is wrong for an entry or an absent key")
	}

	if got := n.Children(bg, Key{}); !slices.Equal(got, []Key{k("beam")}) {
		t.Errorf("Children(root) = %v", got)
	}
}

type sliceRegistrar struct {
	source  string
	entries map[string]string
	order   []string
	err     error
}

func (s sliceRegistrar) Fill(ctx context.Context, r Registry[string]) error {
	for _, key := range s.order {
		if err := r.Register(ctx, k(key), s.entries[key]); err != nil {
			return err
		}
	}

	return s.err
}

func (s sliceRegistrar) Source() string { return s.source }

func TestFilledExplicitRegistrationWins(t *testing.T) {
	r := NewBasicRegistry[string](Supersede)

	config := sliceRegistrar{source: "config", order: []string{"a", "b"}, entries: map[string]string{"a": "config-a", "b": "config-b"}}
	scan := sliceRegistrar{source: "scan", order: []string{"c"}, entries: map[string]string{"c": "scan-c"}}

	var f Filled[string] = r
	if err := f.Attach(bg, config); err != nil {
		t.Fatal(err)
	}

	// Eager: the entries are there the moment Attach returns.
	if v, _ := r.Resolve(bg, k("a")); v != "config-a" {
		t.Fatalf("after Attach, a = %q", v)
	}

	mustRegister[string](t, r, "a", "explicit-a")

	if err := f.Attach(bg, scan); err != nil {
		t.Fatal(err)
	}

	if v, _ := r.Resolve(bg, k("a")); v != "explicit-a" {
		t.Fatalf("a = %q; want the explicit registration over the registrar's", v)
	}

	if got := r.Superseded(k("a")); !slices.Equal(got, []string{"config-a"}) {
		t.Fatalf("Superseded(a) = %q", got)
	}

	sources := []string{}
	for _, reg := range f.Registrars() {
		sources = append(sources, reg.Source())
	}

	if !slices.Equal(sources, []string{"config", "scan"}) {
		t.Fatalf("Registrars = %q; want attachment order", sources)
	}

	boom := errors.New("boom")
	if err := f.Attach(bg, sliceRegistrar{source: "broken", err: boom}); !errors.Is(err, boom) {
		t.Fatalf("a failing fill = %v; want boom", err)
	}
}

type tieredResources struct {
	BasicRegistry[string]
	Tiers
}

func TestLadderedDeclaresTiersInOrder(t *testing.T) {
	r := &tieredResources{Tiers: Tiers{"tenant", "host", "package"}}

	var l Laddered = r
	if got := l.Rungs(); !slices.Equal(got, []string{"tenant", "host", "package"}) {
		t.Fatalf("Rungs = %q", got)
	}

	// Declarative only: the registry resolves flat, and the list cannot be changed through Rungs.
	l.Rungs()[0] = "changed"

	if r.Rungs()[0] != "tenant" {
		t.Fatal("Rungs exposed its backing array")
	}

	var reg Registry[string] = r
	mustRegister[string](t, reg, "x", "x")

	// A plain BasicRegistry makes no Laddered claim.
	if _, claims := any(NewBasicRegistry[int](Supersede)).(Laddered); claims {
		t.Fatal("BasicRegistry claims Laddered")
	}
}
