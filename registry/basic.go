package registry

import (
	"context"
	"fmt"
	"reflect"
	"sync"
)

// record is one stored entry.
type record[T any] struct {
	key   Key
	entry T
}

// Option configures a BasicRegistry at construction.
type Option func(*options)

type options struct {
	name       string
	authorizer Authorizer
}

// WithName names the registry, as Index.Name reports it.
func WithName(name string) Option {
	return func(o *options) { o.name = name }
}

// WithAuthorizer gates the registry from the start, as AuthorizeWith does.
func WithAuthorizer(a Authorizer) Option {
	return func(o *options) { o.authorizer = a }
}

// BasicRegistry is the Registry to embed or use directly. It is safe for concurrent use.
//
// Besides Registry it implements Index, Gated, Forgettable, Nested and Filled. It does not implement Laddered,
// which is a declaration its owner makes (see Tiers).
//
// Its zero value is an empty, ungated registry that supersedes on a duplicate key. NewBasicRegistry declares
// another rule and options. A BasicRegistry must not be copied after first use.
type BasicRegistry[T any] struct {
	mu          sync.RWMutex
	onDuplicate OnKeyDuplicate
	name        string
	authorizer  Authorizer
	// entries in registration order. A supersession replaces in place, so the slot is the first registration's.
	entries []record[T]
	// superseded holds each key's displaced entries, oldest first.
	superseded map[Key][]T
	registrars []Registrar[T]
}

var (
	_ Registry[int] = (*BasicRegistry[int])(nil)
	_ Index         = (*BasicRegistry[int])(nil)
	_ Gated         = (*BasicRegistry[int])(nil)
	_ Forgettable   = (*BasicRegistry[int])(nil)
	_ Nested        = (*BasicRegistry[int])(nil)
	_ Filled[int]   = (*BasicRegistry[int])(nil)
)

// NewBasicRegistry returns an empty registry that treats a duplicate key by rule.
func NewBasicRegistry[T any](rule OnKeyDuplicate, opts ...Option) *BasicRegistry[T] {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	return &BasicRegistry[T]{onDuplicate: rule, name: o.name, authorizer: o.authorizer}
}

// OnKeyDuplicate returns the registry's declared duplicate rule.
func (r *BasicRegistry[T]) OnKeyDuplicate() OnKeyDuplicate {
	return r.onDuplicate
}

// Name implements Index: the name given by WithName, or "registry of <T>".
func (r *BasicRegistry[T]) Name() string {
	if r.name != "" {
		return r.name
	}

	return fmt.Sprintf("registry of %s", reflect.TypeFor[T]())
}

// AuthorizeWith implements Gated.
func (r *BasicRegistry[T]) AuthorizeWith(a Authorizer) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.authorizer = a
}

// Register implements Registry. The root key is not a place for an entry and returns an error wrapping
// ErrInvalidKey. Registering is not gated.
func (r *BasicRegistry[T]) Register(_ context.Context, key Key, entry T) error {
	if key.IsRoot() {
		return &InvalidKeyError{Input: "", Reason: "the root holds no entry"}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.onDuplicate == Admit {
		r.entries = append(r.entries, record[T]{key: key, entry: entry})

		return nil
	}

	for i := range r.entries {
		if r.entries[i].key != key {
			continue
		}

		if r.onDuplicate == Reject {
			return &DuplicateKeyError{Key: key}
		}

		if r.superseded == nil {
			r.superseded = make(map[Key][]T)
		}

		r.superseded[key] = append(r.superseded[key], r.entries[i].entry)
		r.entries[i].entry = entry

		return nil
	}

	r.entries = append(r.entries, record[T]{key: key, entry: entry})

	return nil
}

// Has implements Registry and Index.
func (r *BasicRegistry[T]) Has(ctx context.Context, key Key) bool { return r.has(ctx, key, true) }

// Resolve implements Registry.
func (r *BasicRegistry[T]) Resolve(ctx context.Context, key Key) (T, error) {
	return r.resolve(ctx, key, true)
}

// TryResolve implements Registry.
func (r *BasicRegistry[T]) TryResolve(ctx context.Context, key Key) (T, bool, error) {
	return r.tryResolve(ctx, key, true)
}

// Matches implements Registry.
func (r *BasicRegistry[T]) Matches(ctx context.Context, key Key) []T {
	return r.matches(ctx, key, true)
}

// Keys implements Registry and Index.
func (r *BasicRegistry[T]) Keys(ctx context.Context) []Key { return r.keys(ctx, true) }

// Children implements Nested.
func (r *BasicRegistry[T]) Children(ctx context.Context, key Key) []Key {
	return r.branchKeys(ctx, key, true, true)
}

// Descendants implements Nested.
func (r *BasicRegistry[T]) Descendants(ctx context.Context, key Key) []Key {
	return r.branchKeys(ctx, key, false, true)
}

// NodeAt implements Nested.
func (r *BasicRegistry[T]) NodeAt(ctx context.Context, key Key) Node { return r.nodeAt(ctx, key, true) }

// Unfiltered implements Registry: the same entries, read with no gate.
func (r *BasicRegistry[T]) Unfiltered() Registry[T] {
	return unfiltered[T]{r: r}
}

// Superseded returns the entries displaced at exactly key under Supersede, oldest first. It is history: no read
// returns these entries, and it is not gated.
func (r *BasicRegistry[T]) Superseded(key Key) []T {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return append([]T(nil), r.superseded[key]...)
}

// Forget implements Forgettable: it removes every entry at exactly key, and its supersession history. Entries
// under key stay.
func (r *BasicRegistry[T]) Forget(key Key) {
	r.mu.Lock()
	defer r.mu.Unlock()

	kept := r.entries[:0]

	for _, rec := range r.entries {
		if rec.key != key {
			kept = append(kept, rec)
		}
	}

	clear(r.entries[len(kept):])
	r.entries = kept

	delete(r.superseded, key)
}

// Attach implements Filled: it records registrar and lets it fill the registry now. An explicit registration
// made after Attach therefore lands after the registrar's entries and, under Supersede, wins.
//
// The registrar is recorded before it fills, so a fill that fails part way is still listed; its error is
// returned, wrapped with its Source.
func (r *BasicRegistry[T]) Attach(ctx context.Context, registrar Registrar[T]) error {
	r.mu.Lock()
	r.registrars = append(r.registrars, registrar)
	r.mu.Unlock()

	if err := registrar.Fill(ctx, r); err != nil {
		return fmt.Errorf("popcorn: registrar %s: %w", registrar.Source(), err)
	}

	return nil
}

// Registrars implements Filled: every attached registrar, in attachment order.
func (r *BasicRegistry[T]) Registrars() []Registrar[T] {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return append([]Registrar[T](nil), r.registrars...)
}

// snapshot copies the entries and the gate under the read lock. Reads filter the copy outside the lock, so an
// Authorizer may itself read this registry.
func (r *BasicRegistry[T]) snapshot(filtered bool) ([]record[T], Authorizer) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var gate Authorizer
	if filtered {
		gate = r.authorizer
	}

	return append([]record[T](nil), r.entries...), gate
}

// visible returns the records at or under key that the gate shows, in registration order. The gate is asked on
// every read, for every entry, with the caller's ctx.
func (r *BasicRegistry[T]) visible(ctx context.Context, key Key, filtered bool) []record[T] {
	all, gate := r.snapshot(filtered)

	out := all[:0]

	for _, rec := range all {
		if rec.key.isAtOrUnder(key) && (gate == nil || gate.Allows(ctx, rec.key)) {
			out = append(out, rec)
		}
	}

	return out
}

func (r *BasicRegistry[T]) has(ctx context.Context, key Key, filtered bool) bool {
	if key.IsRoot() {
		return false
	}

	for _, rec := range r.visible(ctx, key, filtered) {
		if rec.key == key {
			return true
		}
	}

	return false
}

func (r *BasicRegistry[T]) resolve(ctx context.Context, key Key, filtered bool) (T, error) {
	var zero T

	var exact, below []record[T]

	for _, rec := range r.visible(ctx, key, filtered) {
		if rec.key == key {
			exact = append(exact, rec)
		} else {
			below = append(below, rec)
		}
	}

	switch {
	case len(exact) == 1:
		return exact[0].entry, nil
	case len(exact) > 1:
		return zero, &AmbiguousKeyError{Key: key, Candidates: keysOf(exact)}
	case len(below) > 0:
		// A key naming a branch is ambiguous rather than absent: entries live under it, and none is the one asked
		// for. Resolution never walks up or down a key.
		return zero, &AmbiguousKeyError{Key: key, Candidates: keysOf(below), Branch: true}
	default:
		// A hidden entry and a missing one are the same miss: the gate does not say what it hides.
		return zero, &NotFoundError{Key: key}
	}
}

func (r *BasicRegistry[T]) tryResolve(ctx context.Context, key Key, filtered bool) (T, bool, error) {
	entry, err := r.resolve(ctx, key, filtered)
	if err == nil {
		return entry, true, nil
	}

	if _, miss := err.(*NotFoundError); miss {
		return entry, false, nil
	}

	return entry, false, err
}

func (r *BasicRegistry[T]) matches(ctx context.Context, key Key, filtered bool) []T {
	var out []T

	for _, rec := range r.visible(ctx, key, filtered) {
		out = append(out, rec.entry)
	}

	return out
}

func (r *BasicRegistry[T]) keys(ctx context.Context, filtered bool) []Key {
	var out []Key

	seen := make(map[Key]bool)

	for _, rec := range r.visible(ctx, Key{}, filtered) {
		if !seen[rec.key] {
			seen[rec.key] = true
			out = append(out, rec.key)
		}
	}

	return out
}

// branchKeys returns the key paths below key, segment-wise, in the order their first entry was registered: an
// entry's own key, and each derived branch between key and it, which holds no entry of its own.
func (r *BasicRegistry[T]) branchKeys(ctx context.Context, key Key, childrenOnly, filtered bool) []Key {
	var out []Key

	seen := make(map[Key]bool)
	depth := key.Len()

	for _, rec := range r.visible(ctx, key, filtered) {
		segments := rec.key.Segments()

		last := len(segments)
		if childrenOnly {
			last = min(last, depth+1)
		}

		for take := depth + 1; take <= last; take++ {
			path := Key{s: joinSegments(segments[:take])}
			if !seen[path] {
				seen[path] = true
				out = append(out, path)
			}
		}
	}

	return out
}

func (r *BasicRegistry[T]) nodeAt(ctx context.Context, key Key, filtered bool) Node {
	node := Absent

	for _, rec := range r.visible(ctx, key, filtered) {
		if rec.key == key {
			return Entry
		}

		node = Branch
	}

	return node
}

func keysOf[T any](recs []record[T]) []Key {
	out := make([]Key, len(recs))
	for i, rec := range recs {
		out[i] = rec.key
	}

	return out
}

// unfiltered is the privileged view of a BasicRegistry: the same entries, read with no gate.
type unfiltered[T any] struct {
	r *BasicRegistry[T]
}

var (
	_ Registry[int] = unfiltered[int]{}
	_ Nested        = unfiltered[int]{}
)

func (u unfiltered[T]) Register(ctx context.Context, key Key, entry T) error {
	return u.r.Register(ctx, key, entry)
}

func (u unfiltered[T]) Has(ctx context.Context, key Key) bool { return u.r.has(ctx, key, false) }

func (u unfiltered[T]) Resolve(ctx context.Context, key Key) (T, error) {
	return u.r.resolve(ctx, key, false)
}

func (u unfiltered[T]) TryResolve(ctx context.Context, key Key) (T, bool, error) {
	return u.r.tryResolve(ctx, key, false)
}

func (u unfiltered[T]) Matches(ctx context.Context, key Key) []T { return u.r.matches(ctx, key, false) }

func (u unfiltered[T]) Keys(ctx context.Context) []Key { return u.r.keys(ctx, false) }

func (u unfiltered[T]) Children(ctx context.Context, key Key) []Key {
	return u.r.branchKeys(ctx, key, true, false)
}

func (u unfiltered[T]) Descendants(ctx context.Context, key Key) []Key {
	return u.r.branchKeys(ctx, key, false, false)
}

func (u unfiltered[T]) NodeAt(ctx context.Context, key Key) Node { return u.r.nodeAt(ctx, key, false) }

func (u unfiltered[T]) Unfiltered() Registry[T] { return u }
