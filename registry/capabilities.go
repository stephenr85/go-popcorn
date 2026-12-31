package registry

import (
	"context"
	"strings"
)

// Index is what every registry answers without its entry type: its name, its keys, and whether it holds one. A
// RegistryIndex holds Index values because Go cannot use a Registry[Lens] as a Registry[any]; a caller resolves
// entries through the typed registry it owns.
type Index interface {
	Name() string
	Keys(ctx context.Context) []Key
	Has(ctx context.Context, key Key) bool
}

// Authorizer decides whether the actor a ctx carries may see the entry at key. It is asked on every read, for every
// entry, so it sees entries registered before and after it was set. Carry the actor with WithActor and read it
// with ActorFrom.
type Authorizer interface {
	Allows(ctx context.Context, key Key) bool
}

// AuthorizerFunc makes an Authorizer of a function.
type AuthorizerFunc func(ctx context.Context, key Key) bool

// Allows implements Authorizer.
func (f AuthorizerFunc) Allows(ctx context.Context, key Key) bool { return f(ctx, key) }

type actorKey struct{}

// WithActor returns a ctx carrying actor, for an Authorizer to read.
func WithActor(ctx context.Context, actor any) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the actor ctx carries, and false when it carries none.
func ActorFrom(ctx context.Context) (any, bool) {
	actor := ctx.Value(actorKey{})

	return actor, actor != nil
}

// Gated is a registry whose reads an Authorizer filters. A hidden entry reads as missing: Resolve returns
// ErrNotFound, Has answers false, and Keys, Matches and Nested's lists leave it out. Registry.Unfiltered bypasses
// the gate. A nil Authorizer removes it.
type Gated interface {
	AuthorizeWith(a Authorizer)
}

// Forgettable is a registry that can remove what it holds at a key.
type Forgettable interface {
	// Forget removes every entry at exactly key and its supersession history; entries under key stay.
	Forget(key Key)
}

// Node is what lies at a key of a Nested registry.
type Node int

const (
	// Absent: no visible entry at or under the key.
	Absent Node = iota
	// Entry: a visible entry lives at the key.
	Entry
	// Branch: no entry at the key, and visible entries under it. A branch is a key path, not an entry.
	Branch
)

func (n Node) String() string {
	switch n {
	case Entry:
		return "entry"
	case Branch:
		return "branch"
	default:
		return "absent"
	}
}

// Nested is a registry that enumerates its keys as a tree, segment-wise. The lists hold key paths: an entry's key,
// and each derived branch between the asked key and an entry, which holds no entry itself (NodeAt says which).
// Each list is in the order the first entry at or under each path was registered, and is gated.
type Nested interface {
	// Children returns the key paths exactly one segment below key.
	Children(ctx context.Context, key Key) []Key
	// Descendants returns every key path below key.
	Descendants(ctx context.Context, key Key) []Key
	// NodeAt says whether key holds an entry, is a branch, or is absent.
	NodeAt(ctx context.Context, key Key) Node
}

// Registrar fills a registry, as wiring: where one program's entries come from.
type Registrar[T any] interface {
	// Fill registers the registrar's entries into r.
	Fill(ctx context.Context, r Registry[T]) error
	// Source says where the entries come from, for a reader.
	Source() string
}

// Filled is a registry that registrars fill.
type Filled[T any] interface {
	// Attach records registrar and lets it fill the registry now, eagerly. An explicit registration made later
	// supersedes a registrar's entry by order alone, with no precedence rule. There is no lazy fill: it would
	// reverse that order.
	Attach(ctx context.Context, registrar Registrar[T]) error
	// Registrars returns every attached registrar, in attachment order.
	Registrars() []Registrar[T]
}

// Laddered declares the tiers something resolves through, outermost first: the tier consulted first, whose entries
// shadow the tiers after it. It is a declaration for readers and audits; nothing in this package climbs it, and
// resolving through the tiers is the declarer's.
//
// Declaring it does not make a registry: a registry that is itself a ladder implements both, and a ladder over
// registries it does not own (a ladder.Ladder) implements Laddered alone.
type Laddered interface {
	Rungs() []string
}

// Tiers is a Laddered declaration to embed beside a BasicRegistry:
//
//	type Resources struct {
//		registry.BasicRegistry[Resource]
//		registry.Tiers
//	}
//
//	r := &Resources{Tiers: registry.Tiers{"tenant", "host", "package"}}
type Tiers []string

// Rungs implements Laddered.
func (t Tiers) Rungs() []string { return append([]string(nil), t...) }

func joinSegments(segments []string) string { return strings.Join(segments, Separator) }
