# laravel-go-sepa-xml

Independent Go implementation of the behaviour of `digitick/sepa-xml` for generating ISO 20022 SEPA XML credit transfer and direct debit files.

Use `github.com/bowerbird-si/laravel-go-sepa-xml` directly with only the Go standard library, or add the `laravelsepaxml` subpackage to configure defaults and XML download responses in Laravel for Go.

| If you want to... | Read |
| --- | --- |
| Install the package and generate your first SEPA XML file | [Getting started](getting-started.md) |
| Pick a `pain.001` or `pain.008` version, bank profile, or validation mode | [Formats and validation](formats-and-validation.md) |
| Build multi-batch payouts, direct debit amendments, or Laravel routes | [Cookbook](cookbook.md) |
| Move from PHP `digitick/sepa-xml` and review every deliberate difference | [Migrating from PHP](migrating-from-php.md) |
| Diagnose validation errors, schema mismatches, or builder state errors | [Troubleshooting](troubleshooting.md) |
| Review sanitisation boundaries, resource limits, and error privacy | [Security](security.md) |

Community package, not affiliated with Laravel.
