# decimal

`decimal` is an immutable arbitrary-precision decimal type built on top of `math/big.Int`.
It keeps both unscaled integer digits and decimal precision, making it suitable for financial
and accounting workloads that require deterministic base-10 behavior.

Import path:

```go
import "github.com/exc-works/decimal"
```

## User Guides

- English User Guide: [docs/user-guide.en.md](docs/user-guide.en.md)
- Chinese (Simplified) User Guide: [docs/user-guide.zh.md](docs/user-guide.zh.md)
- Chinese (Traditional) User Guide: [docs/user-guide.zh-Hant.md](docs/user-guide.zh-Hant.md)
- Japanese User Guide: [docs/user-guide.ja.md](docs/user-guide.ja.md)
- Korean User Guide: [docs/user-guide.ko.md](docs/user-guide.ko.md)
- Spanish User Guide: [docs/user-guide.es.md](docs/user-guide.es.md)
- French User Guide: [docs/user-guide.fr.md](docs/user-guide.fr.md)
- German User Guide: [docs/user-guide.de.md](docs/user-guide.de.md)
- Portuguese (Brazil) User Guide: [docs/user-guide.pt-BR.md](docs/user-guide.pt-BR.md)
- Russian User Guide: [docs/user-guide.ru.md](docs/user-guide.ru.md)
- Arabic User Guide: [docs/user-guide.ar.md](docs/user-guide.ar.md)
- Hindi User Guide: [docs/user-guide.hi.md](docs/user-guide.hi.md)

## Quick Start

```go
package main

import (
	"fmt"

	"github.com/exc-works/decimal"
)

func main() {
	price := decimal.MustFromString("12.5000")
	fee := decimal.NewWithPrec(75, 2) // 0.75

	total := price.Add(fee)
	rounded := total.Rescale(2, decimal.RoundHalfEven)

	fmt.Println(price.String())                  // 12.5
	fmt.Println(price.StringWithTrailingZeros()) // 12.5000
	fmt.Println(total.String())                  // 13.25
	fmt.Println(rounded.String())                // 13.25
}
```

Common constants:

- `decimal.Zero`
- `decimal.One`
- `decimal.Ten`
- `decimal.Hundred`

## Core Design

`Decimal` uses immutable value semantics:

- methods like `Add`, `Sub`, `Mul`, `Quo`, and `Rescale` return new values
- pointer receiver methods (`Unmarshal*`, `Scan`) update the receiver
- `BigInt()` returns a copy, so internal state is not exposed for mutation

Example:

```go
a := decimal.MustFromString("1.20")
b := a.Add(decimal.MustFromString("0.30"))

fmt.Println(a.String()) // 1.2  (a is unchanged)
fmt.Println(b.String()) // 1.5
```

## Constructors

- `decimal.New(int64)`
- `decimal.NewFromInt(int)`
- `decimal.NewWithPrec(int64, prec)`
- `decimal.NewFromFloat64(float64)`
- `decimal.NewFromFloat32(float32)`
- `decimal.NewWithAppendPrec(int64, prec)`
- `decimal.NewFromUintWithAppendPrec(uint64, prec)`
- `decimal.NewFromBigInt(*big.Int)`
- `decimal.NewFromBigRat(*big.Rat)`
- `decimal.NewFromBigRatWithPrec(*big.Rat, prec, decimal.RoundingMode)`
- `decimal.NewFromBigIntWithPrec(*big.Int, prec)`
- `decimal.NewFromInt64(int64, precision)`
- `decimal.NewFromUint64(uint64, precision)`
- `decimal.NewFromString(string)`
- `decimal.MustFromString(string)`
- `decimal.NewFromDecimal(Decimal)` (deep copy)
- `d.Clone()` (deep copy; useful after `NewFromBigInt` with an externally mutable `*big.Int`)

### String Parsing

`NewFromString` supports:

- plain decimals: `123`, `-123.45`
- scientific notation: `1.234e3`, `123456E-3`

It trims leading/trailing spaces and rejects malformed formats such as:

- empty string
- `1.`
- `.1`
- multiple decimal points
- missing or invalid exponent
- repeated signs such as `--1` or `1e--2`

A single leading `+` or `-` is accepted in both the mantissa and exponent.

If parsing results in zero, precision is normalized to `0`.

## Arithmetic and Rounding

### Arithmetic

- `Add(Decimal)` / `SafeAdd(Decimal)` / `AddRaw(int64)`
- `Sub(Decimal)` / `SafeSub(Decimal)` / `SubRaw(int64)`
- `Mul(Decimal, decimal.RoundingMode)`
- `MulDown(Decimal)`
- `MulWithPrec(Decimal, prec, RoundingMode)`
- `MulExact(Decimal)` (exact multiplication, no rounding, precision = `d.prec + d2.prec`)
- `QuoWithPrec(Decimal, prec, decimal.RoundingMode)`
- `Quo(Decimal, decimal.RoundingMode)`
- `QuoDown(Decimal)`
- `QuoRem(Decimal)`
- `Mod(Decimal)`
- `Power(int64)`
- `Sqrt() (Decimal, error)` / `SqrtWithPrec(prec)`
- `ApproxRoot(int64) (Decimal, error)` / `ApproxRootWithPrec(root, prec)`
- `Log2() Decimal` / `Log2WithPrec(prec) (Decimal, error)`
- `Log10() (Decimal, error)` / `Log10WithPrec(prec)` (input must be > 0)
- `Ln() (Decimal, error)` / `LnWithPrec(prec)` (input must be > 0)
- `Exp() (Decimal, error)` / `ExpWithPrec(prec)` (Taylor series with argument reduction)

See the [numerical contract](docs/numeric-contract.md) and
[v0.8.0 upgrade guide](docs/numeric-contract-migration.md) for precision,
rounding, representation, and compatibility rules.

Multiplication and division round directly at the final scale. Comparisons use
sign and conservative magnitude bounds before aligning scales; terminating
rational conversion extracts denominator factors in batches.

`Power` rounds only its final result to the receiver's scale using
`RoundHalfEven` for both positive and negative powers; `0^0` is defined as 1. Zero to a
negative power panics. Exact intermediates beyond the supported `MaxInt32`
scale or coefficient bit-length bound also panic, including impractical
`MinInt64` powers of values other than `1` and `-1`.

Roots resolve an exact leading-bit upper bound before bounded Newton refinement,
so high degrees do not spend the iteration budget shrinking a loose initial guess.
Roots use exact integer arithmetic and exact midpoint comparisons for
`RoundHalfEven`. Nontrivial root calculations return `ErrNoConvergence` if
the input scale, degree, or degree times output scale exceeds `1<<17`, or if
the integer iteration budget is exhausted.

Logarithms and exponentials certify `RoundHalfEven` at the requested scale
using outward-rounded intervals, including series remainders. Their constants
and series lengths adapt to the working precision. All default root, logarithm
and exponential methods use `max(d.Precision(), 20)` decimal places.
Use a `WithPrec` variant for an explicit output scale.

This follows a bounded **Ziv strategy**: evaluate with guard precision, accept
only when both interval endpoints round to the same decimal, and otherwise
increase internal precision and recompute. The output scale stays fixed.
Guard precision doubles from 64 to 8192 bits, allowing at most eight attempts;
these limits are this library's resource policy, not universal Ziv parameters.

Transcendental input scales and working precision are bounded by `1<<17`.
Logarithms choose between `ln(x)` and `-ln(1/x)` using exact binary
normalization. The choice first avoids an extra `ln(2)` evaluation and then
prefers the smaller mantissa using bounded integer comparisons against `m²=2`.
Nearly equal costs keep the original direction; the complete input is always
used for the certified interval evaluation. This keeps inputs near one and
either side of powers of two efficient without expensive full-input squares.
Binary interval scaling uses directed shifts; both endpoint rounding and series
tail bounds remain certified.
Sufficiently negative exponentials certify zero from a rational bound before
constructing large positive intermediates.

Exponential working precision also reserves `ceil(abs(x))` digits to absorb
growth during argument reduction. If the budget is exceeded, or the interval
still straddles a rounding boundary after refinement, the error-returning
methods return `ErrNoConvergence`. `Log2` panics with that error; use
`Log2WithPrec` when errors need to be handled explicitly.

### Precision Utilities

- `RescaleDown(prec)`
- `Rescale(prec, decimal.RoundingMode)`
- `Shift(places)`
- `TruncateWithPrec(prec)` / `RoundWithPrec(prec)`
- `FloorWithPrec(prec)` / `CeilWithPrec(prec)`
- `Truncate()` / `Round()` / `Floor()` / `Ceil()`
- `StripTrailingZeros()`
- `SignificantFigures(figures, decimal.RoundingMode)` preserves the value and
  its scale when the requested count covers all coefficient digits, including
  trailing zeros.

### Comparison

- `Cmp(Decimal)`
- `Equal(Decimal)` / `NotEqual(Decimal)`
- `GT(Decimal)` / `GTE(Decimal)`
- `LT(Decimal)` / `LTE(Decimal)`
- `Max(Decimal)` / `Min(Decimal)`
- package-level helpers: `decimal.Max`, `decimal.Min`, `decimal.Between`

### Other Methods

- `IntPart()`
- `Remainder()`
- `Sign()` / `IsNegative()` / `IsZero()` / `IsNotZero()` / `IsPositive()`
- `IsInteger()` / `HasFraction()`
- `Neg()` / `Abs()`
- `BigInt()` / `BigRat()`
- `Float32() (float32, bool)` / `Float64() (float64, bool)`
- `Int64() (int64, bool)` / `Uint64() (uint64, bool)`
- `BitLen()`
- `Precision()`
- `MustNonNegative()`

### Rounding Modes

- `decimal.RoundDown` (toward zero)
- `decimal.RoundUp` (away from zero)
- `decimal.RoundCeiling` (toward +infinity)
- `decimal.RoundHalfUp`
- `decimal.RoundHalfDown`
- `decimal.RoundHalfEven` (banker's rounding)
- `decimal.RoundUnnecessary` (panics if rounding is required)

## Serialization

### String

- `String()` strips trailing zeros
- `StringWithTrailingZeros()` keeps trailing zeros
- `FormatWithSeparators(thousands, decimal rune)` for locale-aware display
  (e.g., `12345.67` → `"12,345.67"` or European `"12.345,67"`)
- `Format(fmt.State, verb rune)` implements `fmt.Formatter`, supporting
  `%v`, `%s`, `%q`, `%d`, `%f`, `%e`, `%g`, `%b` with width/precision/flags

Scientific formatting derives the exponent directly from the coefficient and scale,
so a large scale does not require expanding leading fractional zeros. General
formatting (`%g`/`%G`) selects notation after rounding to the requested significant digits.

### JSON

- `MarshalJSON()` encodes as a JSON string
- `UnmarshalJSON()` accepts JSON string and (in some paths) raw JSON number text
- uninitialized value marshals as `null`

### XML

- `MarshalXML()` / `UnmarshalXML()`
- `MarshalXMLAttr()` / `UnmarshalXMLAttr()` for use in XML attributes
- Uninitialized values encode as empty element/attribute

### BSON

- Requires the `bson` build tag (for example, `go build -tags bson ./...`).
- `MarshalBSONValue()` / `UnmarshalBSONValue()` via `go.mongodb.org/mongo-driver/v2/bson`
- Encodes as BSON string; uninitialized encodes as BSON null
- Decodes from String, Double, Int32, Int64, Decimal128, Null
- `NullDecimal` also implements BSON value marshaling

### YAML

- `MarshalYAML()` returns string form
- `UnmarshalYAML()` parses scalar string/number values

YAML scalars are parsed from their original text, preserving decimal digits
instead of converting through `float64`. The goccy YAML scalar parser is a
direct dependency used to preserve numeric tokens, quotes, and tags.

Numeric scalars retain the decoder's YAML numeric interpretation, including
octal (`012` is `10`), hexadecimal/binary prefixes, underscores, `.5`, and
`1.`. Quoted or `!!str` scalars retain `NewFromString` semantics: `"012"` is
decimal `12`, while `"0x10"` and `"1_000"` are invalid decimal strings.
An explicit string such as `!!str null` produces a parse error. Literal and
folded block strings can hold decimal text. With goccy/go-yaml, `!!float '012'`
decodes to twelve and `!!float 012` decodes to ten.

### Text

- `MarshalText()`
- `AppendText(b)` appends compact decimal text. Providing enough capacity in
  `b` avoids output slice growth. Coefficient formatting and trailing-zero
  removal may still allocate.
- `UnmarshalText()`
- `UnmarshalParam(string)` (for gin `BindUnmarshaler`)

### Gin

- `ShouldBindQuery` / `ShouldBind` / `ShouldBindUri` use `UnmarshalParam(string)`
- `ShouldBindJSON` uses `UnmarshalJSON()`

Example:

```go
type Req struct {
	Amount decimal.Decimal `form:"amount" uri:"amount" json:"amount"`
}

var req Req
if err := c.ShouldBindQuery(&req); err != nil {
	// handle error
}
```

### Validator

- Numeric rules treat an uninitialized `Decimal{}` as zero with scale 0.
  For example, it passes `decimal_between=-1~1` and fails `decimal_positive`.
- Use `decimal_required` to require an explicitly initialized Decimal field.
- Built-in `omitempty` can be used as usual
- Decimal numeric comparison tags:
  `decimal_eq`, `decimal_ne`, `decimal_gt`, `decimal_gte`, `decimal_lt`, `decimal_lte`,
  `decimal_between` (tilde-separated bounds, e.g. `decimal_between=1~100`;
  `min` must be `<=` `max`)
- Sign/zero tags (no param): `decimal_positive`, `decimal_negative`, `decimal_nonzero`
- Precision tag: `decimal_max_precision=N` — max number of **decimal places
  (scale)**, i.e. digits after the decimal point; **not** total significant
  digits. `123.45` has scale `2` and passes `decimal_max_precision=2`.
- Uses exact `Decimal` comparison (`Cmp`), without `Float64` conversion
- Supports friendly error messages via translation helpers:
  `RegisterGoPlaygroundValidatorTranslations`,
  `RegisterGoPlaygroundValidatorTranslationsWithMessages`,
  and `TranslateGoPlaygroundValidationErrors`
- A validator alias can use the registered translation for the underlying
  decimal rule that failed.
- Built-in translation locales (13): `en`, `zh`, `zh_Hant`, `ja`, `ko`, `fr`, `es`,
  `de`, `pt`, `pt_BR`, `ru`, `ar`, `hi`
- Register once before any validation; calling `RegisterGoPlaygroundValidator`
  multiple times on the same `*validator.Validate` is idempotent — later calls
  simply overwrite the previously registered handlers.

> **Safety note.** Validator tag parameters must be compile-time constants.
> Passing malformed parameters (non-numeric limits, unparseable decimal values,
> `min > max` for `decimal_between`, negative `decimal_max_precision`) causes
> panics at validation time — do not splice untrusted input into struct tags.

Example:

```go
import (
	"github.com/exc-works/decimal"
	"github.com/go-playground/validator/v10"
)

type Req struct {
	Amount decimal.Decimal `validate:"decimal_required,decimal_eq=12.34"`
}

v := validator.New()
_ = decimal.RegisterGoPlaygroundValidator(v)
err := v.Struct(Req{Amount: decimal.MustFromString("12.34")})
```

Friendly messages example:

```go
import (
	"github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
)

enLocale := en.New()
uni := ut.New(enLocale, enLocale)
trans, _ := uni.GetTranslator("en")

_ = decimal.RegisterGoPlaygroundValidatorTranslations(v, trans)
messages := decimal.TranslateGoPlaygroundValidationErrors(err, trans)
```

Custom language template override example:

```go
_ = decimal.RegisterGoPlaygroundValidatorTranslationsWithMessages(v, trans, map[string]string{
	"decimal_required": "{0} cannot be empty",
})
```

For gin:

```go
import (
	"github.com/exc-works/decimal"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
	_ = decimal.RegisterGoPlaygroundValidator(v)
}
```

### viper / mapstructure

`decimal.DecodeHook()` returns a mapstructure-compatible hook that converts
non-string scalars (int / uint / float / `json.Number` / `[]byte` / `nil`)
into `Decimal` and `NullDecimal`. Compose it with
`mapstructure.TextUnmarshallerHookFunc()` to also cover the string path:

```go
import (
	"github.com/exc-works/decimal"
	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

viper.Unmarshal(&cfg, viper.DecodeHook(mapstructure.ComposeDecodeHookFunc(
	mapstructure.TextUnmarshallerHookFunc(),
	decimal.DecodeHook(),
)))
```

`nil` source maps to `Valid=false` for `NullDecimal` and to an error wrapping
`ErrUnmarshal` for `Decimal`. The hook lives in the main module and pulls in
no viper / mapstructure dependencies.

### Binary

- `MarshalBinary()` / `UnmarshalBinary()`

Binary format:

- first 4 bytes: big-endian `uint32` precision
- remaining bytes: gob-encoded `big.Int`
- trailing zeros are stripped before serialization
- encoded and decoded precision must not exceed `1<<17`; encoding a value
  outside that range returns `ErrInvalidPrecision` rather than truncating it
- `decimal.PrecisionFixedSize == 4`

### Database

- `Value()` implements `driver.Valuer`
- `Scan(any)` implements `sql.Scanner`

`Scan` supports: `nil`, `float32`, `float64`, `int64`, `string`, `[]byte`, and quoted/unquoted decimal text.

### NullDecimal

For nullable SQL columns, use `NullDecimal`:

```go
type Row struct {
    Amount decimal.NullDecimal
}

var r Row
_ = db.QueryRow("SELECT amount FROM t").Scan(&r.Amount)
if r.Amount.Valid {
    fmt.Println(r.Amount.Decimal.String())
}
```

`NullDecimal` implements `sql.Scanner`, `driver.Valuer`, JSON/YAML/Text/BSON
marshaling, and gin `UnmarshalParam`. Valid alone determines whether encoding
produces an empty value; Valid=true with an uninitialized Decimal encodes as
valid zero. Null/empty decoding is entry-point-specific: JSON/SQL empty strings
are errors, while empty Text/Param clears the nullable value. See the
[decoding table](docs/numeric-contract.md#decoding-states-and-nullable-values).

## Error Handling

The package exposes sentinel errors for returned errors and numeric panic
payloads. Use `errors.Is` on a returned error, or on an error-valued payload
after `recover`. Arithmetic methods documented to panic keep that behavior.

- `ErrInvalidFormat` — malformed decimal string in `NewFromString`, `UnmarshalJSON`, etc.
- `ErrInvalidPrecision` — panic for negative precision; returned error for
  unsupported binary encoding precision
- `ErrOverflow` — panic when an exact arithmetic intermediate exceeds the
  supported scale or coefficient-size bound
- `ErrDivideByZero` — panic for division by zero or a negative power of zero
- `ErrNegativeRoot` — even root of a negative value (`Sqrt`, `ApproxRoot`)
- `ErrInvalidRoot` — non-positive `root` passed to `ApproxRoot`
- `ErrNoConvergence` — a root or transcendental result could not be certified
  within the iteration or precision budget
- `ErrInvalidLog` — logarithm of a non-positive value
- `ErrRoundUnnecessary` — panic when rounding is required under `RoundUnnecessary`
- `ErrUnmarshal` — returned decoding/Scan errors across JSON, YAML, XML, BSON,
  Text/Param, Binary, and supported DecodeHook targets; underlying identities
  remain available, including `ErrInvalidFormat` for invalid numerical text
- `ErrInvalidArgument` — invalid setup argument (e.g. nil validator/translator)

```go
_, err := decimal.NewFromString("not a number")
if errors.Is(err, decimal.ErrInvalidFormat) {
    // handle
}
```

The numeric panic payloads above are `error` values rather than strings. For
example, a recovered error from division by zero matches `ErrDivideByZero`.
Callers that previously matched recovered string values should use
`errors.Is` instead.

Conversions retain their existing `(value, bool)` contracts: `Int64` and
`Uint64` report whether the value is an exact integer in range; `Float32` and
`Float64` report exact representability. An inexact or overflowing float
conversion returns `false`; these APIs do not return `ErrOverflow`.

## Concurrency

- `Decimal` values are safe for concurrent read access by multiple goroutines
  as long as no goroutine reassigns the variable.
- Value-receiver methods (`Add`, `Sub`, `Mul`, `Cmp`, `String`, etc.) never
  mutate the receiver and are safe to call concurrently.
- Pointer-receiver methods (`Scan`, `UnmarshalJSON`, `UnmarshalYAML`,
  `UnmarshalText`, `UnmarshalBinary`) mutate the receiver; external
  synchronization is required when the same `*Decimal` may be accessed
  concurrently.
- Accessors like `BigInt()` / `BigRat()` return defensive copies.
- Package-level constants (`Zero`, `One`, `Ten`, `Hundred`) are read-only.

## Notes and Pitfalls

- negative precision panics in constructors/rescaling
- `NewFromString` returns error; `MustFromString` panics
- `MustNonNegative` panics for negative values
- `Log2()` panics unless value `> 0`
- `ApproxRoot(root)` requires `root > 0`
- even root of negative values returns error
- root and transcendental calculations return `ErrNoConvergence` if their budget is exhausted;
  always check the returned error before using the result
- `Quo` rounds to the larger input scale, including scale 0 for integer inputs
- binary encoding normalizes trailing zeros (`7.50` and `7.5000` can encode identically)

## Migration Notes

For v0.7.0 → v0.8.0, read the [upgrade guide](docs/numeric-contract-migration.md)
or [中文升级说明](docs/upgrade-v0.8.0.zh.md). The release changes default mathematical
output scales, negative-power rounding, panic payloads, and nullable encodings;
it also fixes numerical results that callers may have previously recorded.

If you are migrating from older internal variants of this library:

- rely only on APIs present in this repository
- update formatting-sensitive code if it depended on fixed-scale output (`StringWithTrailingZeros`)
- validate binary compatibility if old code expected trailing-zero preservation

## Correctness Checks

The [correctness gates](docs/correctness-gates.md) combine independently
certified numerical references, bounded property fuzzing, and a versioned
must-succeed corpus. They run alongside the complete race, BSON and framework
integration suites. Passing samples is evidence, not a proof for every input.

## Benchmarks

Median ns/op from five 150 ms samples on Apple M6 (darwin/arm64), Go 1.27.4,
with `GOMAXPROCS=1`. The money workload uses `1234.565` and `-3.1275`.
Measurements include the parser and large-coefficient arithmetic optimizations
made after v0.9.0. Bold marks the lowest median time for each operation.

| Operation | exc-works | shopspring | apd | govalues | udecimal |
| --- | ---: | ---: | ---: | ---: | ---: |
| Parse | 10.47 | 27.58 | 48.14 | 12.49 | **7.84** |
| Format | 14.52 | 43.84 | 15.65 | **10.82** | 15.30 |
| Add | 3.04 | 30.35 | 14.79 | **2.90** | 5.71 |
| Subtract | **2.83** | 29.23 | 15.56 | 3.94 | 4.20 |
| Exact multiply | **2.23** | 22.96 | 10.97 | 2.66 | 4.09 |
| Half-even round to 2 places | 5.50 | 83.60 | 45.44 | **1.52** | 3.06 |
| Divide 4 by 7 to 12 places | **6.65** | 81.75 | 41.90 | 186.00 | 12.73 |

In these cases, exc-works allocates once per format call and zero times for
the other listed operations. In the 64-digit coefficient workload, exc-works
and shopspring each allocate twice per addition, subtraction, and exact
multiplication.

See the [full results, allocation counts, library versions, and rerun command](docs/comparison-benchmarks.md).

## Release and Versioning

- Semantic Versioning: <https://semver.org/>
- Changelog format: <https://keepachangelog.com/>
- changelog file: [`CHANGELOG.md`](CHANGELOG.md)
- GitHub release trigger: tags matching `v*.*.*`
- [v0.10.0 release notes (12 languages)](docs/releases/v0.10.0.md#languages)
- [Maintainer release procedure](docs/releasing.md)

Install v0.10.0 with the following command.

```bash
go get github.com/exc-works/decimal@v0.10.0
```

### BSON support (optional)

BSON support is compiled out by default so that downstream projects are not
required to compile or link `go.mongodb.org/mongo-driver/v2`. To enable it, build with
the `bson` build tag:

```bash
go build -tags bson ./...
go test  -tags bson ./...
```

When the tag is set, `Decimal` and `NullDecimal` implement
`bson.ValueMarshaler` / `bson.ValueUnmarshaler` (see `marshal_bson.go`).
Without the tag, no BSON code is compiled and the MongoDB driver is not
included in this package's compiled dependencies. The package still imports
`github.com/go-playground/validator/v10` and
`github.com/go-playground/universal-translator`, together with their transitive
dependencies, because validator integration is compiled by default. The MongoDB
driver remains listed in `go.mod` for builds with the `bson` tag; disabling BSON
does not make the Go module dependency-free.
