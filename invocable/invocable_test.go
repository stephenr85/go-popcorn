package invocable_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stephenr85/go-popcorn/invocable"
	"github.com/stephenr85/go-popcorn/registry"
)

var bg = context.Background()

func double(_ context.Context, in map[string]any) (map[string]any, error) {
	return map[string]any{"n": in["n"].(int) * 2}, nil
}

func newRegistry(t *testing.T, invs ...invocable.Invocable) *registry.BasicRegistry[invocable.Invocable] {
	t.Helper()

	r := registry.NewBasicRegistry[invocable.Invocable](registry.Reject)
	for _, inv := range invs {
		if err := r.Register(bg, inv.Name(), inv); err != nil {
			t.Fatal(err)
		}
	}

	return r
}

func TestLocalRegisteredAndInvokedByKey(t *testing.T) {
	name := registry.MustParseKey("math.double")
	r := newRegistry(t, invocable.Local(name, double))

	inv, err := r.Resolve(bg, name)
	if err != nil {
		t.Fatal(err)
	}

	if inv.Name() != name {
		t.Fatalf("Name = %q", inv.Name())
	}

	out, err := inv.Invoke(bg, map[string]any{"n": 21})
	if err != nil || out["n"] != 42 {
		t.Fatalf("Invoke = %v, %v", out, err)
	}

	out, err = invocable.Invoke(bg, invocable.Registered(r), name, map[string]any{"n": 4})
	if err != nil || out["n"] != 8 {
		t.Fatalf("Invoke through the binding = %v, %v", out, err)
	}
}

func TestUnboundNameIsNotFound(t *testing.T) {
	b := invocable.Registered(newRegistry(t))

	if _, err := invocable.Invoke(bg, b, registry.MustParseKey("math.nothing"), nil); !errors.Is(err, registry.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
}

func TestErrorReturnedThrough(t *testing.T) {
	boom := errors.New("boom")
	name := registry.MustParseKey("fails")
	inv := invocable.Local(name, func(context.Context, map[string]any) (map[string]any, error) { return nil, boom })

	if _, err := invocable.Invoke(bg, invocable.Registered(newRegistry(t, inv)), name, nil); err != boom {
		t.Fatalf("err = %v; want boom unchanged", err)
	}
}

func TestCancellationPassedThrough(t *testing.T) {
	started := make(chan struct{})
	name := registry.MustParseKey("waits")
	inv := invocable.Local(name, func(ctx context.Context, _ map[string]any) (map[string]any, error) {
		close(started)
		<-ctx.Done()

		return nil, ctx.Err()
	})

	ctx, cancel := context.WithCancel(bg)
	done := make(chan error, 1)

	go func() {
		_, err := inv.Invoke(ctx, nil)
		done <- err
	}()

	<-started
	cancel()

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v; want context.Canceled", err)
	}

	// An already-cancelled ctx does not call the function at all.
	called := false
	never := invocable.Local(name, func(context.Context, map[string]any) (map[string]any, error) {
		called = true

		return nil, nil
	})

	if _, err := never.Invoke(ctx, nil); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("err = %v, called = %v", err, called)
	}
}

func TestHostSuppliesAnotherBinding(t *testing.T) {
	name := registry.MustParseKey("remote.echo")
	var asked registry.Key

	host := invocable.BindingFunc(func(_ context.Context, n registry.Key) (invocable.Invocable, error) {
		asked = n

		return invocable.Local(n, func(_ context.Context, in map[string]any) (map[string]any, error) { return in, nil }), nil
	})

	out, err := invocable.Invoke(bg, host, name, map[string]any{"x": 1})
	if err != nil || out["x"] != 1 || asked != name {
		t.Fatalf("out = %v, err = %v, asked = %q", out, err, asked)
	}
}
