# Security

## Reporting a vulnerability

Please report suspected security vulnerabilities privately through GitHub's
private vulnerability reporting on the repository's **Security** tab. Do not
open a public issue for an unresolved vulnerability.

Include the affected API, a minimal reproduction, the required database and
driver configuration, and any known limitations of the proposed mitigation.

## MySQL legacy character sets

MySQL's lexer interprets SQL text using the session's `character_set_client`.
When that character set is one of `big5`, `sjis`, `gbk`, `cp932`, or
`gb18030`, an ASCII backslash or backtick supplied as part of escaping can be
consumed as the trailing byte of a multibyte character. This can break out of
the string or identifier context for `Flavor.Interpolate` and `Flavor.Quote`.

Modern MySQL configurations typically use `utf8mb4` or a single-byte character
set and are not affected by this mechanism. The risk requires all of the
following:

- the connection uses one of the legacy multibyte character sets above;
- an application passes attacker-influenced data to `Flavor.Interpolate`
  instead of using driver parameter binding, or passes attacker-influenced
  identifiers to `Flavor.Quote`.

Attacker control of the SQL driver or `SET NAMES` is not required when the
deployment itself selects an affected character set.

## Recommended baseline

- Use driver placeholders and parameter binding for values. Treat
  `Interpolate` as a compatibility fallback, not as equivalent to native
  parameter binding.
- Do not construct table or column identifiers directly from untrusted input;
  map user choices to an allowlist of trusted identifiers.
- Explicitly configure the connection character set to `utf8mb4` when
  possible, and verify `character_set_client` matches the application's
  assumption.

## Opt-in hardening

For applications that must support one of the legacy character sets, the
default MySQL and Doris behavior is intentionally unchanged for backwards
compatibility. A hardened flavor can be created during initialization:

```go
hardenedMySQL := sqlbuilder.MySQL.Derive(func(c *sqlbuilder.FlavorConfig) {
    c.Name = "HardenedMySQL"
    c.QuoteRejectUnsafeMultibyte = true
    c.String = sqlbuilder.SafeBackslashString
})
```

`QuoteRejectUnsafeMultibyte` rejects an identifier only when it contains both
non-ASCII bytes and a backslash or configured quote delimiter. Ordinary CJK
identifiers without those bytes remain unchanged. `Quote` returns an empty
string for a rejected identifier; use `QuoteChecked` to receive
`ErrUnsafeIdentifier`.

`SafeBackslashString` hardens interpolation against multibyte boundaries while
preserving ordinary ASCII output. It may close and reopen adjacent string
literals around escapes that follow non-ASCII bytes.

## Limitations

The opt-in quote policy targets delimiter and escape breakout. It does not
provide a charset-independent guarantee that an arbitrary non-ASCII identifier
is interpreted as the same identifier under every legacy character set. A
non-ASCII name can potentially place a closing backtick inside a multibyte
character. High-risk applications that accept non-ASCII identifiers should
combine the opt-in options with an identifier allowlist or require `utf8mb4`.

`SafeBackslashString` assumes MySQL's default backslash escape mode. It is not
a general escape mechanism for `NO_BACKSLASH_ESCAPES` or unrelated SQL syntax
settings.

See [README.md](README.md) for the general API documentation.
