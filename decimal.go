package decimal

import (
	"errors"
	"fmt"
	stdmath "math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
)

const (
	cacheMaxPrecision = 128

	// Maximum number of integer-root refinements. Transcendental series
	// budgets are derived from their working precision.
	maxIterations = 300

	// maxParsedPrecision caps the fractional/exponent magnitude accepted by
	// NewFromString and UnmarshalBinary so a malicious literal like
	// "1e2000000000" cannot trigger a 10^|prec| big.Int allocation. 1<<17
	// leaves ample headroom for legitimate inputs (existing tests already
	// exercise 1000-digit fractions).
	maxParsedPrecision = 1 << 17
)

var (
	zeroInt = big.NewInt(0)
	oneInt  = big.NewInt(1)
	fiveInt = big.NewInt(5)
	tenInt  = big.NewInt(10)
)

var (
	precisionMultipliers [cacheMaxPrecision + 1]*big.Int

	// Zero is the decimal zero value.
	Zero = New(0)
	// One is the decimal one value.
	One = New(1)
	// Ten is the decimal ten value.
	Ten = New(10)
	// Hundred is the decimal one hundred value.
	Hundred = New(100)
)

// Decimal represents a decimal number with arbitrary precision.
type Decimal struct {
	i    *big.Int
	prec int
}

func init() {
	precisionMultipliers[0] = big.NewInt(1) // 10^0
	for i := 1; i <= cacheMaxPrecision; i++ {
		precisionMultipliers[i] = new(big.Int).Mul(precisionMultipliers[i-1], tenInt)
	}
}

func safeGetPrecisionMultiplier(prec int) *big.Int {
	if prec < 0 {
		panic(fmt.Errorf("negative precision: %w", ErrInvalidPrecision))
	}
	if prec <= cacheMaxPrecision {
		return precisionMultipliers[prec]
	}
	return new(big.Int).Exp(tenInt, big.NewInt(int64(prec)), nil)
}

// New returns a Decimal created from value with precision 0.
func New(value int64) Decimal {
	return NewFromBigInt(big.NewInt(value))
}

// NewFromDecimal returns a deep copy of d. It is provided for API symmetry
// with the other NewFrom* constructors and is equivalent to d.Clone().
func NewFromDecimal(d Decimal) Decimal {
	return d.Clone()
}

// NewFromInt returns a Decimal created from value with precision 0.
func NewFromInt(value int) Decimal {
	return NewFromBigInt(big.NewInt(int64(value)))
}

// NewWithPrec returns a Decimal created from value with the given precision.
// It panics if prec is negative.
func NewWithPrec(value int64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	return NewFromBigIntWithPrec(big.NewInt(value), prec)
}

// NewFromFloat64 returns a Decimal parsed from value.
func NewFromFloat64(value float64) Decimal {
	return MustFromString(strconv.FormatFloat(value, 'f', -1, 64))
}

// NewFromFloat32 returns a Decimal parsed from value.
func NewFromFloat32(value float32) Decimal {
	return MustFromString(strconv.FormatFloat(float64(value), 'f', -1, 32))
}

// NewFromBigRat returns a Decimal converted from value.
//
// It returns an error when value is nil or cannot be represented as a
// terminating decimal (for example 1/3).
func NewFromBigRat(value *big.Rat) (Decimal, error) {
	if value == nil {
		return Decimal{}, fmt.Errorf("big.Rat cannot be nil: %w", ErrInvalidFormat)
	}

	num := value.Num()
	den := value.Denom()

	if num.Sign() == 0 {
		return Zero, nil
	}
	if value.IsInt() {
		return NewFromBigInt(num), nil
	}

	twos, rem := countFactor(den, 2)
	fives, rem := countFactor(rem, 5)
	if rem.Cmp(oneInt) != 0 {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: non-terminating decimal: %w", value.RatString(), ErrInvalidFormat)
	}

	prec := twos
	if fives > prec {
		prec = fives
	}

	// The reduced denominator is 2^twos * 5^fives. Supply only the
	// missing factors instead of constructing 10^prec and dividing it again.
	unscaled := new(big.Int).Set(num)
	if twos > fives {
		unscaled.Mul(unscaled, new(big.Int).Exp(fiveInt, big.NewInt(int64(twos-fives)), nil))
	} else if fives > twos {
		unscaled.Lsh(unscaled, uint(fives-twos))
	}

	return Decimal{
		i:    unscaled,
		prec: prec,
	}, nil
}

// NewFromBigRatWithPrec returns a Decimal converted from value at precision prec.
//
// The result is rounded according to roundingMode.
// It returns an error when value is nil and panics when prec is negative
// or roundingMode is invalid.
func NewFromBigRatWithPrec(value *big.Rat, prec int, roundingMode RoundingMode) (Decimal, error) {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	if value == nil {
		return Decimal{}, fmt.Errorf("big.Rat cannot be nil: %w", ErrInvalidFormat)
	}

	if value.Sign() == 0 {
		return NewWithPrec(0, prec), nil
	}

	// Own the result buffer; the rational's numerator and denominator stay read-only.
	den := value.Denom()
	quotient := new(big.Int).Mul(value.Num(), safeGetPrecisionMultiplier(prec))
	var remainder big.Int
	quotient.QuoRem(quotient, den, &remainder)
	if remainder.Sign() != 0 {
		applyDivisionRounding(quotient, &remainder, den, roundingMode)
	}

	return Decimal{
		i:    quotient,
		prec: prec,
	}, nil
}

// NewWithAppendPrec returns a Decimal created from value with prec trailing zeros appended.
// It panics if prec is negative.
func NewWithAppendPrec(value int64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	return Decimal{
		i:    new(big.Int).Mul(big.NewInt(value), safeGetPrecisionMultiplier(prec)),
		prec: prec,
	}
}

// NewFromUintWithAppendPrec returns a Decimal created from value with prec trailing zeros appended.
// It panics if prec is negative.
func NewFromUintWithAppendPrec(value uint64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	return Decimal{
		i:    new(big.Int).Mul(new(big.Int).SetUint64(value), safeGetPrecisionMultiplier(prec)),
		prec: prec,
	}
}

// NewFromBigInt returns a Decimal created from value with precision 0.
func NewFromBigInt(value *big.Int) Decimal {
	return NewFromBigIntWithPrec(value, 0)
}

// NewFromBigIntWithPrec returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromBigIntWithPrec(value *big.Int, precision int) Decimal {
	requireNonNegativePrecision(precision)
	return Decimal{
		i:    new(big.Int).Set(value),
		prec: precision,
	}
}

// NewFromInt64 returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromInt64(value int64, precision int) Decimal {
	requireNonNegativePrecision(precision)
	return Decimal{
		i:    new(big.Int).SetInt64(value),
		prec: precision,
	}
}

// NewFromUint64 returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromUint64(value uint64, precision int) Decimal {
	requireNonNegativePrecision(precision)
	return Decimal{
		i:    new(big.Int).SetUint64(value),
		prec: precision,
	}
}

// NewFromString returns a Decimal parsed from str.
//
// It accepts plain decimal values and scientific notation, and returns an
// error for empty or malformed input. The effective precision implied by the
// fractional digits and the exponent must satisfy |precision| <= 1<<17;
// inputs that would otherwise materialize a 10^|precision| big.Int are
// rejected as malformed to bound parsing cost on untrusted input.
func NewFromString(str string) (d Decimal, err error) {
	str = strings.TrimSpace(str)
	if len(str) == 0 {
		return Decimal{}, fmt.Errorf("decimal string cannot be empty: %w", ErrInvalidFormat)
	}

	// Parse scientific notation first
	var expOffset int64 = 0
	eIndex := strings.IndexAny(str, "Ee")
	if eIndex != -1 {
		// Parse the exponent
		expStr := str[eIndex+1:]
		if len(expStr) == 0 {
			return Decimal{}, fmt.Errorf("can't convert %s to decimal: missing exponent: %w", str, ErrInvalidFormat)
		}

		// ParseInt accepts at most one leading sign. Stripping a sign first
		// would allow malformed exponents such as "--2" or "+-2".
		expInt, err := strconv.ParseInt(expStr, 10, 32)
		if err != nil {
			if e, ok := errors.AsType[*strconv.NumError](err); ok && errors.Is(e.Err, strconv.ErrRange) {
				return Decimal{}, fmt.Errorf("can't convert %s to decimal: exponent too large: %w", str, ErrInvalidFormat)
			}
			return Decimal{}, fmt.Errorf("can't convert %s to decimal: exponent is not numeric: %w", str, ErrInvalidFormat)
		}

		expOffset = expInt
		str = str[:eIndex]
	}

	// Consume at most one mantissa sign; the remaining characters must be
	// digits, with an optional decimal point checked below.
	neg := false
	if len(str) > 0 && (str[0] == '-' || str[0] == '+') {
		neg = str[0] == '-'
		str = str[1:]
	}

	if len(str) == 0 {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: invalid decimal string: %w", str, ErrInvalidFormat)
	}

	// Parse the mantissa (number part without exponent)
	var precision int
	strs := strings.Split(str, ".")
	combinedStr := strs[0]

	if len(strs) == 2 { // has a decimal place
		precision = len(strs[1])
		// Maintain backward compatibility: reject formats like "1." and ".1"
		if len(combinedStr) == 0 || precision == 0 {
			return Decimal{}, fmt.Errorf("can't convert %s to decimal: invalid decimal string: %w", str, ErrInvalidFormat)
		}
		combinedStr += strs[1]
	} else if len(strs) > 2 {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: invalid decimal string: %w", str, ErrInvalidFormat)
	}

	if combinedStr == "" {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: invalid decimal string: %w", str, ErrInvalidFormat)
	}
	for i := 0; i < len(combinedStr); i++ {
		if combinedStr[i] < '0' || combinedStr[i] > '9' {
			return Decimal{}, fmt.Errorf("can't convert %s to decimal: mantissa is not numeric: %w", str, ErrInvalidFormat)
		}
	}

	// Apply exponent offset to precision
	precision -= int(expOffset)

	if precision > maxParsedPrecision || precision < -maxParsedPrecision {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: precision %d out of range: %w", str, precision, ErrInvalidFormat)
	}

	// Parse the combined string as big.Int first
	combined, ok := new(big.Int).SetString(combinedStr, 10)
	if !ok {
		return Decimal{}, fmt.Errorf("failed to set decimal string %s: %w", combinedStr, ErrInvalidFormat)
	}

	if precision < 0 {
		// Convert to integer by multiplying by 10^(-precision)
		combined.Mul(combined, safeGetPrecisionMultiplier(-precision))
		precision = 0
	}

	if neg {
		combined = new(big.Int).Neg(combined)
	}

	// If the result is zero, precision should be 0
	if combined.Sign() == 0 {
		precision = 0
	}

	return Decimal{
		i:    combined,
		prec: precision,
	}, nil
}

// MustFromString returns a Decimal parsed from str and panics if parsing fails.
func MustFromString(str string) Decimal {
	d, err := NewFromString(str)
	if err != nil {
		panic(err)
	}
	return d
}

// Add returns d + d2, rescaled to the larger precision of the two values.
func (d Decimal) Add(d2 Decimal) Decimal {
	d1, d2, maxPrec := rescalePair(d, d2)

	return Decimal{
		i:    new(big.Int).Add(d1.i, d2.i),
		prec: maxPrec,
	}
}

// SafeAdd returns d + d2 and panics if the result is negative.
func (d Decimal) SafeAdd(d2 Decimal) Decimal {
	return d.Add(d2).requireNonNegative()
}

// AddRaw adds i coefficient units, preserving d's precision.
// Its value is d + i*10^(-d.Precision()); for example, 1.23.AddRaw(1) is 1.24.
func (d Decimal) AddRaw(i int64) Decimal {
	d = initializeIfNeeded(d)
	return Decimal{
		i:    new(big.Int).Add(d.i, big.NewInt(i)),
		prec: d.prec,
	}
}

// Sub returns d - d2, rescaled to the larger precision of the two values.
func (d Decimal) Sub(d2 Decimal) Decimal {
	d1, d2, maxPrec := rescalePair(d, d2)

	return Decimal{
		i:    new(big.Int).Sub(d1.i, d2.i),
		prec: maxPrec,
	}
}

// SafeSub returns d - d2 and panics if the result is negative.
func (d Decimal) SafeSub(d2 Decimal) Decimal {
	return d.Sub(d2).requireNonNegative()
}

// SubRaw subtracts i coefficient units, preserving d's precision.
// Its value is d - i*10^(-d.Precision()); for example, 1.23.SubRaw(1) is 1.22.
func (d Decimal) SubRaw(i int64) Decimal {
	d = initializeIfNeeded(d)
	return Decimal{
		i:    new(big.Int).Sub(d.i, big.NewInt(i)),
		prec: d.prec,
	}
}

// Mul returns d * d2 rounded according to roundingMode.
func (d Decimal) Mul(d2 Decimal, roundingMode RoundingMode) Decimal {
	validateRoundingMode(roundingMode)
	d = initializeIfNeeded(d)
	d2 = initializeIfNeeded(d2)
	product := new(big.Int).Mul(d.i, d2.i)
	// At max(input scales), only min(input scales) product digits are
	// discarded. Avoid both operand expansion and adding their scales.
	discard := min(d.prec, d2.prec)
	if discard > 0 && product.Sign() != 0 {
		var remainder big.Int
		divisor := safeGetPrecisionMultiplier(discard)
		product.QuoRem(product, divisor, &remainder)
		if remainder.Sign() != 0 {
			applyDivisionRounding(product, &remainder, divisor, roundingMode)
		}
	}
	return Decimal{i: product, prec: max(d.prec, d2.prec)}
}

// MulWithPrec returns d*d2 rounded once to prec decimal places using roundingMode.
// It pads with zeros when prec exceeds the exact product's scale, and does not
// require an intermediate Decimal at the sum of the input scales.
// It panics if prec is negative, roundingMode is invalid, or rounding is needed
// with RoundUnnecessary. Like other arithmetic, allocations depend on the
// coefficient sizes and the requested scale.
func (d Decimal) MulWithPrec(d2 Decimal, prec int, roundingMode RoundingMode) Decimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	d = initializeIfNeeded(d)
	d2 = initializeIfNeeded(d2)
	product := new(big.Int).Mul(d.i, d2.i)
	if product.Sign() == 0 {
		return Decimal{i: product, prec: prec}
	}
	// Two nonnegative int scales fit in uint even when their int sum overflows.
	scale := uint(d.prec) + uint(d2.prec)
	if scale < uint(prec) {
		product.Mul(product, safeGetPrecisionMultiplier(int(uint(prec)-scale)))
	} else if scale > uint(prec) {
		discard := scale - uint(prec)
		var remainder big.Int
		divisor := tenInt
		if discard > uint(product.BitLen()) {
			// |product| < 2^BitLen < 10^discard/2. The rounded coefficient
			// therefore depends only on its sign and that it is inexact.
			// A signed remainder of 1 over 10 has the same rounding decisions,
			// avoiding an enormous power of ten for a tiny result.
			remainder.SetInt64(int64(product.Sign()))
			product.SetInt64(0)
		} else {
			divisor = safeGetPrecisionMultiplier(int(discard))
			product.QuoRem(product, divisor, &remainder)
		}
		if remainder.Sign() != 0 {
			applyDivisionRounding(product, &remainder, divisor, roundingMode)
		}
	}
	return Decimal{i: product, prec: prec}
}

// MulDown returns d * d2 rounded down.
func (d Decimal) MulDown(d2 Decimal) Decimal {
	return d.Mul(d2, RoundDown)
}

// MulExact returns d * d2 without rounding, using the sum of input precisions.
func (d Decimal) MulExact(d2 Decimal) Decimal {
	d = initializeIfNeeded(d)
	d2 = initializeIfNeeded(d2)
	if d.prec > stdmath.MaxInt32 || d2.prec > stdmath.MaxInt32-d.prec {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	return Decimal{
		i:    new(big.Int).Mul(d.i, d2.i),
		prec: d.prec + d2.prec,
	}
}

// QuoWithPrec returns d / d2 rounded to prec decimal places using roundingMode.
// It panics if prec is negative, d2 is zero, or roundingMode is invalid.
func (d Decimal) QuoWithPrec(d2 Decimal, prec int, roundingMode RoundingMode) Decimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	d = initializeIfNeeded(d)
	d2 = initializeIfNeeded(d2)
	if d2.i.Sign() == 0 {
		panic(ErrDivideByZero)
	}

	// Compute the coefficient at the requested scale directly. Rounding at
	// the input scale first can turn a non-tie into a tie at the final scale.
	num, den := d.i, d2.i
	if d.i.Sign() == 0 {
		return NewWithPrec(0, prec)
	}
	shift := prec - d.prec
	if shift > stdmath.MaxInt-d2.prec {
		panic(fmt.Errorf("division scale overflow: %w", ErrOverflow))
	}
	shift += d2.prec
	if shift > 0 {
		num = new(big.Int).Mul(num, safeGetPrecisionMultiplier(shift))
	} else if shift < 0 {
		den = new(big.Int).Mul(den, safeGetPrecisionMultiplier(-shift))
	}
	quo, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() != 0 {
		applyDivisionRounding(quo, rem, den, roundingMode)
	}
	return Decimal{i: quo, prec: prec}
}

// Quo returns d / d2 rounded according to roundingMode.
// It panics if d2 is zero or roundingMode is invalid.
func (d Decimal) Quo(d2 Decimal, roundingMode RoundingMode) Decimal {
	return d.QuoWithPrec(d2, max(d.prec, d2.prec), roundingMode)
}

// QuoDown returns d / d2 rounded down.
func (d Decimal) QuoDown(d2 Decimal) Decimal {
	return d.Quo(d2, RoundDown)
}

// Floor returns the greatest integer value less than or equal to d.
func (d Decimal) Floor() Decimal {
	return d.FloorWithPrec(0)
}

// FloorWithPrec returns d rounded toward negative infinity at the given precision.
// It panics if prec is negative.
func (d Decimal) FloorWithPrec(prec int) Decimal {
	requireNonNegativePrecision(prec)
	d = initializeIfNeeded(d)
	truncated := d.Rescale(prec, RoundDown)
	if d.IsNegative() && d.Cmp(truncated) < 0 {
		return truncated.SubRaw(1)
	}
	return truncated
}

// Ceil returns the least integer value greater than or equal to d.
func (d Decimal) Ceil() Decimal {
	return d.CeilWithPrec(0)
}

// CeilWithPrec returns d rounded toward positive infinity at the given precision.
// It panics if prec is negative.
func (d Decimal) CeilWithPrec(prec int) Decimal {
	requireNonNegativePrecision(prec)
	d = initializeIfNeeded(d)
	truncated := d.Rescale(prec, RoundDown)
	if d.IsPositive() && d.Cmp(truncated) > 0 {
		return truncated.AddRaw(1)
	}
	return truncated
}

// Truncate returns d rounded toward zero to an integer value.
func (d Decimal) Truncate() Decimal {
	return d.TruncateWithPrec(0)
}

// TruncateWithPrec returns d rounded toward zero at the given precision.
// It panics if prec is negative.
func (d Decimal) TruncateWithPrec(prec int) Decimal {
	return d.Rescale(prec, RoundDown)
}

// Round returns d rounded to the nearest integer using RoundHalfEven.
func (d Decimal) Round() Decimal {
	return d.RoundWithPrec(0)
}

// RoundWithPrec returns d rounded to the given precision using RoundHalfEven.
// It panics if prec is negative.
func (d Decimal) RoundWithPrec(prec int) Decimal {
	return d.Rescale(prec, RoundHalfEven)
}

// QuoRem returns the quotient truncated toward zero and the corresponding remainder.
// It panics if d2 is zero.
func (d Decimal) QuoRem(d2 Decimal) (Decimal, Decimal) {
	d1, d2, maxPrec := rescalePair(d, d2)
	if d2.i.Sign() == 0 {
		panic(ErrDivideByZero)
	}

	quo, rem := new(big.Int).QuoRem(d1.i, d2.i, new(big.Int))
	return Decimal{i: quo, prec: 0}, Decimal{i: rem, prec: maxPrec}
}

// Mod returns the same remainder component as QuoRem (truncated division).
// It panics if d2 is zero.
func (d Decimal) Mod(d2 Decimal) Decimal {
	_, rem := d.QuoRem(d2)
	return rem
}

// IntPart returns the integer part of d.
func (d Decimal) IntPart() *big.Int {
	d = initializeIfNeeded(d)
	if d.prec == 0 {
		return new(big.Int).Set(d.i)
	}
	if d.prec >= d.i.BitLen() {
		// |coefficient| < 2^BitLen <= 10^prec, so the integer part is zero.
		return new(big.Int)
	}
	return new(big.Int).Quo(d.i, safeGetPrecisionMultiplier(d.prec))
}

// Remainder returns the integer part and fractional part of d.
func (d Decimal) Remainder() (intPart *big.Int, fractionPart *big.Int) {
	d = initializeIfNeeded(d)
	return new(big.Int).QuoRem(d.i, safeGetPrecisionMultiplier(d.prec), new(big.Int))
}

// Power returns d raised to power at d's precision using RoundHalfEven.
// Only the final result is rounded; zero to the zeroth power is defined as 1.
// It panics on a negative power of zero or when an exact
// intermediate would exceed the supported precision or integer bit length.
func (d Decimal) Power(power int64) Decimal {
	d = initializeIfNeeded(d)
	if power == 0 {
		return One.Rescale(d.prec, RoundUnnecessary)
	}
	if d.IsZero() {
		if power < 0 {
			panic(ErrDivideByZero)
		}
		return NewWithPrec(0, d.prec)
	}
	// Strip redundant scale before exponentiation, including the +/-1 cases.
	base := d.StripTrailingZeros()
	magnitude := uint64(power)
	if power < 0 {
		magnitude = uint64(-(power + 1)) + 1
	}
	if base.prec == 0 && new(big.Int).Abs(base.i).Cmp(oneInt) == 0 {
		result := One
		if base.IsNegative() && magnitude%2 != 0 {
			result = result.Neg()
		}
		return result.Rescale(d.prec, RoundUnnecessary)
	}
	// MulExact already limits intermediate scales to MaxInt32. Check before
	// exponentiation as well, so MinInt64 cannot wrap or request an impossible
	// big.Int allocation. Apply the same bound to the coefficient's bit length.
	size := max(1, base.prec, base.i.BitLen())
	if magnitude > uint64(stdmath.MaxInt32)/uint64(size) {
		panic(fmt.Errorf("power overflow: %w", ErrOverflow))
	}
	coeff := new(big.Int).Exp(base.i, new(big.Int).SetUint64(magnitude), nil)
	exact := Decimal{i: coeff, prec: base.prec * int(magnitude)}
	if power < 0 {
		return One.QuoWithPrec(exact, d.prec, RoundHalfEven)
	}
	return exact.Rescale(d.prec, RoundHalfEven)
}

// Sqrt returns an approximate square root of d.
//
// The default output precision is max(d.Precision(), 20) decimal places.
// Use SqrtWithPrec(d.Precision()) to request the receiver scale explicitly.
//
// It returns an error wrapping ErrNegativeRoot when d is negative, or
// ErrNoConvergence when the exact calculation exceeds its resource budget. The
// output precision is max(d.prec, defaultLogExpPrec) so that integer
// receivers still produce meaningful results.
func (d Decimal) Sqrt() (Decimal, error) {
	d = initializeIfNeeded(d)
	return d.SqrtWithPrec(workingLogPrec(d))
}

// SqrtWithPrec returns an approximate square root of d rescaled to prec
// decimal places using RoundHalfEven.
//
// The result is rounded once using an exact integer comparison, including
// halfway cases. Pass d.Precision() to match the receiver precision.
//
// It returns an error wrapping ErrNegativeRoot when d is negative, or
// ErrNoConvergence when the exact calculation exceeds its resource budget.
// It panics if prec is negative.
func (d Decimal) SqrtWithPrec(prec int) (Decimal, error) {
	return d.ApproxRootWithPrec(2, prec)
}

// ApproxRoot returns an approximate integer-th root of d using iterative
// refinement.
//
// The default output precision is max(d.Precision(), 20) decimal places.
// Use ApproxRootWithPrec(root, d.Precision()) to request the receiver scale explicitly.
//
// It returns an error wrapping ErrInvalidRoot when root is not strictly
// positive, ErrNegativeRoot when d is negative and root is even, or
// ErrNoConvergence when the exact calculation exceeds its resource budget. The
// output precision is max(d.prec, defaultLogExpPrec).
func (d Decimal) ApproxRoot(root int64) (Decimal, error) {
	d = initializeIfNeeded(d)
	return d.ApproxRootWithPrec(root, workingLogPrec(d))
}

// ApproxRootWithPrec returns an approximate integer-th root of d rescaled to
// prec decimal places using RoundHalfEven.
//
// The result is rounded once using an exact integer comparison, including
// halfway cases. Pass d.Precision() to match the receiver precision.
//
// It returns an error wrapping ErrInvalidRoot when root is not strictly
// positive, ErrNegativeRoot when d is negative and root is even, or
// ErrNoConvergence when the exact calculation exceeds its resource budget.
// It panics if prec is negative.
func (d Decimal) ApproxRootWithPrec(root int64, prec int) (Decimal, error) {
	requireNonNegativePrecision(prec)
	if root <= 0 {
		return Decimal{}, fmt.Errorf("ApproxRoot: root %d must be greater than 0: %w", root, ErrInvalidRoot)
	}

	d = initializeIfNeeded(d)
	if d.IsNegative() {
		if root%2 == 0 {
			return Decimal{}, fmt.Errorf("ApproxRoot(%s, %d): cannot take even root of negative value: %w", d.String(), root, ErrNegativeRoot)
		}
		absRoot, err := d.Neg().ApproxRootWithPrec(root, prec)
		if err != nil {
			return Decimal{}, err
		}
		return absRoot.Neg(), nil
	}

	if root == 1 {
		return d.Rescale(prec, RoundHalfEven), nil
	}
	if d.IsZero() {
		return NewWithAppendPrec(0, prec), nil
	}
	if d.Equal(One) {
		return NewWithAppendPrec(1, prec), nil
	}

	return roundedIntegerRoot(d, root, prec)
}

// Log2 returns log2(d), correctly rounded with RoundHalfEven to
// max(d.Precision(), 20) decimal places.
// It panics for non-positive inputs or if the precision budget is exhausted.
// Use Log2WithPrec to request an explicit precision and receive errors.
func (d Decimal) Log2() Decimal {
	result, err := d.Log2WithPrec(workingLogPrec(d))
	if err != nil {
		panic(err)
	}
	return result
}

// Log2WithPrec returns log2(d) correctly rounded to prec decimal places using
// RoundHalfEven. It returns ErrInvalidLog for non-positive inputs or
// ErrNoConvergence if rounding cannot be certified within the calculation
// budget. It panics if prec is negative.
func (d Decimal) Log2WithPrec(prec int) (Decimal, error) { return certifiedLog(d, prec, 2) }

// RescaleDown returns d rescaled to prec decimal places using RoundDown.
// It panics if prec is negative.
func (d Decimal) RescaleDown(prec int) Decimal {
	d = initializeIfNeeded(d)
	return d.Rescale(prec, RoundDown)
}

// Rescale returns d rescaled to prec decimal places using roundingMode.
// It panics if prec is negative or roundingMode is invalid.
func (d Decimal) Rescale(prec int, roundingMode RoundingMode) Decimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	d = initializeIfNeeded(d)
	if d.prec == prec {
		return d
	}

	diff := d.prec - prec
	if diff < 0 {
		// Increasing scale is exact.
		return Decimal{
			i:    new(big.Int).Mul(d.i, safeGetPrecisionMultiplier(-diff)),
			prec: prec,
		}
	}
	rounded := Decimal{i: d.i, prec: diff}.round(roundingMode)
	return Decimal{
		i:    rounded.i,
		prec: prec,
	}
}

// Shift returns d multiplied by 10^places exactly.
//
// Positive places shift the decimal point to the right; negative places shift
// it to the left.
func (d Decimal) Shift(places int) Decimal {
	d = initializeIfNeeded(d)
	if places == 0 {
		return d
	}

	if places < 0 && int64(d.prec) > stdmath.MaxInt64+int64(places) {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	targetPrec := int64(d.prec) - int64(places)
	if targetPrec < 0 {
		return Decimal{
			i:    new(big.Int).Mul(d.i, safeGetPrecisionMultiplier(int(-targetPrec))),
			prec: 0,
		}
	}
	if targetPrec > stdmath.MaxInt32 {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	return Decimal{
		i:    d.i,
		prec: int(targetPrec),
	}
}

// StripTrailingZeros returns a Decimal which is numerically equal to this one
// but with any trailing zeros removed from the representation.
func (d Decimal) StripTrailingZeros() Decimal {
	d = initializeIfNeeded(d)
	if d.i.Sign() == 0 {
		return Zero
	}
	if d.prec == 0 {
		return d
	}

	// Fast path for values that fit in int64: use native arithmetic (zero allocs
	// when no trailing zeros, one alloc otherwise).
	if d.i.IsInt64() {
		v := d.i.Int64()
		if v%10 != 0 {
			return d
		}
		k := 0
		for k < d.prec && v%10 == 0 {
			v /= 10
			k++
		}
		return Decimal{i: big.NewInt(v), prec: d.prec - k}
	}

	// Large numbers: pre-allocate quo and mod, then binary search.
	quo := new(big.Int)
	mod := new(big.Int)

	// Quick check: if last digit is non-zero, no trailing zeros.
	quo.QuoRem(d.i, tenInt, mod)
	if mod.Sign() != 0 {
		return d
	}

	// Binary search for the number of trailing zeros k (known k >= 1).
	// 10^k > 2^(3*k), so the coefficient bounds the possible tail
	// independently of its scale. This also keeps midpoints from overflowing.
	lo, hi := 1, min(d.prec, (d.i.BitLen()-1)/3)
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		quo.QuoRem(d.i, safeGetPrecisionMultiplier(mid), mod)
		if mod.Sign() == 0 {
			lo = mid
		} else {
			hi = mid - 1
		}
	}

	value := new(big.Int).Quo(d.i, safeGetPrecisionMultiplier(lo))
	return Decimal{
		i:    value,
		prec: d.prec - lo,
	}
}

// SignificantFigures returns d rounded to figures significant figures.
// It may round within the fractional part or to tens/hundreds on the integer part.
// It panics if figures is not greater than 0 or roundingMode is invalid.
func (d Decimal) SignificantFigures(figures int, roundingMode RoundingMode) Decimal {
	validateRoundingMode(roundingMode)
	d = initializeIfNeeded(d)
	if figures <= 0 {
		panic("figures must be greater than 0")
	}
	if d.IsZero() {
		return d
	}

	// For a nonzero coefficient with bit length b+1, log10(|i|) lies
	// between b*log10(2) and (b+1)*log10(2). Use the high word of the
	// product to get a lower estimate. The fixed-point error is at most
	// b/2^64 < 0.5, so the total uncertainty is < 1 digit.
	const log10TwoFixed = 0x4d104d427de7fbcc // floor(log10(2) * 2^64)
	lower, _ := bits.Mul64(uint64(d.i.BitLen()-1), log10TwoFixed)
	digits := int(lower) + 1
	if figures > digits {
		return d
	}
	if d.i.CmpAbs(safeGetPrecisionMultiplier(digits)) >= 0 {
		digits++
	}
	if figures == digits {
		return d
	}
	discard := digits - figures
	targetPrec := d.prec - discard
	if targetPrec >= 0 {
		return d.Rescale(targetPrec, roundingMode)
	}

	// Round to tens/hundreds/etc. when significant figures fall within the integer part.
	rounded := Decimal{
		i:    d.i,
		prec: discard,
	}.round(roundingMode)
	return Decimal{
		i:    rounded.i.Mul(rounded.i, safeGetPrecisionMultiplier(-targetPrec)),
		prec: 0,
	}
}

// MustNonNegative returns d and panics if d is negative.
func (d Decimal) MustNonNegative() Decimal {
	d = initializeIfNeeded(d)
	return d.requireNonNegative()
}

func (d Decimal) requireNonNegative() Decimal {
	if d.Sign() < 0 {
		panic("Negative value")
	}
	return d
}

// Cmp compares d and d2 and returns:
//
//	-1 if d < d2
//	 0 if d == d2
//	+1 if d > d2
func (d Decimal) Cmp(d2 Decimal) int {
	sign, sign2 := d.Sign(), d2.Sign()
	if sign != sign2 {
		if sign < sign2 {
			return -1
		}
		return 1
	}
	if sign == 0 {
		return 0
	}
	if d.prec == d2.prec {
		return d.i.Cmp(d2.i)
	}
	if d.prec > d2.prec {
		return -d2.Cmp(d)
	}
	// Here d has the smaller scale. Bound its rescaled magnitude using
	// 2^(3*shift) < 10^shift < 2^(4*shift), without constructing 10^shift
	// or overflowing native integers. Close magnitudes use exact rescaling.
	shift := d2.prec - d.prec
	gap := d2.i.BitLen() - d.i.BitLen()
	if gap < 0 || shift > gap/3 {
		return sign
	}
	if gap > 0 && shift <= (gap-1)/4 {
		return -sign
	}
	d1, d2, _ := rescalePair(d, d2)
	return d1.i.Cmp(d2.i)
}

// Equal returns true if d and d2 are equal.
func (d Decimal) Equal(d2 Decimal) bool {
	return d.Cmp(d2) == 0
}

// NotEqual returns true if d and d2 are not equal.
func (d Decimal) NotEqual(d2 Decimal) bool {
	return d.Cmp(d2) != 0
}

// GT returns true if d is greater than d2.
func (d Decimal) GT(d2 Decimal) bool {
	return d.Cmp(d2) > 0
}

// GTE returns true if d is greater than or equal to d2.
func (d Decimal) GTE(d2 Decimal) bool {
	return d.Cmp(d2) >= 0
}

// LT returns true if d is less than d2.
func (d Decimal) LT(d2 Decimal) bool {
	return d.Cmp(d2) < 0
}

// LTE returns true if d is less than or equal to d2.
func (d Decimal) LTE(d2 Decimal) bool {
	return d.Cmp(d2) <= 0
}

// Sign returns:
//
//	-1 if d < 0
//	 0 if d == 0
//	+1 if d > 0
func (d Decimal) Sign() int {
	d = initializeIfNeeded(d)
	return d.i.Sign()
}

// IsNegative returns true if d is negative.
func (d Decimal) IsNegative() bool {
	return d.Sign() < 0
}

// IsNil returns true if d has no underlying value.
func (d Decimal) IsNil() bool {
	return d.i == nil
}

// IsZero returns true if d is zero or nil.
func (d Decimal) IsZero() bool {
	return d.IsNil() || d.Sign() == 0
}

// IsNotZero returns true if d is not zero.
func (d Decimal) IsNotZero() bool {
	return !d.IsZero()
}

// IsPositive returns true if d is positive.
func (d Decimal) IsPositive() bool {
	return d.Sign() > 0
}

// IsInteger returns true if d has no fractional part.
func (d Decimal) IsInteger() bool {
	d = initializeIfNeeded(d)
	if d.prec == 0 || d.i.Sign() == 0 {
		return true
	}
	if d.prec >= d.i.BitLen() {
		return false
	}
	var remainder big.Int
	return remainder.Rem(d.i, safeGetPrecisionMultiplier(d.prec)).Sign() == 0
}

// HasFraction returns true if d has a fractional part.
func (d Decimal) HasFraction() bool {
	return !d.IsInteger()
}

// Neg returns the negated decimal.
func (d Decimal) Neg() Decimal {
	d = initializeIfNeeded(d)
	return Decimal{new(big.Int).Neg(d.i), d.prec}
}

// Abs returns the absolute value of d.
func (d Decimal) Abs() Decimal {
	d = initializeIfNeeded(d)
	if d.IsNegative() {
		return d.Neg()
	}
	// We can return d directly, because there is no way to modify the value of d.i
	return d
}

// BigInt returns a copy of the underlying big.Int value.
func (d Decimal) BigInt() *big.Int {
	d = initializeIfNeeded(d)
	cp := new(big.Int)
	return cp.Set(d.i)
}

// BigRat returns d as an exact rational value.
func (d Decimal) BigRat() *big.Rat {
	d = initializeIfNeeded(d)
	// big.Rat.SetFrac copies its inputs internally, so passing the cached
	// precision multiplier directly is safe and avoids a redundant alloc.
	return new(big.Rat).SetFrac(d.i, safeGetPrecisionMultiplier(d.prec))
}

// Float64 returns the nearest float64 value for d and whether it is exact.
func (d Decimal) Float64() (float64, bool) {
	d = initializeIfNeeded(d)
	if d.i.Sign() == 0 {
		return 0, true
	}
	if d.prec == 0 {
		value, accuracy := d.i.Float64()
		return value, accuracy == big.Exact
	}
	rat := new(big.Rat).SetFrac(d.i, safeGetPrecisionMultiplier(d.prec))
	return rat.Float64()
}

// Float32 returns the nearest float32 value for d and whether it is exact.
func (d Decimal) Float32() (float32, bool) {
	d = initializeIfNeeded(d)
	if d.i.Sign() == 0 {
		return 0, true
	}
	if d.prec == 0 {
		// SetInt represents the integer exactly; Float32 rounds just once.
		// Going through Float64 could lose which side of a Float32 midpoint it is on.
		value, accuracy := new(big.Float).SetInt(d.i).Float32()
		return value, accuracy == big.Exact
	}
	rat := new(big.Rat).SetFrac(d.i, safeGetPrecisionMultiplier(d.prec))
	return rat.Float32()
}

// Int64 returns d as an int64 if it is an exact integer in range.
func (d Decimal) Int64() (int64, bool) {
	d = initializeIfNeeded(d)
	if d.prec == 0 || d.i.Sign() == 0 {
		if !d.i.IsInt64() {
			return 0, false
		}
		return d.i.Int64(), true
	}
	if d.prec >= d.i.BitLen() {
		return 0, false
	}
	var intPart, fractionPart big.Int
	intPart.QuoRem(d.i, safeGetPrecisionMultiplier(d.prec), &fractionPart)
	if fractionPart.Sign() != 0 || !intPart.IsInt64() {
		return 0, false
	}
	return intPart.Int64(), true
}

// Uint64 returns d as a uint64 if it is a non-negative exact integer in range.
func (d Decimal) Uint64() (uint64, bool) {
	d = initializeIfNeeded(d)
	if d.i.Sign() < 0 {
		return 0, false
	}
	if d.prec == 0 || d.i.Sign() == 0 {
		if !d.i.IsUint64() {
			return 0, false
		}
		return d.i.Uint64(), true
	}
	if d.prec >= d.i.BitLen() {
		return 0, false
	}
	var intPart, fractionPart big.Int
	intPart.QuoRem(d.i, safeGetPrecisionMultiplier(d.prec), &fractionPart)
	if fractionPart.Sign() != 0 || !intPart.IsUint64() {
		return 0, false
	}
	return intPart.Uint64(), true
}

// BitLen returns the bit length of d's underlying integer representation.
func (d Decimal) BitLen() int {
	d = initializeIfNeeded(d)
	return d.i.BitLen()
}

// Precision returns the number of decimal places in d.
func (d Decimal) Precision() int {
	return d.prec
}

// Max returns the larger of d and d2, returning d itself when their values are equal.
func (d Decimal) Max(d2 Decimal) Decimal {
	if d.Cmp(d2) >= 0 {
		return d
	}
	return d2
}

// Min returns the smaller of d and d2, returning d itself when their values are equal.
func (d Decimal) Min(d2 Decimal) Decimal {
	if d.Cmp(d2) <= 0 {
		return d
	}
	return d2
}

func rescalePair(d1, d2 Decimal) (rescaledD1, rescaledD2 Decimal, maxPrec int) {
	d1 = initializeIfNeeded(d1)
	d2 = initializeIfNeeded(d2)
	maxPrec = max(d1.prec, d2.prec)
	rescaledD1 = d1.RescaleDown(maxPrec)
	rescaledD2 = d2.RescaleDown(maxPrec)
	return
}

func initializeIfNeeded(value Decimal) Decimal {
	if value.i == nil {
		return Zero
	} else {
		return value
	}
}

func requireNonNegativePrecision(precision int) {
	if precision < 0 {
		panic(fmt.Errorf("negative precision: %w", ErrInvalidPrecision))
	}
}

func countFactor(value *big.Int, factor int64) (count int, remainder *big.Int) {
	remainder = new(big.Int).Set(value)
	if factor == 2 {
		count = int(remainder.TrailingZeroBits())
		remainder.Rsh(remainder, uint(count))
		return
	}
	// Find divisible powers factor^(1,2,4,...), then extract them from
	// largest to smallest. This takes logarithmically many divisions even
	// for denominators containing tens of thousands of factors of five.
	power := big.NewInt(factor)
	var quotient, mod big.Int
	powers := make([]*big.Int, 0)
	for {
		mod.Mod(remainder, power)
		if mod.Sign() != 0 {
			break
		}
		powers = append(powers, power)
		power = new(big.Int).Mul(power, power)
	}
	for i := len(powers) - 1; i >= 0; i-- {
		quotient.QuoRem(remainder, powers[i], &mod)
		if mod.Sign() == 0 {
			remainder.Set(&quotient)
			count += 1 << i
		}
	}
	return
}

// Clone returns a deep copy of d. The returned Decimal shares no mutable state
// with d, so mutating the underlying big.Int of either value will not affect
// the other.
func (d Decimal) Clone() Decimal {
	if d.i == nil {
		return Decimal{}
	}
	return Decimal{i: new(big.Int).Set(d.i), prec: d.prec}
}

// Format implements fmt.Formatter, providing support for the common numeric
// verbs along with width, precision, and flag handling.
//
// Supported verbs:
//
//	%v, %s  the canonical string form (same as String)
//	%q      the canonical string form wrapped in quotes
//	%d      the integer value; only valid for integer Decimals. Non-integer
//	        values produce the %!d(decimal.Decimal=<string>) error marker so
//	        callers do not silently truncate fractional digits.
//	%f      fixed-point notation; precision selects fractional digits
//	%e, %E  scientific notation (default precision 6)
//	%g, %G  fixed or scientific form chosen by the rounded decimal exponent
//	%b      binary representation of the unscaled big.Int with a scale tag
//
// Width, precision, '-', '+', ' ', and '0' flags are honored where they make
// sense for the chosen verb.
func (d Decimal) Format(f fmt.State, verb rune) {
	dInit := initializeIfNeeded(d)

	// Build the core string representation for the verb.
	var core string
	switch verb {
	case 'v', 's':
		core = dInit.String()
	case 'q':
		core = strconv.Quote(dInit.String())
	case 'd':
		if !dInit.IsInteger() {
			fmt.Fprintf(f, "%%!d(decimal.Decimal=%s)", dInit.String())
			return
		}
		intPart := dInit.IntPart()
		core = intPart.String()
		if prec, ok := f.Precision(); ok {
			neg := strings.HasPrefix(core, "-")
			digits := core
			if neg {
				digits = digits[1:]
			}
			if prec == 0 && digits == "0" {
				digits = ""
			} else if len(digits) < prec {
				digits = strings.Repeat("0", prec-len(digits)) + digits
			}
			if neg {
				core = "-" + digits
			} else {
				core = digits
			}
		}
	case 'f', 'F':
		if prec, ok := f.Precision(); ok {
			rescaled := dInit.Rescale(prec, RoundHalfEven)
			core = rescaled.StringWithTrailingZeros()
			if prec == 0 && f.Flag('#') {
				core += "."
			}
		} else {
			core = dInit.StringWithTrailingZeros()
			if f.Flag('#') && !strings.Contains(core, ".") {
				core += "."
			}
		}
	case 'e', 'E':
		prec := 6
		if p, ok := f.Precision(); ok {
			prec = p
		}
		core = formatScientific(dInit, prec, verb == 'E')
		if prec == 0 && f.Flag('#') {
			if eIdx := strings.IndexAny(core, "eE"); eIdx >= 0 {
				core = core[:eIdx] + "." + core[eIdx:]
			}
		}
	case 'g', 'G':
		prec := -1
		if p, ok := f.Precision(); ok {
			prec = p
		}
		eVerb := 'e'
		if verb == 'G' {
			eVerb = 'E'
		}
		core = formatG(dInit, prec, eVerb, f.Flag('#'))
	case 'b':
		core = dInit.i.Text(2) + "p-" + strconv.Itoa(dInit.prec)
	default:
		fmt.Fprintf(f, "%%!%c(decimal.Decimal=%s)", verb, dInit.String())
		return
	}

	// Apply sign flags for numeric verbs. %v, %s, %q do not receive a leading
	// '+' or ' ' for non-negatives.
	switch verb {
	case 'd', 'f', 'F', 'e', 'E', 'g', 'G', 'b':
		core = applySignFlags(core, f)
	}

	// Apply width/padding.
	writePadded(f, core, verb)
}

// applySignFlags prepends a '+' or ' ' for non-negative numeric values when the
// corresponding flag is set on f. It leaves already-signed strings untouched,
// and leaves empty strings empty (matching fmt's handling of %.0d on zero).
func applySignFlags(s string, f fmt.State) string {
	if s == "" {
		return s
	}
	if s[0] == '-' {
		return s
	}
	if f.Flag('+') {
		return "+" + s
	}
	if f.Flag(' ') {
		return " " + s
	}
	return s
}

// writePadded writes s to f honoring the width, '-' (left-align), and '0'
// (zero-pad) flags. Zero padding is only applied for numeric verbs when the
// '-' flag is not set.
func writePadded(f fmt.State, s string, verb rune) {
	width, hasWidth := f.Width()
	if !hasWidth || len(s) >= width {
		fmt.Fprint(f, s)
		return
	}

	pad := width - len(s)
	leftAlign := f.Flag('-')
	zeroPad := f.Flag('0') && !leftAlign && isNumericVerb(verb)
	// Match fmt: for %d, an explicit precision suppresses the '0' flag
	// (precision already performs digit-level zero padding).
	if zeroPad && verb == 'd' {
		if _, hasPrec := f.Precision(); hasPrec {
			zeroPad = false
		}
	}

	if leftAlign {
		fmt.Fprint(f, s)
		fmt.Fprint(f, strings.Repeat(" ", pad))
		return
	}

	if zeroPad {
		// Keep leading sign (if present) at the front when zero padding.
		if len(s) > 0 && (s[0] == '-' || s[0] == '+' || s[0] == ' ') {
			fmt.Fprint(f, string(s[0]))
			fmt.Fprint(f, strings.Repeat("0", pad))
			fmt.Fprint(f, s[1:])
			return
		}
		fmt.Fprint(f, strings.Repeat("0", pad))
		fmt.Fprint(f, s)
		return
	}

	fmt.Fprint(f, strings.Repeat(" ", pad))
	fmt.Fprint(f, s)
}

func isNumericVerb(verb rune) bool {
	switch verb {
	case 'd', 'f', 'F', 'e', 'E', 'g', 'G', 'b':
		return true
	}
	return false
}

// formatScientific formats d in scientific notation with the given number of
// fractional digits. The exponent is always emitted with at least two digits
// and an explicit sign, matching fmt's %e style.
func formatScientific(d Decimal, prec int, upper bool) string {
	if prec < 0 {
		prec = 0
	}
	if d.IsZero() {
		mantissa := "0"
		if prec > 0 {
			mantissa += "." + strings.Repeat("0", prec)
		}
		return mantissa + expString(0, upper)
	}

	neg := d.IsNegative()
	abs := d.Abs()

	digits, exp := significandAndExp(abs)
	digits, exp = roundSignificand(digits, exp, prec)
	return scientificDigits(digits, exp, prec, upper, neg)
}

// scientificDigits formats an already rounded significand.
func scientificDigits(digits string, exp, prec int, upper, neg bool) string {
	// Build mantissa "d.dddd".
	var mantissa string
	if prec == 0 {
		mantissa = string(digits[0])
	} else {
		frac := digits[1:]
		if len(frac) < prec {
			frac += strings.Repeat("0", prec-len(frac))
		}
		mantissa = string(digits[0]) + "." + frac
	}

	sign := ""
	if neg {
		sign = "-"
	}
	return sign + mantissa + expString(exp, upper)
}

// significandAndExp returns the decimal digit string (without a decimal point
// or sign) of abs and the exponent such that the value equals 0.d... * 10^(exp+1).
// For convenience the returned digits start with the most significant digit
// and exp is the base-10 exponent of that digit.
func significandAndExp(abs Decimal) (digits string, exp int) {
	if abs.IsZero() {
		return "0", 0
	}
	// Work from the coefficient, never a fixed-point string: a tiny number
	// may have a short significand but millions of leading fractional zeros.
	digits = abs.i.Text(10)
	exp = len(digits) - 1 - abs.prec
	return strings.TrimRight(digits, "0"), exp
}

// roundSignificand rounds digits to keep (prec+1) digits (one before the
// decimal point, prec after) using RoundHalfEven. It returns the possibly
// adjusted digit string and exponent.
func roundSignificand(digits string, exp, prec int) (string, int) {
	keep := prec + 1
	if len(digits) <= keep {
		return digits, exp
	}

	head := digits[:keep]
	tail := digits[keep:]

	// Determine rounding direction.
	roundUp := false
	first := tail[0]
	switch {
	case first < '5':
		roundUp = false
	case first > '5':
		roundUp = true
	default:
		// first == '5'; check remaining tail for non-zero.
		nonZero := false
		for i := 1; i < len(tail); i++ {
			if tail[i] != '0' {
				nonZero = true
				break
			}
		}
		if nonZero {
			roundUp = true
		} else {
			// Exactly halfway: round to even.
			lastKept := head[len(head)-1]
			if (lastKept-'0')%2 == 1 {
				roundUp = true
			}
		}
	}

	if !roundUp {
		return head, exp
	}

	// Propagate rounding carry through head.
	bs := []byte(head)
	for i := len(bs) - 1; i >= 0; i-- {
		if bs[i] < '9' {
			bs[i]++
			return string(bs), exp
		}
		bs[i] = '0'
	}
	// Carry out past the most significant digit. Truncate the trailing zero so
	// the significand keeps the same length (one digit before the decimal
	// point and prec digits after).
	return "1" + string(bs[:len(bs)-1]), exp + 1
}

// expString returns the exponent suffix in the form "e±DD" (or "E±DD").
func expString(exp int, upper bool) string {
	marker := "e"
	if upper {
		marker = "E"
	}
	sign := "+"
	if exp < 0 {
		sign = "-"
		exp = -exp
	}
	if exp < 10 {
		return marker + sign + "0" + strconv.Itoa(exp)
	}
	return marker + sign + strconv.Itoa(exp)
}

// formatG renders d following Go's %g / %G conventions.
//
// For prec < 0 (default), the branch decision uses fmt's fixed eprec=6
// threshold regardless of the value's digit count, and the fixed-point
// branch emits the canonical (trailing-zero-stripped) string. The
// scientific branch uses the value's minimal significand so integers like
// 1000000 render as "1e+06" while 12345678 renders as "1.2345678e+07".
//
// For prec >= 0, precision is interpreted as the number of significant
// digits. Scientific form is used when the decimal exponent is below -4 or
// not less than the significant-digit count.
func formatG(d Decimal, prec int, eVerb rune, hashFlag bool) string {
	upper := eVerb == 'E'

	if d.IsZero() {
		if hashFlag {
			n := prec
			if n < 0 {
				n = 6
			}
			if n == 0 {
				n = 1
			}
			if n == 1 {
				return "0."
			}
			return "0." + strings.Repeat("0", n-1)
		}
		return "0"
	}

	digits, exp := significandAndExp(d.Abs())

	// Default prec, no # flag: use the shortest-unique representation rules
	// described on the function comment (eprec=6 for the branch decision).
	if prec < 0 && !hashFlag {
		const defaultEprec = 6
		if exp < -4 || exp >= defaultEprec {
			minSig := minimalSignificantDigits(d)
			return stripGScientific(formatScientific(d, minSig-1, upper))
		}
		return d.String()
	}

	// Either precision was specified, or the # flag is set — use N
	// significant digits, keeping trailing zeros when # is present.
	var n int
	switch {
	case prec < 0:
		n = 6
	case prec == 0:
		n = 1
	default:
		n = prec
	}

	// Rounding can carry into a new exponent (999.9 -> 1.00e+03).
	// Choose the notation only after rounding, and reuse those same digits
	// in both branches so no second rounding changes the decision.
	digits, exp = roundSignificand(digits, exp, n-1)
	if exp < -4 || exp >= n {
		s := scientificDigits(digits, exp, n-1, upper, d.IsNegative())
		if hashFlag {
			if n == 1 {
				eIdx := strings.IndexAny(s, "eE")
				s = s[:eIdx] + "." + s[eIdx:]
			}
			return s
		}
		return stripGScientific(s)
	}
	if hashFlag {
		digits += strings.Repeat("0", n-len(digits))
	} else {
		digits = strings.TrimRight(digits, "0")
	}
	var core string
	point := exp + 1
	switch {
	case point <= 0:
		core = "0." + strings.Repeat("0", -point) + digits
	case point < len(digits):
		core = digits[:point] + "." + digits[point:]
	default:
		core = digits + strings.Repeat("0", point-len(digits))
		if hashFlag {
			core += "."
		}
	}
	if d.IsNegative() {
		core = "-" + core
	}
	return core
}

// minimalSignificantDigits returns the number of leading digits in |d|
// required to uniquely represent its value (trailing zeros in both the
// integer and fractional parts are removed). For 1000000 the result is 1;
// for 12345 it is 5; for 1.50 it is 2.
func minimalSignificantDigits(d Decimal) int {
	if d.IsZero() {
		return 1
	}
	s := new(big.Int).Abs(d.i).Text(10)
	s = strings.TrimRight(s, "0")
	if s == "" {
		return 1
	}
	return len(s)
}

// stripGScientific removes trailing zeros from the mantissa of a scientific
// string produced by formatScientific so that %g's scientific branch follows
// fmt's "no redundant zeros" rule (e.g. "1.200e+04" -> "1.2e+04").
func stripGScientific(s string) string {
	eIdx := strings.IndexAny(s, "eE")
	if eIdx < 0 {
		return s
	}
	mantissa := s[:eIdx]
	suffix := s[eIdx:]
	if !strings.Contains(mantissa, ".") {
		return s
	}
	mantissa = strings.TrimRight(mantissa, "0")
	mantissa = strings.TrimRight(mantissa, ".")
	return mantissa + suffix
}

// FormatWithSeparators returns d formatted with the supplied thousands and
// decimal separators. A thousands value of 0 disables grouping. A decimal
// value of 0 is treated as a zero rune and falls back to '.' so the output
// is always a syntactically valid decimal literal. The fractional part keeps
// its full precision as produced by StringWithTrailingZeros.
func (d Decimal) FormatWithSeparators(thousands, decimal rune) string {
	if decimal == 0 {
		decimal = '.'
	}

	base := d.StringWithTrailingZeros()

	neg := false
	if len(base) > 0 && base[0] == '-' {
		neg = true
		base = base[1:]
	}

	intPart, fracPart, hasDot := strings.Cut(base, ".")

	var grouped string
	if thousands == 0 || len(intPart) <= 3 {
		grouped = intPart
	} else {
		var b strings.Builder
		// Leading chunk may be 1, 2, or 3 digits.
		first := len(intPart) % 3
		if first == 0 {
			first = 3
		}
		b.WriteString(intPart[:first])
		for i := first; i < len(intPart); i += 3 {
			b.WriteRune(thousands)
			b.WriteString(intPart[i : i+3])
		}
		grouped = b.String()
	}

	var out strings.Builder
	if neg {
		out.WriteByte('-')
	}
	out.WriteString(grouped)
	if hasDot {
		out.WriteRune(decimal)
		out.WriteString(fracPart)
	}
	return out.String()
}
