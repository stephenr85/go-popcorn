// Package invocable names capabilities that take a map and return a map, with the transport chosen elsewhere.
//
// An Invocable is a value like any other: it registers in a registry.Registry[Invocable] and resolves by key. A
// Binding is the seam between a name and the Invocable that answers it, so a host can supply another transport
// later. This package ships only LocalInvocable, which calls a Go function in the same process.
package invocable

import (
	"context"

	"github.com/stephenr85/go-popcorn/registry"
)

// Invocable is a named capability: a map in and a map out.
type Invocable interface {
	// Name is the key the invocable is known by.
	Name() registry.Key
	// Invoke runs the capability. It honours ctx: a cancelled ctx ends it with ctx's error.
	Invoke(ctx context.Context, in map[string]any) (map[string]any, error)
}

// Func is the Go function a LocalInvocable wraps.
type Func func(ctx context.Context, in map[string]any) (map[string]any, error)

// LocalInvocable is an Invocable that calls a Go function in this process.
type LocalInvocable struct {
	name registry.Key
	fn   Func
}

var _ Invocable = (*LocalInvocable)(nil)

// Local returns an Invocable named name that calls fn.
func Local(name registry.Key, fn Func) *LocalInvocable {
	return &LocalInvocable{name: name, fn: fn}
}

// Name implements Invocable.
func (l *LocalInvocable) Name() registry.Key { return l.name }

// Invoke implements Invocable. It does not call the function when ctx is already done, and it passes ctx to the
// function otherwise; the function's error is returned unchanged.
func (l *LocalInvocable) Invoke(ctx context.Context, in map[string]any) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return l.fn(ctx, in)
}

// Binding maps a name to the Invocable that answers it. A registry of invocables is one binding (Registered); a
// host may supply another, for another transport.
type Binding interface {
	Bind(ctx context.Context, name registry.Key) (Invocable, error)
}

// BindingFunc makes a Binding of a function.
type BindingFunc func(ctx context.Context, name registry.Key) (Invocable, error)

// Bind implements Binding.
func (f BindingFunc) Bind(ctx context.Context, name registry.Key) (Invocable, error) {
	return f(ctx, name)
}

// Registered returns the Binding that resolves a name in r. A name r does not hold returns r's error, which
// errors.Is matches to registry.ErrNotFound.
func Registered(r registry.Registry[Invocable]) Binding {
	return BindingFunc(r.Resolve)
}

// Invoke binds name through b and invokes what it binds.
func Invoke(ctx context.Context, b Binding, name registry.Key, in map[string]any) (map[string]any, error) {
	inv, err := b.Bind(ctx, name)
	if err != nil {
		return nil, err
	}

	return inv.Invoke(ctx, in)
}
