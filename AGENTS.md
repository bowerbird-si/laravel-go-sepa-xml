# laravel-go-sepa-xml

Independent Go implementation of the behaviour of digitick/sepa-xml: generate ISO 20022 SEPA XML credit transfer and direct debit files.

This package follows the bowerbird-si [package standards](https://github.com/bowerbird-si/package-kit/blob/8d1719ee1612d41561656d1bdb8b1aab4ecc51ed/STANDARDS.md)
at the kit commit pinned in `kit.toml`. The skills in `.agents/skills/` teach the workflows; read the
matching one before you start:

| Task | Skill |
| --- | --- |
| Port an ability, build order, tandem ports | `port-package` |
| Conformance cases, fixtures, `parity.toml` | `php-parity` |
| A new release of digitick/sepa-xml | `track-upstream` |
| `docs/` | `package-docs` |
| The README, badges, claims | `readme` |
| Version bumps, changelog, deprecations | `versioning` |
| Releases | `release-package` |
| Review before a release | `review-port` |
| Kit upgrades | `adopt-kit` |
| Outside issues and pull requests | `triage-contributions` |
| Framework gaps | `upstream-contribution` |

## Rules

- `scripts/kit ci` passes before every pull request.
- Every public item has a doc comment naming the PHP equivalent, with an example.
- PHP is the oracle. The fixtures belong to the port named in `parity.toml` `[fixtures] source`: copy them
  with `scripts/kit parity sync`, never edit them, and keep the owner's ability ids.
- This is an independent implementation: digitick/sepa-xml is LGPL-3.0-or-later-licensed. Implementers never
  read or translate its source or tests; work from `design/SPEC.md`, the public specifications, its
  documentation and the fixtures. See "Independent implementations" in the `port-package` skill.
- Vendored skills in `.agents/skills/` are never edited here; `kit upgrade` replaces them.
- No telemetry, no network calls the package's purpose doesn't need.
- Maintainers' commits and pull requests carry no AI attribution: no `Co-Authored-By:` trailer naming an AI
  tool and no "Generated with …" line. `.claude/settings.json` turns Claude Code's off, and `oss-check` fails
  such a commit when its Git author name is `Bowerbird SI`. Outside contributions are welcome however they
  were written. When merging one, a maintainer may remove AI attribution from a message, keeping the original
  author and every human co-author trailer.

## Layout

| Path | What |
| --- | --- |
| `*.go` | The package `sepaxml` |
| `docs/` | User documentation, published on oss.bowerbird.si |
| `design/` | Specs, decisions, threat model |
| `testdata/conformance/` | The shared PHP fixtures, copied from their owner |
| `parity.toml` | The coverage matrix |
| `kit.toml` | The kit pin and settings |
