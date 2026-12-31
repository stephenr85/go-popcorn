# Conformance corpus

`registry-key.json` is copied unchanged from php-popcorn
(`github.com/stephenr85/php-popcorn`, `tests/Fixtures/conformance/registry-key.json`) at commit
`bcf160fb3bc569bd496f00b3b6da0060f97cb1cd`; the file last changed there in
`72e2c0fb1870ed4e7d8eacbea2a1ba5645f07acf`.

It is data shared by every runtime of the key grammar, so it is copied, never edited here. When php-popcorn changes
it, copy it again and name the new commit above.

`key_test.go` drives `grammar`, `equality` and `hierarchy`; `capabilities_test.go` drives `routing` through
`RegistryIndex.RouteTo`.
