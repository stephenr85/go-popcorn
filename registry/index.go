package registry

import "context"

// RegistryIndex is the registry of registries: each owner registers its registry under the root key of the keyspace
// it owns. The program builds it; there is no global index.
//
// It is a BasicRegistry of Index values under Supersede, so a second registry at a root takes the first one's place
// and the displaced one stays readable through Superseded, rather than failing the program at start. It is gated,
// forgettable and nested like any BasicRegistry, and it is itself an Index.
type RegistryIndex struct {
	BasicRegistry[Index]
}

// NewRegistryIndex returns an empty index.
func NewRegistryIndex(opts ...Option) *RegistryIndex {
	o := options{name: "registry index"}
	for _, opt := range opts {
		opt(&o)
	}

	x := &RegistryIndex{}
	x.onDuplicate, x.name, x.authorizer = Supersede, o.name, o.authorizer

	return x
}

// RouteTo returns the registry that owns key and the root it is registered under: the longest root at or above
// key, segment-wise. The root key routes to the index itself, and nothing else does: a key no root claims answers
// false, never the index. A claiming root the gate hides answers false too, rather than a shallower root.
func (x *RegistryIndex) RouteTo(ctx context.Context, key Key) (Key, Index, bool) {
	if key.IsRoot() {
		return Key{}, x, true
	}

	var best record[Index]

	found := false

	// Every root, hidden or not, competes, so that hiding a deeper root never hands its keys to a shallower one.
	for _, rec := range x.visible(ctx, Key{}, false) {
		if key.isAtOrUnder(rec.key) && (!found || rec.key.Len() > best.key.Len()) {
			best, found = rec, true
		}
	}

	if !found {
		return Key{}, nil, false
	}

	registry, ok, err := x.TryResolve(ctx, best.key)
	if err != nil || !ok {
		return Key{}, nil, false
	}

	return best.key, registry, true
}
