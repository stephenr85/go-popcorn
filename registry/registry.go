package registry

import (
	"context"
	"fmt"
	"sync"
)

// Registry is a typed registry: entries of T under keys.
//
// Reads see live, visible entries only. A superseded entry is history and never returned. Order is registration
// order, the order in which each key was first registered; it is the only ordering a registry has.
//
// Which read to call depends on where the key came from. A key the program chose is a Resolve: a miss is a wiring
// bug. A key from outside is a TryResolve, gated by TryParseKey first: a miss is the caller's own "not found".
type Registry[T any] interface {
	// Register stores entry at key. What happens when key is taken is the registry's OnKeyDuplicate.
	Register(ctx context.Context, key Key, entry T) error

	// Has reports whether a visible entry lives at exactly key.
	Has(ctx context.Context, key Key) bool

	// Resolve returns the one entry at key. It returns an error wrapping ErrNotFound when no entry answers, and
	// one wrapping ErrAmbiguousKey when several do: an Admit duplicate at key, or entries under a key that has
	// none of its own.
	Resolve(ctx context.Context, key Key) (T, error)

	// TryResolve is Resolve with a miss answered by false and a nil error. Ambiguity is still an error: a key with
	// several answers is a duplicate registration, not a miss.
	TryResolve(ctx context.Context, key Key) (T, bool, error)

	// Matches returns every live, visible entry at or under key, segment-wise ("beam.realms" is not under
	// "beam.realm"), in registration order. It is never ambiguous.
	Matches(ctx context.Context, key Key) []T

	// Keys returns every visible key holding a live entry, once each, in registration order.
	Keys(ctx context.Context) []Key

	// Unfiltered returns the same registry with no visibility filter: the privileged view, for audits and tools
	// that must see every entry. It shares the registry's entries; it is not a copy. Calling it is the explicit
	// step; nothing reads unfiltered by default.
	Unfiltered() Registry[T]
}

// OnKeyDuplicate is what Register does when the key is already taken. Each registry declares one at construction;
// a call site never chooses.
type OnKeyDuplicate int

const (
	// Supersede: last write wins. The new entry takes the displaced entry's place in registration order, and the
	// displaced entry is kept as superseded (BasicRegistry.Superseded), never returned by a read. The default.
	Supersede OnKeyDuplicate = iota
	// Reject: a duplicate is a collision bug, and Register returns an error wrapping ErrDuplicateKey.
	Reject
	// Admit: both entries live under the key, each in its own place in registration order. Resolve at that key
	// then returns ErrAmbiguousKey; Matches returns both.
	Admit
)

func (d OnKeyDuplicate) String() string {
	switch d {
	case Supersede:
		return "supersede"
	case Reject:
		return "reject"
	case Admit:
		return "admit"
	default:
		return fmt.Sprintf("OnKeyDuplicate(%d)", int(d))
	}
}

// record is one stored entry.
type record[T any] struct {
	key   Key
	entry T
}

// BasicRegistry is the Registry to embed or use directly. It is safe for concurrent use.
//
// Its zero value is an empty registry that supersedes on a duplicate key. NewBasicRegistry declares another rule.
// A BasicRegistry must not be copied after first use.
type BasicRegistry[T any] struct {
	mu          sync.RWMutex
	onDuplicate OnKeyDuplicate
	// entries in registration order. A supersession replaces in place, so the slot is the first registration's.
	entries []record[T]
	// superseded holds each key's displaced entries, oldest first.
	superseded map[Key][]T
}

var _ Registry[int] = (*BasicRegistry[int])(nil)

// NewBasicRegistry returns an empty registry that treats a duplicate key by rule.
func NewBasicRegistry[T any](rule OnKeyDuplicate) *BasicRegistry[T] {
	return &BasicRegistry[T]{onDuplicate: rule}
}

// OnKeyDuplicate returns the registry's declared duplicate rule.
func (r *BasicRegistry[T]) OnKeyDuplicate() OnKeyDuplicate {
	return r.onDuplicate
}

// Register implements Registry. The root key is not a place for an entry and returns an error wrapping
// ErrInvalidKey.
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

// Has implements Registry.
func (r *BasicRegistry[T]) Has(ctx context.Context, key Key) bool {
	return r.has(ctx, key, true)
}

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

// Keys implements Registry.
func (r *BasicRegistry[T]) Keys(ctx context.Context) []Key {
	return r.keys(ctx, true)
}

// Unfiltered implements Registry.
func (r *BasicRegistry[T]) Unfiltered() Registry[T] {
	return unfiltered[T]{r: r}
}

// Superseded returns the entries displaced at exactly key under Supersede, oldest first. It is history: no read
// returns these entries.
func (r *BasicRegistry[T]) Superseded(key Key) []T {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return append([]T(nil), r.superseded[key]...)
}

// visible reports whether a read may see rec. Nothing is hidden yet: the visibility filter (an authorizer) is the
// registry index's ticket, and it goes here, skipped when filtered is false.
func (r *BasicRegistry[T]) visible(_ context.Context, _ record[T], _ bool) bool {
	return true
}

func (r *BasicRegistry[T]) has(ctx context.Context, key Key, filtered bool) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, rec := range r.entries {
		if rec.key == key && r.visible(ctx, rec, filtered) {
			return true
		}
	}

	return false
}

func (r *BasicRegistry[T]) resolve(ctx context.Context, key Key, filtered bool) (T, error) {
	var zero T

	r.mu.RLock()
	defer r.mu.RUnlock()

	var exact, below []record[T]

	for _, rec := range r.entries {
		if !r.visible(ctx, rec, filtered) {
			continue
		}

		switch {
		case rec.key == key:
			exact = append(exact, rec)
		case rec.key.IsUnder(key):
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
	r.mu.RLock()
	defer r.mu.RUnlock()

	var out []T

	for _, rec := range r.entries {
		if rec.key.isAtOrUnder(key) && r.visible(ctx, rec, filtered) {
			out = append(out, rec.entry)
		}
	}

	return out
}

func (r *BasicRegistry[T]) keys(ctx context.Context, filtered bool) []Key {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var out []Key

	seen := make(map[Key]bool)

	for _, rec := range r.entries {
		if seen[rec.key] || !r.visible(ctx, rec, filtered) {
			continue
		}

		seen[rec.key] = true
		out = append(out, rec.key)
	}

	return out
}

func keysOf[T any](recs []record[T]) []Key {
	out := make([]Key, len(recs))
	for i, rec := range recs {
		out[i] = rec.key
	}

	return out
}

// unfiltered is the privileged view of a BasicRegistry: the same entries, read with no visibility filter.
type unfiltered[T any] struct {
	r *BasicRegistry[T]
}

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

func (u unfiltered[T]) Unfiltered() Registry[T] { return u }
