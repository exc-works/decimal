# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.10.1] - 2026-12-15

### Changed

- Faster `NewFromString` parsing for short decimals and long digit sequences.
  Large positive exponents can reuse the parsed coefficient when promoting
  it to a big integer.
- Faster decimal text formatting for common amounts and prices. JSON strings
  for small values use less memory, and formatting large fractional values
  no longer requires division to remove trailing zeros.

## [0.10.0] - 2026-12-10

### Changed

- Decimal numeric validators treat an uninitialized `Decimal{}` as zero at
  scale 0, including when checking inclusive ranges.
- Accelerated decimal text parsing and reduced allocations for common
  operations with large coefficients.
- Expanded correctness coverage across coefficient representations and codecs.
  CI now enforces separate 97.0% BSON-enabled coverage floors for the full
  and unit suites, runs fuzz tests on amd64, and runs unit tests on 386.

### Added

- Added reproducible cross-library [benchmarks](docs/comparison-benchmarks.md)
  for money, inline 128-bit values, large coefficients, and repeating division.

### Fixed

- `Remainder` avoids allocating a power of ten for heap-backed decimals when
  the scale guarantees a zero integer part.

## [0.9.0] - 2026-12-09

### Changed

- Implemented Small Value Optimization (SVO) for `Decimal` using a 32-byte
  immutable layout on 64-bit platforms. The magnitude of the unscaled
  coefficient is stored inline up to `2^128 - 1`. Larger coefficients use
  `*big.Int`, and results that fit again return to the inline representation.
- Added fast paths (128-bit and intermediate 256-bit
  arithmetic via `math/bits` and precomputed powers of 10) for core
  constructors (`New`, `NewFromInt`, `NewFromInt64`, `NewFromUint64`,
  `NewWithPrec`, `NewWithAppendPrec`, `NewFromUintWithAppendPrec`,
  `NewFromString`), comparisons and predicates (`Cmp`, `Equal`, `GT`, `GTE`,
  `LT`, `LTE`, `Sign`, `IsZero`, `IsInteger`, `Int64`, `Uint64`, `Abs`, `Neg`,
  `Min`, `Max`, `Clone`), arithmetic and rounding (`Add`, `Sub`, `SafeAdd`,
  `SafeSub`, `AddRaw`, `SubRaw`, `MulExact`, `Mul`, `MulDown`, `MulWithPrec`,
  `QuoWithPrec`, `Quo`, `QuoDown`, `QuoRem`, `Mod`, `Rescale`, `RescaleDown`,
  `RoundWithPrec`, `FloorWithPrec`, `CeilWithPrec`, `TruncateWithPrec`,
  `Shift`, `StripTrailingZeros`, `SignificantFigures`), and text/binary codecs
  (`AppendText`, `AppendTextWithTrailingZeros`, `String`,
  `StringWithTrailingZeros`, `MarshalJSON`, `MarshalBinary`, `UnmarshalBinary`),
  preserving the public method signatures, numerical contract, and wire formats.
  Allocation tests cover representative inline inputs. Methods that return a
  string or a new byte slice may still allocate for the output.
- Go's `==` and `map[Decimal]` keys use Go equality and can behave differently
  with the new representation. For example, two independently constructed
  `New(1)` values now compare equal with `==`. Use `Equal` or `Cmp` to
  compare numerical values.

### Added

- Added reference-oracle equivalence tests, 64-bit/128-bit boundary matrices,
  zero-allocation assertions, fuzz targets (`FuzzU128AndU256Ops`,
  `FuzzSVOArithmeticEquivalence`, `FuzzSVOStringAndBinaryEquivalence`), and
  hot-path benchmarks including a perpetual margin calculation expression.

## [0.8.1] - 2026-11-30

### Fixed

- Fixed a panic in `SignificantFigures` when a fraction with leading zeros
  after the decimal point was given a figure count near `math.MaxInt`.
- Fixed goccy/go-yaml decoding of explicitly tagged strings and floats and
  of literal and folded blocks containing decimal text.
- Fixed translations for decimal validation rules used through validator aliases.
- Corrected the allocation documentation for `AppendText`.

### Changed

- Reused coefficient digits for default scientific `%g` and `%G` formatting
  and simplified `CeilWithPrec` to perform a single rescaling operation.

## [0.8.0] - 2026-11-02

This release changes observable numerical and encoding behavior. Review the
[upgrade guide](docs/numeric-contract-migration.md) before updating from v0.7.0;
a [Chinese guide](docs/upgrade-v0.8.0.zh.md) is also available.
The [release notes](docs/releases/v0.8.0.md#languages) cover all 12 guide languages.

### Added
- `MulWithPrec` rounds the exact product once at an explicitly requested scale,
  without requiring a `MulExact` intermediate.
- A maintainer-approved numerical contract, migration notes, independent exact
  rational/midpoint certificates, a versioned must-succeed corpus, and bounded
  arithmetic/root fuzzing. CI runs strict correctness checks on amd64 and 386.

### Changed
- Default Sqrt, ApproxRoot, Ln, Log2, Log10, and Exp precision is now
  `max(input scale, 20)` decimal places. Log2 previously kept only input scale;
  the other defaults used a minimum of 30. Explicit WithPrec methods retain
  their requested scale.
- Negative integer powers now use HalfEven, matching positive powers, while
  retaining input scale. For example, `3.00^-1` is now `0.33`, and `2^-1`
  rounds to zero at scale 0. `0^0=1` is unchanged.
- Equal-valued instance Max/Min return the receiver's representation, matching
  the first-operand rule of package Max/Min.

### Fixed
- Decoder errors preserve all receiver state, including IsNil and Valid, and
  consistently wrap ErrUnmarshal while retaining underlying error identities.
- A valid NullDecimal containing an uninitialized Decimal encodes as numerical
  zero in JSON/XML/BSON, consistently with Valid and the other encodings.
- Binary decoding checks its unsigned encoded precision before conversion to
  native int, preventing signed wrap on 32-bit platforms.
- Guides now distinguish format-specific null/empty behavior and list all
  existing error sentinels, including ErrNoConvergence, without extending
  programmer-error panic classification.
- High-degree roots refine an exact leading-bit bound before Newton iteration,
  avoiding false iteration exhaustion on ordinary inputs such as the 500th
  root of two at 50 decimal places.
- General formatting chooses notation after rounding, including exponent carries.
- Trailing-zero normalization bounds its search by coefficient size and avoids
  midpoint overflow at extreme scales.
- Validator translation registration checks nil arguments before accessing
  the translator's locale and returns ErrInvalidArgument consistently.
- Numeric panics for divide-by-zero, invalid precision, arithmetic overflow,
  and RoundUnnecessary now expose the corresponding sentinel errors. Their
  payload type changes from string to error; use errors.Is after recovery.
  Conversion methods retain their existing boolean status contracts.
- Check multiplication and shift precision arithmetic before native integer
  overflow, so extreme scales cannot wrap into an invalid representation.
- Logarithms and exponentials now certify final HalfEven rounding using
  outward-rounded intervals and explicit series tail bounds. Working
  precision, constants, and iteration counts scale with the request; exhausted
  budgets return ErrNoConvergence instead of inaccurate success values.
- Corrected Log2 rounding at small input scales and replaced two legacy test
  expectations that encoded last-place errors. Added Log2WithPrec for explicit
  target precision and error handling.
- Negative integer powers retain the exact denominator until final rounding
  and handle `MinInt64` without signed overflow or infinite recursion.
- Roots use exact integer roots and midpoint comparisons, fixing HalfEven
  rounding of exact ties and false convergence failures on ordinary inputs.
- YAML decoding preserves scalar numeric text for both Decimal and
  NullDecimal instead of silently passing it through binary floating point.
- Preserve YAML numeric syntax in yaml.v2/v3's text hook, including octal
  interpretation, base prefixes, underscores, and omitted fractional zeros.
  Keep quoted and explicitly string-tagged scalars as decimal strings.
- Binary encoding rejects unsupported scales before conversion to uint32;
  decoding malformed coefficients preserves the receiver and wraps ErrUnmarshal.
- `QuoWithPrec` now rounds the exact division directly to the requested
  precision, avoiding incorrect results caused by rounding twice (for example,
  `16.0 / 11` at precision 0 with `RoundHalfEven` now returns `1`, not `2`).
- Root calculations start from an input-magnitude-based upper bound, allowing
  large and small inputs such as `sqrt(1e200)` to converge within the iteration
  budget. Exhausting that budget now returns an error wrapping the new
  `ErrNoConvergence` sentinel instead of silently returning an inaccurate value.
- Decimal parsing rejects repeated mantissa or exponent signs instead of
  silently accepting inputs such as `--1` and `1e--2`.
- `Rescale`, `SignificantFigures`, and `NewFromBigRatWithPrec` reject invalid
  rounding modes even on zero, exact, and unchanged-precision fast paths.
- CI and release checks include the optional BSON build and the separate
  mapstructure integration module. CI also checks their race builds and vet
  results, with cache keys covering both modules.
- Corrected the dependency documentation: disabling BSON excludes the MongoDB
  driver from compiled dependencies, but validator dependencies remain.
- Documented project-local build caches and a fresh-cache retry for race
  toolchain build failures; CI uses a runner-local build cache.
- Configure workflow caches in a runner step instead of using the unavailable
  `runner` context in job-level `env`. CI now validates both workflows with
  actionlint, including expression context availability.

### Performance
- Avoid unused quotient/remainder results in integer inspection and formatting.
  Integer IsInteger/Int64/Uint64 queries at scale zero allocate no memory, and
  tiny-value inspection avoids constructing powers of ten from enormous scales.
- Bypass rational construction for integer floating conversions, preserving
  target-format rounding and exactness flags. Reuse owned buffers in rounded
  rational construction and bypass factorization for exact integer rationals.
- Unify Rescale rounding with signed quotient/remainder arithmetic, remove
  duplicate sign-recursion and tie handling, and reuse owned SignificantFigures
  results. [Allocation benchmarks](docs/allocation-benchmarks.md) document the
  measured changes without introducing shared mutable scratch or new caches.
- Use directed shifts for binary interval scales, select logarithm reduction
  direction using bounded integer work estimates instead of unconditionally
  inverting inputs below one, and certify more negative exponentials
  as zero before allocating positive-exponential intermediates.
- Multiply and divide coefficients directly at the final scale, short-circuit
  comparisons by sign and magnitude bounds, and batch rational denominator
  factorization instead of repeatedly dividing one factor at a time.
- Scientific formatting derives exponents directly from coefficients without
  expanding leading fractional zeros.
- Separate interval primitives, logarithms, exponentials, and the shared
  precision driver. Document Ziv's enclosure/round/refine strategy and its
  resource budget; encapsulate reusable rounding scratch without changing
  the precision or rounding contracts.
- Reuse scratch integers and interval buffers throughout logarithm and
  exponential series and precision refinement. Normalize logarithm inputs
  once per calculation and share ln(2) bounds within each precision attempt.
  Operand immutability and independently owned result bounds are preserved.

## [0.7.0] - 2026-06-02

### Removed
- Removed deprecated `Decimal.Mul2()` and the gogo-protobuf custom type
  compatibility methods `Decimal.Marshal()`, `Decimal.MarshalTo([]byte)`,
  `(*Decimal).Unmarshal([]byte)`, and `Decimal.Size()`. Use
  `Decimal.MulExact()` and `MarshalBinary()` / `UnmarshalBinary()` instead.

## [0.6.0] - 2026-05-06

### Added
- `(Decimal).AppendText(b []byte) ([]byte, error)` and
  `(Decimal).AppendTextWithTrailingZeros(b []byte) ([]byte, error)`: append the
  canonical decimal text to `b` without an intermediate `string` allocation.
  Intended for hot paths that build their own byte buffer (proto wire field
  setters, custom JSON, log builders). Returned error is always nil.
  - `AppendText` satisfies the Go 1.24 `encoding.TextAppender` interface.

### Changed
- `MarshalJSON` rewritten to append `"…"` directly via the new internal
  `appendString` helper, bypassing the prior `String() + json.Marshal(string)`
  round-trip. Microbench (Apple M5 Max, BENCHTIME=2s × 3):
    - integer / decimal-with-prec: 100-110 ns / 4 allocs → 60-65 ns / 2 allocs
    - negative: 127 ns / 5 allocs → 77 ns / 2 allocs
    - trailing-zeros: 118 ns / 6 allocs → 87 ns / 4 allocs
- `MarshalText` now delegates to `AppendText`, dropping the prior
  `[]byte(d.String())` double-copy (string materialized inside `String`, then
  copied to a `[]byte` for the return).
- `String` and `StringWithTrailingZeros` now share the same `appendString`
  workhorse and use a 48-byte stack scratch to skip one slice grow; behavior
  is identical, allocation count is the same or one lower (negative path).

## [0.5.0] - 2026-04-28

### Fixed
- `MostSignificantBit(*big.Int)` no longer mutates its argument. Previously
  the binary-search loop right-shifted into the input via `x.Rsh(x, ...)`,
  silently corrupting the caller's `*big.Int`. The implementation is now a
  one-liner backed by `(*big.Int).BitLen`.
- `Quo` now panics on an invalid `RoundingMode` even when the division is
  exact, matching its godoc. Previously the exact-division fast path
  returned without validating the mode.

### Changed
- **Behavior, edge cases only**: `Quo`'s halfway-rounding decision is now
  driven by the exact remainder versus the divisor, rather than the prior
  approach of scaling the numerator by `10^(2·maxPrec)` and rounding the
  oversized intermediate. Results are unchanged for the vast majority of
  inputs; for inputs whose true tail straddled the halfway point in a
  digit beyond what the prior scaling preserved, the rounded last digit
  may differ by one ulp (the new result is the mathematically correct one).

### Security
- `NewFromString` rejects parsed precisions whose magnitude exceeds
  `1<<17` (e.g. `"1e2000000000"`), preventing pathological inputs from
  triggering a `10^|precision|` `big.Int` allocation. The same cap is
  applied to `UnmarshalBinary`, which previously stored an attacker-supplied
  `uint32` precision verbatim and only failed lazily on first arithmetic.

### Performance
- `Quo` now performs a single `Mul` plus `QuoRem` (using the exact integer
  remainder for rounding) instead of two `Mul`s, a `Quo`, and a follow-up
  rounding division. Microbenchmarks show ~30–60% latency and ~30–70%
  allocation reductions across the `Quo` matrix; downstream `Log2` /
  `Ln` / `Log10` / `Exp` / `Sqrt` benefit transitively.
- `BigRat`, `Float64`, and `Float32` no longer wrap the cached precision
  multiplier in a redundant `new(big.Int).Set(...)`. `big.Rat.SetFrac`
  already copies its inputs internally, so the wrapper produced one extra
  heap allocation per call with no safety benefit.
- `Ln` / `LnWithPrec` parse the `ln2` constant once at package init
  (`ln2Decimal`) instead of re-parsing the literal on every call.

### Internal
- New shared helper `applyDivisionRounding(quo, rem, divisor, mode)` in
  `round.go` consolidates the integer-division rounding logic; both `Quo`
  and `NewFromBigRatWithPrec` now route through it. Rounding for `Quo`
  also correctly handles a negative divisor.
- New `validateRoundingMode(mode)` helper in `round.go` enforces the
  invalid-mode panic from public entry points whose fast paths bypass
  `applyDivisionRounding`.
- Minor cleanups: `big.NewInt(0).SetInt64(root)` → `big.NewInt(root)` in
  `ApproxRootWithPrec`; dead `strings.Repeat("0", 0)` removed from
  `roundSignificand`; unused `twoInt` package var removed.

## [0.4.0] - 2026-04-27

### Added
- `DecodeHook()` — mapstructure-compatible config decoder hook for viper,
  koanf, confita, cleanenv, and any other mapstructure-based loader.
  Decodes non-string scalar config values (`int` / `uint` / `float` /
  `json.Number` / `[]byte` / `nil`) into `Decimal` and `NullDecimal`,
  with `bool` and non-finite floats explicitly rejected via `ErrUnmarshal`.
  Designed to compose with `mapstructure.TextUnmarshallerHookFunc()`,
  which already covers the string path through `Decimal.UnmarshalText`.
  The hook lives in the main module and pulls in **no** viper or
  mapstructure dependencies; real end-to-end viper round-trip tests
  (YAML / JSON / TOML, plus the `ComposeDecodeHookFunc` interop case)
  live in an isolated sub-module at `integration/mapstructure/` so the
  main module's dependency surface is unchanged.
- New "Config Decoding (viper / mapstructure)" chapter in all 12
  multilingual user guides (en/zh/zh-Hant/ja/ko/fr/es/de/pt-BR/ru/ar/hi),
  with a byte-for-byte identical Go example across languages.

## [0.3.0] - 2026-04-21

### Added
- Sentinel errors for programmatic handling via `errors.Is`: `ErrOverflow`,
  `ErrDivideByZero`, `ErrInvalidPrecision`, `ErrInvalidFormat`, `ErrNegativeRoot`,
  `ErrInvalidRoot`, `ErrInvalidLog`, `ErrRoundUnnecessary`, `ErrUnmarshal`,
  `ErrInvalidArgument`.
- `SqrtWithPrec(prec)` and `ApproxRootWithPrec(root, prec)` for explicit
  precision control, mirroring `Log10WithPrec`/`LnWithPrec`/`ExpWithPrec`.
- `NullDecimal` — nullable Decimal wrapper implementing `sql.Scanner`,
  `driver.Valuer`, JSON/YAML/Text/XML/BSON marshalers, and gin `UnmarshalParam`.
- New arbitrary-precision math functions: `Log10`/`Log10WithPrec`,
  `Ln`/`LnWithPrec`, `Exp`/`ExpWithPrec`.
- `fmt.Formatter` implementation on `Decimal` supporting `%v`/`%s`/`%q`/`%d`/`%f`/`%e`/`%g`/`%b`
  with width, precision, and flag handling. `%d` honors the precision flag
  (`%.4d` pads with leading zeros, matching `fmt` stdlib); `%d` on a
  non-integer Decimal produces the `%!d(decimal.Decimal=<value>)` error
  marker instead of silently truncating; `%b` honors the `+` and ` ` sign
  flags consistent with `fmt`'s treatment of floats.
- `Decimal.Clone()` and package-level `NewFromDecimal(Decimal)` deep-copy constructor.
- `Decimal.FormatWithSeparators(thousands, decimal rune)` for locale-aware display.
- XML serialization on `Decimal` and `NullDecimal`: `MarshalXML` /
  `UnmarshalXML` / `MarshalXMLAttr` / `UnmarshalXMLAttr`.
- Optional BSON serialization (opt-in via `-tags bson`) through
  `go.mongodb.org/mongo-driver/v2/bson` on both `Decimal` and `NullDecimal`
  (supports String, Double, Int32, Int64, Decimal128, Null). Keeps the core
  module free of MongoDB dependency for users that do not need BSON.
- Six new validator tags: `decimal_ne`, `decimal_between`, `decimal_positive`,
  `decimal_negative`, `decimal_nonzero`, `decimal_max_precision`. The
  `decimal_max_precision` tag checks **decimal places (scale)**, not total
  significant digits; `decimal_between` now also validates that `min <= max`
  at registration-time.
- Validator translations expanded to all 13 locales matching user-guide coverage:
  en/zh/zh-Hant/ja/ko/fr/es/de/pt/pt-BR/ru/ar/hi.
- Thread-safety guarantees documented in `doc.go`; concurrent read tests
  verified under `-race`, including defensive-copy regression tests for
  `BigInt()` / `BigRat()`.
- `TestMathConstantsSanity` verifies the hard-coded 70-digit `ln2Literal`
  against independently computed cross-checks, preventing silent drift in
  `Log10` / `Ln` / `Exp`.

### Changed
- Existing `fmt.Errorf` returns in `decimal.go` and `marshal.go` (and the new
  `marshal_bson.go` / `marshal_xml.go`) now wrap the new sentinel errors
  for `errors.Is` compatibility on every failure path.
- **Breaking**: `Sqrt()` and `ApproxRoot()` now auto-bump the output precision
  to `max(d.Precision(), 30)`, consistent with `Log10`/`Ln`/`Exp`. Previously,
  integer receivers (e.g. `decimal.New(4).Sqrt()`) returned poor low-precision
  approximations such as `"1"`; they now return the correct value. Callers
  that need the old behavior can use `SqrtWithPrec(d.Precision())` or
  `ApproxRootWithPrec(root, d.Precision())`. Doc comments on all four
  functions flag the breaking change.
- `ApproxRoot` non-positive `root` errors now wrap `ErrInvalidRoot` instead of
  returning a plain string error.
- Validator tag parameters are now documented as compile-time constants:
  passing malformed parameters (non-numeric limits, unparseable decimal
  literals, or inverted `min > max` for `decimal_between`) panics at
  validation time. Do not splice untrusted input into struct tags.

## [0.2.0] - 2026-04-15

### Added
- Publishing baseline artifacts: `LICENSE`, CI/release workflows, package-level docs, and contributor/security guides.
- Added `MulExact` as the clear API name for exact multiplication and kept `Mul2` as a deprecated compatibility alias.
- Added `Decimal.UnmarshalParam(string)` to support gin `BindUnmarshaler` for query/form/uri binding.
- Added real gin integration tests covering `ShouldBindQuery`, `ShouldBindUri`, and `ShouldBindJSON`.
- Documented gin support and usage in `README.md`.
- Added `RegisterGoPlaygroundValidator(*validator.Validate)` to register Decimal comparison tags:
  `decimal_required`, `decimal_eq`, `decimal_gt`, `decimal_gte`, `decimal_lt`, `decimal_lte`.
- Added exact decimal comparison for custom decimal validator tags (uses `Decimal.Cmp`, not `Float64`).
- Added validator error-message helpers:
  `RegisterGoPlaygroundValidatorTranslations` and `TranslateGoPlaygroundValidationErrors`.
- Added multi-language validator translation support (en/zh/ja/fr/es/de/pt) with
  locale-aware defaults and `RegisterGoPlaygroundValidatorTranslationsWithMessages`
  for custom message overrides.
- Added real `go-playground/validator` and gin integration tests for `decimal_*` numeric tags on `Decimal`.

## [0.1.0] - 2026-04-15

### Added
- Initial public release of the `decimal` package.
- Arbitrary-precision decimal arithmetic based on `math/big.Int`.
- Rounding modes, precision rescaling, comparisons, and formatting helpers.
- JSON/YAML/Text/Binary/SQL serialization support.
- Extensive unit tests, examples, and benchmarks.

[Unreleased]: https://github.com/exc-works/decimal/compare/v0.10.1...HEAD
[0.10.1]: https://github.com/exc-works/decimal/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/exc-works/decimal/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/exc-works/decimal/releases/tag/v0.9.0
[0.8.1]: https://github.com/exc-works/decimal/releases/tag/v0.8.1
[0.8.0]: https://github.com/exc-works/decimal/releases/tag/v0.8.0
[0.7.0]: https://github.com/exc-works/decimal/releases/tag/v0.7.0
[0.6.0]: https://github.com/exc-works/decimal/releases/tag/v0.6.0
[0.5.0]: https://github.com/exc-works/decimal/releases/tag/v0.5.0
[0.4.0]: https://github.com/exc-works/decimal/releases/tag/v0.4.0
[0.3.0]: https://github.com/exc-works/decimal/releases/tag/v0.3.0
[0.2.0]: https://github.com/exc-works/decimal/releases/tag/v0.2.0
[0.1.0]: https://github.com/exc-works/decimal/releases/tag/v0.1.0
