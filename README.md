# go-popcorn

A framework-free registry kernel for Go, the Go counterpart of
[php-popcorn](https://github.com/stephenr85/php-popcorn): keys, typed registries, a registry of registries,
ladders of rungs with confidence, and invocables.

It is written the Go way (generics, `context.Context`, errors, construction owned by the program) rather than
ported line for line. Its scope is recorded in whiffletree-ecosystem's
`.scratch/stephenr85/whiffletree/schema-ladders/recommendations.md`, recommendation P.

## Packages

- `registry`: keys (`ParseKey`, `TryParseKey`), the typed `Registry[T]` interface, `BasicRegistry[T]` to embed, and
  `OnKeyDuplicate` (`Supersede`, `Reject`, `Admit`), with sentinel errors checked by `errors.Is`. The key grammar is
  proven against php-popcorn's conformance corpus, copied into `registry/testdata/conformance/`.

The registry index, the ladder and invocables are still to come.
