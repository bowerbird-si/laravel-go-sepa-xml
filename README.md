# laravel-go-sepa-xml

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-sepa-xml/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-sepa-xml/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-sepa-xml/blob/main/docs/index.md) [![PHP parity: partial](https://img.shields.io/badge/parity-partial%20%C2%B7%2085%20fixtures-yellow?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Independent Go implementation of the behaviour of [`digitick/sepa-xml`](https://github.com/php-sepa-xml/php-sepa-xml): generate ISO 20022 SEPA XML credit transfer and direct debit files.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-sepa-xml
```

```go
package sepaxml_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-sepa-xml"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(sepaxml.Version != "")
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml) 3.2.0 (commit `1b876013bee9`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| partial | 37 | 0 | 0 | 37 | 85 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-sepa-xml/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

None yet. Every deliberate difference is listed here, with its reason.

## Provenance

This package is an independent implementation of the behaviour of
[digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml), which is licensed under LGPL-3.0-or-later. It was written from
public specifications and from the observed behaviour of the PHP package, and contains no code from it.
The parity fixtures are outputs recorded by running the PHP package.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-sepa-xml/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-sepa-xml` | none | — | — | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
2 tests · 85 PHP fixtures (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Follows the behaviour of [digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml); see [Provenance](#provenance).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
