package decimal

import (
	"encoding/binary"
	"errors"
	"fmt"
	stdmath "math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
)

const (
	cacheMaxPrecision  = 128
	decimalChunkDigits = 19 // Any 19 decimal digits fit in uint64.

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

// Decimal represents an immutable arbitrary-precision decimal number.
//
// Values whose unscaled coefficient fits in an unsigned 128-bit integer
// (up to ~3.4e38, 38 decimal digits) are stored inline with big == nil and
// perform arithmetic on the stack with zero heap allocations. Values exceeding
// 128 bits transparently fall back to big != nil.
//
// Layout invariant (32 bytes, 4 words):
//   - Uninitialized (Decimal{}): big == nil, lo == 0, hi == 0, meta == 0.
//   - Initialized zero:          big == nil, lo == 0, hi == 0, meta == flagBit | prec.
//   - Inline non-zero:           big == nil, (lo|hi) != 0,     meta == (neg ? flagBit : 0) | prec.
//   - BigInt fallback:           big != nil, lo == 0, hi == 0, meta == prec (|big| >= 2^128).
type Decimal struct {
	lo   uint64
	hi   uint64
	big  *big.Int
	meta uint64
}

func init() {
	initPow10Table()
	precisionMultipliers[0] = big.NewInt(1) // 10^0
	for i := 1; i <= cacheMaxPrecision; i++ {
		precisionMultipliers[i] = new(big.Int).Mul(precisionMultipliers[i-1], tenInt)
	}
}

func (d Decimal) isNeg() bool {
	if d.big != nil {
		return d.big.Sign() < 0
	}
	return (d.lo|d.hi) != 0 && d.meta&flagBit != 0
}

func (d Decimal) toBigInt() *big.Int {
	if d.big != nil {
		return new(big.Int).Set(d.big)
	}
	if (d.lo | d.hi) == 0 {
		return new(big.Int)
	}
	return u128ToBigInt(d.lo, d.hi, d.meta&flagBit != 0)
}

func (d Decimal) borrowBigInt(scratch *big.Int) *big.Int {
	if d.big != nil {
		return d.big
	}
	if (d.lo | d.hi) == 0 {
		return zeroInt
	}
	return setU128BigInt(scratch, d.lo, d.hi, d.meta&flagBit != 0)
}

func (d Decimal) inlineCoefficientInt64() (int64, bool) {
	if d.big != nil || d.hi != 0 || d.lo > stdmath.MaxInt64 {
		return 0, false
	}
	coefficient := int64(d.lo)
	if d.meta&flagBit != 0 {
		coefficient = -coefficient
	}
	return coefficient, true
}

// mulCoefficient multiplies the unscaled coefficient by factor into dst.
func (d Decimal) mulCoefficient(dst, factor *big.Int) {
	if d.big != nil {
		dst.Mul(factor, d.big)
		return
	}
	if coefficient, ok := d.inlineCoefficientInt64(); ok {
		// The short-lived operand from big.NewInt can stay on the stack.
		dst.Mul(factor, big.NewInt(coefficient))
		return
	}
	var scratch big.Int
	dst.Mul(factor, d.borrowBigInt(&scratch))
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
	return newFromInt64(value, 0)
}

// NewFromDecimal returns a deep copy of d. It is provided for API symmetry
// with the other NewFrom* constructors and is equivalent to d.Clone().
func NewFromDecimal(d Decimal) Decimal {
	return d.Clone()
}

// NewFromInt returns a Decimal created from value with precision 0.
func NewFromInt(value int) Decimal {
	return newFromInt64(int64(value), 0)
}

// NewWithPrec returns a Decimal created from value with the given precision.
// It panics if prec is negative.
func NewWithPrec(value int64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	return newFromInt64(value, prec)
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

	return makeFromOwnedBigInt(unscaled, prec), nil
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

	return makeFromOwnedBigInt(quotient, prec), nil
}

// NewWithAppendPrec returns a Decimal created from value with prec trailing zeros appended.
// It panics if prec is negative.
func NewWithAppendPrec(value int64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	if value == 0 {
		return makeZero(prec)
	}
	neg := value < 0
	var mag uint64
	if neg {
		mag = uint64(-value)
	} else {
		mag = uint64(value)
	}
	if prec <= maxU128Pow10 {
		if scaled, ov := u128Mul64(pow10u128[prec], mag); !ov {
			return makeInline(scaled.lo, scaled.hi, neg, prec)
		}
	}
	return makeFromOwnedBigInt(new(big.Int).Mul(big.NewInt(value), safeGetPrecisionMultiplier(prec)), prec)
}

// NewFromUintWithAppendPrec returns a Decimal created from value with prec trailing zeros appended.
// It panics if prec is negative.
func NewFromUintWithAppendPrec(value uint64, prec int) Decimal {
	requireNonNegativePrecision(prec)
	if value == 0 {
		return makeZero(prec)
	}
	if prec <= maxU128Pow10 {
		if scaled, ov := u128Mul64(pow10u128[prec], value); !ov {
			return makeInline(scaled.lo, scaled.hi, false, prec)
		}
	}
	return makeFromOwnedBigInt(new(big.Int).Mul(new(big.Int).SetUint64(value), safeGetPrecisionMultiplier(prec)), prec)
}

// NewFromBigInt returns a Decimal created from value with precision 0.
func NewFromBigInt(value *big.Int) Decimal {
	return NewFromBigIntWithPrec(value, 0)
}

// NewFromBigIntWithPrec returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromBigIntWithPrec(value *big.Int, precision int) Decimal {
	requireNonNegativePrecision(precision)
	sign := value.Sign()
	if sign == 0 {
		return makeZero(precision)
	}
	if value.BitLen() <= 128 {
		lo, hi := bigIntAbsToU128(value)
		return makeInline(lo, hi, sign < 0, precision)
	}
	return Decimal{
		big:  new(big.Int).Set(value),
		meta: uint64(precision),
	}
}

// NewFromInt64 returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromInt64(value int64, precision int) Decimal {
	requireNonNegativePrecision(precision)
	return newFromInt64(value, precision)
}

// NewFromUint64 returns a Decimal created from value with the given precision.
// It panics if precision is negative.
func NewFromUint64(value uint64, precision int) Decimal {
	requireNonNegativePrecision(precision)
	if value == 0 {
		return makeZero(precision)
	}
	return Decimal{
		lo:   value,
		meta: uint64(precision),
	}
}

// NewFromString returns a Decimal parsed from str.
//
// It accepts plain decimal values and scientific notation, and returns an
// error for empty or malformed input. The effective precision implied by the
// fractional digits and the exponent must satisfy |precision| <= 1<<17;
// inputs that would otherwise materialize a 10^|precision| big.Int are
// rejected as malformed to bound parsing cost on untrusted input.
func NewFromString(str string) (Decimal, error) {
	str = strings.TrimSpace(str)
	if len(str) == 0 {
		return Decimal{}, fmt.Errorf("decimal string cannot be empty: %w", ErrInvalidFormat)
	}

	original := str
	neg := str[0] == '-'
	if neg || str[0] == '+' {
		str = str[1:]
	}

	// Up to 19 decimal digits always fit in uint64. Read the integer
	// and fraction directly into the same word while they fit.
	n, i := parseDecimalDigits(str[:min(len(str), decimalChunkDigits)], 0)
	if i == 0 {
		return Decimal{}, invalidMantissa(original, str)
	}
	mag := u128{lo: n}
	overflow := false
	if i == decimalChunkDigits && i < len(str) && str[i]-'0' <= 9 {
		mag, i, overflow = appendDecimalChunks(str, mag, i, false)
	}
	precision := 0
	if i < len(str) && str[i] == '.' {
		frac := str[i+1:]
		if len(frac) <= decimalChunkDigits-i {
			mag.lo, precision = parseDecimalDigits(frac, mag.lo)
		} else {
			mag, precision, overflow = appendDecimalChunks(frac, mag, 0, overflow)
		}
		if precision == 0 {
			return Decimal{}, invalidMantissa(original, str)
		}
		i += precision + 1
	}
	if i < len(str) {
		if str[i] != 'e' && str[i] != 'E' {
			return Decimal{}, invalidMantissa(original, str)
		}
		exp, err := parseExponent(original, str[i+1:])
		if err != nil {
			return Decimal{}, err
		}
		precision -= int(exp)
		str = str[:i]
	}
	if precision > maxParsedPrecision || precision < -maxParsedPrecision {
		return Decimal{}, fmt.Errorf("can't convert %s to decimal: precision %d out of range: %w", str, precision, ErrInvalidFormat)
	}

	if !overflow {
		if mag.isZero() {
			return Zero, nil
		}
		if precision < 0 {
			shift := -precision
			if shift <= maxU128Pow10 {
				if scaled, ov := u128Mul128(mag, pow10u128[shift]); !ov {
					return makeInline(scaled.lo, scaled.hi, neg, 0), nil
				}
			}
		} else {
			return makeInline(mag.lo, mag.hi, neg, precision), nil
		}
	}

	// Only reparse the digits when the mantissa itself overflowed.
	// A large exponent alone can promote the existing coefficient.
	var combined *big.Int
	if overflow {
		digits := str
		if left, right, found := strings.Cut(str, "."); found {
			digits = left + right
		}
		var ok bool
		combined, ok = new(big.Int).SetString(digits, 10)
		if !ok {
			return Decimal{}, fmt.Errorf("failed to set decimal string %s: %w", digits, ErrInvalidFormat)
		}
	} else {
		combined = u128ToBigInt(mag.lo, mag.hi, false)
	}

	if precision < 0 {
		// Convert to integer by multiplying by 10^(-precision)
		combined.Mul(combined, safeGetPrecisionMultiplier(-precision))
		precision = 0
	}

	if neg {
		combined.Neg(combined)
	}

	return makeFromOwnedBigInt(combined, precision), nil
}

// invalidMantissa checks for exponent and decimal point errors first,
// preserving the diagnostics without rescanning valid inputs.
func invalidMantissa(original, str string) error {
	dots := 0
	for i := 0; i < len(str); i++ {
		if str[i] == 'e' || str[i] == 'E' {
			if _, err := parseExponent(original, str[i+1:]); err != nil {
				return err
			}
			str = str[:i]
			break
		}
		if str[i] == '.' {
			dots++
		}
	}
	if len(str) == 0 || dots > 1 || str[0] == '.' || str[len(str)-1] == '.' {
		return fmt.Errorf("can't convert %s to decimal: invalid decimal string: %w", str, ErrInvalidFormat)
	}
	return fmt.Errorf("can't convert %s to decimal: mantissa is not numeric: %w", str, ErrInvalidFormat)
}

func parseExponent(str, expStr string) (int64, error) {
	if len(expStr) == 0 {
		return 0, fmt.Errorf("can't convert %s to decimal: missing exponent: %w", str, ErrInvalidFormat)
	}

	// ParseInt accepts at most one leading sign. Stripping a sign first
	// would allow malformed exponents such as "--2" or "+-2".
	expInt, err := strconv.ParseInt(expStr, 10, 32)
	if err != nil {
		if e, ok := errors.AsType[*strconv.NumError](err); ok && errors.Is(e.Err, strconv.ErrRange) {
			return 0, fmt.Errorf("can't convert %s to decimal: exponent too large: %w", str, ErrInvalidFormat)
		}
		return 0, fmt.Errorf("can't convert %s to decimal: exponent is not numeric: %w", str, ErrInvalidFormat)
	}

	return expInt, nil
}

// appendDecimalChunks consumes digits even after the coefficient exceeds uint128.
func appendDecimalChunks(s string, mag u128, i int, overflow bool) (u128, int, bool) {
	for i < len(s) {
		end := i + min(len(s)-i, decimalChunkDigits)
		chunk, n := parseDecimalDigits(s[i:end], 0)
		if !overflow {
			scaled, mulOverflow := u128Mul64(mag, pow10u128[n].lo)
			var carry uint64
			mag, carry = u128Add(scaled, u128{lo: chunk})
			overflow = mulOverflow || carry != 0
		}
		i += n
		if i < end {
			break
		}
	}
	return mag, i, overflow
}

// parseEightDigits decodes the first eight bytes of s as ASCII digits.
func parseEightDigits(s string) (uint64, bool) {
	x := binary.LittleEndian.Uint64([]byte(s[:8]))
	const zeros = 0x3030303030303030
	// A byte below '0' sets its high bit on subtraction, while one above
	// '9' sets a high bit on addition or subtraction. The first invalid
	// byte cannot receive a carry or borrow from preceding valid digits.
	if ((x+0x4646464646464646)|(x-zeros))&0x8080808080808080 != 0 {
		return 0, false
	}
	// Combine adjacent digits into pairs, then groups of four and eight.
	// Little endian puts the earlier digit in the low byte of each pair.
	x -= zeros
	x = (x*10 + x>>8) & 0x00ff00ff00ff00ff
	x = (x*100 + x>>16) & 0x0000ffff0000ffff
	return uint64(uint32(x*10000 + x>>32)), true
}

// parseDecimalDigits appends the leading ASCII digits of s to n and returns
// the new coefficient and the number of digits consumed. The caller limits
// the total to decimalChunkDigits.
func parseDecimalDigits(s string, n uint64) (uint64, int) {
	i := 0
	for len(s)-i >= 8 {
		chunk, ok := parseEightDigits(s[i:])
		if !ok {
			// Locate the decimal point, exponent or invalid byte below.
			break
		}
		n = n*100_000_000 + chunk
		i += 8
	}
	for ; i < len(s); i++ {
		digit := s[i] - '0'
		if digit > 9 {
			break
		}
		n = n*10 + uint64(digit)
	}
	return n, i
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
	return addSub(d, d2, false)
}

// SafeAdd returns d + d2 and panics if the result is negative.
func (d Decimal) SafeAdd(d2 Decimal) Decimal {
	return d.Add(d2).requireNonNegative()
}

// AddRaw adds i coefficient units, preserving d's precision.
// Its value is d + i*10^(-d.Precision()); for example, 1.23.AddRaw(1) is 1.24.
func (d Decimal) AddRaw(i int64) Decimal {
	return addSubRaw(d, i, false)
}

// Sub returns d - d2, rescaled to the larger precision of the two values.
func (d Decimal) Sub(d2 Decimal) Decimal {
	return addSub(d, d2, true)
}

// SafeSub returns d - d2 and panics if the result is negative.
func (d Decimal) SafeSub(d2 Decimal) Decimal {
	return d.Sub(d2).requireNonNegative()
}

// SubRaw subtracts i coefficient units, preserving d's precision.
// Its value is d - i*10^(-d.Precision()); for example, 1.23.SubRaw(1) is 1.22.
func (d Decimal) SubRaw(i int64) Decimal {
	return addSubRaw(d, i, true)
}

func (d Decimal) rescaleUp(targetPrec int) Decimal {
	curPrec := d.Precision()
	if curPrec == targetPrec {
		return d
	}
	if d.IsZero() {
		return makeZero(targetPrec)
	}
	diff := targetPrec - curPrec
	if d.big == nil && diff <= maxU128Pow10 {
		if scaled, ov := u128Mul128(u128{lo: d.lo, hi: d.hi}, pow10u128[diff]); !ov {
			return makeInline(scaled.lo, scaled.hi, d.meta&flagBit != 0, targetPrec)
		}
	}
	var scratch big.Int
	bi := d.borrowBigInt(&scratch)
	return makeFromOwnedBigInt(new(big.Int).Mul(bi, safeGetPrecisionMultiplier(diff)), targetPrec)
}

func addSub(d, d2 Decimal, sub bool) Decimal {
	p1, p2 := d.Precision(), d2.Precision()
	maxPrec := max(p1, p2)

	if d.IsZero() {
		if d2.IsZero() {
			return makeZero(maxPrec)
		}
		if sub {
			d2 = d2.Neg()
		}
		if p2 < maxPrec {
			return d2.rescaleUp(maxPrec)
		}
		return d2
	}
	if d2.IsZero() {
		if p1 < maxPrec {
			return d.rescaleUp(maxPrec)
		}
		return d
	}

	// Fast path: both operands are inline 128-bit values.
	if d.big == nil && d2.big == nil {
		a := u128{lo: d.lo, hi: d.hi}
		b := u128{lo: d2.lo, hi: d2.hi}
		aNeg := d.meta&flagBit != 0
		bNeg := d2.meta&flagBit != 0
		if sub {
			bNeg = !bNeg
		}
		ok := true
		if p1 < p2 {
			diff := p2 - p1
			if diff <= maxU128Pow10 {
				var ov bool
				a, ov = u128Mul128(a, pow10u128[diff])
				ok = !ov
			} else {
				ok = false
			}
		} else if p2 < p1 {
			diff := p1 - p2
			if diff <= maxU128Pow10 {
				var ov bool
				b, ov = u128Mul128(b, pow10u128[diff])
				ok = !ov
			} else {
				ok = false
			}
		}
		if ok {
			if aNeg == bNeg {
				sum, carry := u128Add(a, b)
				if carry == 0 {
					return makeInline(sum.lo, sum.hi, aNeg, maxPrec)
				}
				return makeFromU128Carry(sum, carry, aNeg, maxPrec)
			}
			cmp := u128Cmp(a, b)
			if cmp == 0 {
				return makeZero(maxPrec)
			}
			if cmp > 0 {
				diff, _ := u128Sub(a, b)
				return makeInline(diff.lo, diff.hi, aNeg, maxPrec)
			}
			diff, _ := u128Sub(b, a)
			return makeInline(diff.lo, diff.hi, bNeg, maxPrec)
		}
	}

	return addSubBig(d, d2, sub)
}

func addSubBig(d, d2 Decimal, sub bool) Decimal {
	p1, p2 := d.Precision(), d2.Precision()
	var s1, s2 big.Int
	var b1, b2 *big.Int
	if coefficient, ok := d.inlineCoefficientInt64(); ok {
		b1 = big.NewInt(coefficient)
	} else {
		b1 = d.borrowBigInt(&s1)
	}
	if coefficient, ok := d2.inlineCoefficientInt64(); ok {
		b2 = big.NewInt(coefficient)
	} else {
		b2 = d2.borrowBigInt(&s2)
	}

	// Align directly into the owned result so the arithmetic can reuse its buffer.
	res := new(big.Int)
	if p1 < p2 {
		res.Mul(b1, safeGetPrecisionMultiplier(p2-p1))
		b1 = res
	} else if p2 < p1 {
		res.Mul(b2, safeGetPrecisionMultiplier(p1-p2))
		b2 = res
	}
	if sub {
		res.Sub(b1, b2)
	} else {
		res.Add(b1, b2)
	}
	return makeFromOwnedBigInt(res, max(p1, p2))
}

func addSubRaw(d Decimal, i int64, sub bool) Decimal {
	prec := d.Precision()
	if i == 0 {
		if d.IsNil() {
			return Zero
		}
		return d
	}
	bNeg := i < 0
	var bMag uint64
	if bNeg {
		bMag = uint64(-i)
	} else {
		bMag = uint64(i)
	}
	if sub {
		bNeg = !bNeg
	}
	if d.IsZero() {
		return makeInline(bMag, 0, bNeg, prec)
	}
	if d.big == nil {
		a := u128{lo: d.lo, hi: d.hi}
		aNeg := d.meta&flagBit != 0
		b := u128{lo: bMag}
		if aNeg == bNeg {
			sum, carry := u128Add(a, b)
			if carry == 0 {
				return makeInline(sum.lo, sum.hi, aNeg, prec)
			}
			return makeFromU128Carry(sum, carry, aNeg, prec)
		}
		cmp := u128Cmp(a, b)
		if cmp == 0 {
			return makeZero(prec)
		}
		if cmp > 0 {
			diff, _ := u128Sub(a, b)
			return makeInline(diff.lo, diff.hi, aNeg, prec)
		}
		diff, _ := u128Sub(b, a)
		return makeInline(diff.lo, diff.hi, bNeg, prec)
	}
	res := new(big.Int).SetInt64(i)
	if sub {
		res.Sub(d.big, res)
	} else {
		res.Add(d.big, res)
	}
	return makeFromOwnedBigInt(res, prec)
}

// Mul returns d * d2 rounded according to roundingMode.
func (d Decimal) Mul(d2 Decimal, roundingMode RoundingMode) Decimal {
	validateRoundingMode(roundingMode)
	p1, p2 := d.Precision(), d2.Precision()
	targetPrec := max(p1, p2)
	if d.IsZero() || d2.IsZero() {
		return makeZero(targetPrec)
	}
	// At max(input scales), only min(input scales) product digits are
	// discarded. Avoid both operand expansion and adding their scales.
	discard := min(p1, p2)

	if d.big == nil && d2.big == nil {
		neg := (d.meta&flagBit != 0) != (d2.meta&flagBit != 0)
		a := u128{lo: d.lo, hi: d.hi}
		b := u128{lo: d2.lo, hi: d2.hi}
		if discard == 0 {
			if prod, ov := u128Mul128(a, b); !ov {
				return makeInline(prod.lo, prod.hi, neg, targetPrec)
			}
		} else if discard >= 78 {
			// |a*b| < 2^256 < 10^78 / 2.
			return finishTinyRounding(neg, targetPrec, roundingMode)
		} else if discard <= maxU128Pow10 {
			prod256 := u128MulWide(a, b)
			div := pow10u128[discard]
			if quo, rem, ov := u256DivU128(prod256, div); !ov {
				return finishDivRounding(quo, rem, div, neg, targetPrec, roundingMode)
			}
		}
	}

	product := multiplyCoefficients(d, d2)
	if discard > 0 && product.Sign() != 0 {
		var remainder big.Int
		divisor := safeGetPrecisionMultiplier(discard)
		product.QuoRem(product, divisor, &remainder)
		if remainder.Sign() != 0 {
			applyDivisionRounding(product, &remainder, divisor, roundingMode)
		}
	}
	return makeFromOwnedBigInt(product, targetPrec)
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
	if d.IsZero() || d2.IsZero() {
		return makeZero(prec)
	}
	p1, p2 := d.Precision(), d2.Precision()
	// Two nonnegative int scales fit in uint even when their int sum overflows.
	scale := uint(p1) + uint(p2)

	if d.big == nil && d2.big == nil {
		neg := (d.meta&flagBit != 0) != (d2.meta&flagBit != 0)
		a := u128{lo: d.lo, hi: d.hi}
		b := u128{lo: d2.lo, hi: d2.hi}
		if scale == uint(prec) {
			if prod, ov := u128Mul128(a, b); !ov {
				return makeInline(prod.lo, prod.hi, neg, prec)
			}
		} else if scale < uint(prec) {
			pad := uint(prec) - scale
			if pad <= maxU128Pow10 {
				if prod, ov1 := u128Mul128(a, b); !ov1 {
					if scaled, ov2 := u128Mul128(prod, pow10u128[pad]); !ov2 {
						return makeInline(scaled.lo, scaled.hi, neg, prec)
					}
				}
			}
		} else {
			discard := scale - uint(prec)
			if discard >= 78 {
				// |a*b| < 2^256 < 10^78 / 2.
				return finishTinyRounding(neg, prec, roundingMode)
			}
			if discard <= maxU128Pow10 {
				prod256 := u128MulWide(a, b)
				div := pow10u128[discard]
				if quo, rem, ov := u256DivU128(prod256, div); !ov {
					return finishDivRounding(quo, rem, div, neg, prec, roundingMode)
				}
			}
		}
	}

	product := multiplyCoefficients(d, d2)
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
	return makeFromOwnedBigInt(product, prec)
}

// MulDown returns d * d2 rounded down.
func (d Decimal) MulDown(d2 Decimal) Decimal {
	return d.Mul(d2, RoundDown)
}

// MulExact returns d * d2 without rounding, using the sum of input precisions.
func (d Decimal) MulExact(d2 Decimal) Decimal {
	p1, p2 := d.Precision(), d2.Precision()
	if p1 > stdmath.MaxInt32 || p2 > stdmath.MaxInt32-p1 {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	targetPrec := p1 + p2
	if d.IsZero() || d2.IsZero() {
		return makeZero(targetPrec)
	}
	if d.big == nil && d2.big == nil {
		if prod, ov := u128Mul128(u128{lo: d.lo, hi: d.hi}, u128{lo: d2.lo, hi: d2.hi}); !ov {
			neg := (d.meta&flagBit != 0) != (d2.meta&flagBit != 0)
			return makeInline(prod.lo, prod.hi, neg, targetPrec)
		}
	}
	// Both operands are nonzero, and either a coefficient or the product exceeds uint128.
	return Decimal{big: multiplyCoefficients(d, d2), meta: uint64(targetPrec)}
}

func multiplyCoefficients(d, d2 Decimal) *big.Int {
	product := new(big.Int)
	switch {
	case d.big != nil:
		d2.mulCoefficient(product, d.big)
	case d2.big != nil:
		d.mulCoefficient(product, d2.big)
	default:
		var s1, s2 big.Int
		product.Mul(d.borrowBigInt(&s1), d2.borrowBigInt(&s2))
	}
	return product
}

// QuoWithPrec returns d / d2 rounded to prec decimal places using roundingMode.
// It panics if prec is negative, d2 is zero, or roundingMode is invalid.
func (d Decimal) QuoWithPrec(d2 Decimal, prec int, roundingMode RoundingMode) Decimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	if d2.IsZero() {
		panic(ErrDivideByZero)
	}
	if d.IsZero() {
		return makeZero(prec)
	}

	// Compute the coefficient at the requested scale directly. Rounding at
	// the input scale first can turn a non-tie into a tie at the final scale.
	p1, p2 := d.Precision(), d2.Precision()
	shift := prec - p1
	if shift > stdmath.MaxInt-p2 {
		panic(fmt.Errorf("division scale overflow: %w", ErrOverflow))
	}
	shift += p2

	if d.big == nil && d2.big == nil {
		neg := (d.meta&flagBit != 0) != (d2.meta&flagBit != 0)
		num := u128{lo: d.lo, hi: d.hi}
		den := u128{lo: d2.lo, hi: d2.hi}
		if shift == 0 {
			quo, rem := u128Div128(num, den)
			return finishDivRounding(quo, rem, den, neg, prec, roundingMode)
		}
		if shift > 0 {
			if shift <= maxU128Pow10 {
				num256 := u128MulWide(num, pow10u128[shift])
				if quo, rem, ov := u256DivU128(num256, den); !ov {
					return finishDivRounding(quo, rem, den, neg, prec, roundingMode)
				}
			}
		} else {
			negShift := -shift
			if negShift > maxU128Pow10 {
				// 2*num < 2^129 < 10^39 <= den * 10^(-shift).
				return finishTinyRounding(neg, prec, roundingMode)
			}
			den256 := u128MulWide(den, pow10u128[negShift])
			if (den256[2] | den256[3]) == 0 {
				scaledDen := u128{lo: den256[0], hi: den256[1]}
				quo, rem := u128Div128(num, scaledDen)
				return finishDivRounding(quo, rem, scaledDen, neg, prec, roundingMode)
			}
			// den256 >= 2^128 > num, so truncated quotient is 0 and rem = num != 0.
			twiceNum := u256{
				num.lo << 1,
				(num.hi << 1) | (num.lo >> 63),
				num.hi >> 63,
				0,
			}
			cmp := u256Cmp(twiceNum, den256)
			return finishZeroQuoRounding(cmp, neg, prec, roundingMode)
		}
	}

	var s1, s2 big.Int
	num := d.borrowBigInt(&s1)
	den := d2.borrowBigInt(&s2)
	if shift > 0 {
		num = new(big.Int).Mul(num, safeGetPrecisionMultiplier(shift))
	} else if shift < 0 {
		den = new(big.Int).Mul(den, safeGetPrecisionMultiplier(-shift))
	}
	quo, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() != 0 {
		applyDivisionRounding(quo, rem, den, roundingMode)
	}
	return makeFromOwnedBigInt(quo, prec)
}

// Quo returns d / d2 rounded according to roundingMode.
// It panics if d2 is zero or roundingMode is invalid.
func (d Decimal) Quo(d2 Decimal, roundingMode RoundingMode) Decimal {
	return d.QuoWithPrec(d2, max(d.Precision(), d2.Precision()), roundingMode)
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
	return d.Rescale(prec, RoundCeiling)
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
	if d2.IsZero() {
		panic(ErrDivideByZero)
	}
	p1, p2 := d.Precision(), d2.Precision()
	maxPrec := max(p1, p2)
	if d.IsZero() {
		return Zero, makeZero(maxPrec)
	}

	if d.big == nil && d2.big == nil {
		a := u128{lo: d.lo, hi: d.hi}
		b := u128{lo: d2.lo, hi: d2.hi}
		aNeg := d.meta&flagBit != 0
		bNeg := d2.meta&flagBit != 0
		ok := true
		if p1 < p2 {
			diff := p2 - p1
			if diff <= maxU128Pow10 {
				var ov bool
				a, ov = u128Mul128(a, pow10u128[diff])
				ok = !ov
			} else {
				ok = false
			}
		} else if p2 < p1 {
			diff := p1 - p2
			if diff <= maxU128Pow10 {
				var ov bool
				b, ov = u128Mul128(b, pow10u128[diff])
				ok = !ov
			} else {
				ok = false
			}
		}
		if ok {
			q, r := u128Div128(a, b)
			return makeInline(q.lo, q.hi, aNeg != bNeg, 0), makeInline(r.lo, r.hi, aNeg, maxPrec)
		}
	}

	d1, d2, maxPrec := rescalePair(d, d2)
	var s1, s2 big.Int
	quo, rem := new(big.Int).QuoRem(d1.borrowBigInt(&s1), d2.borrowBigInt(&s2), new(big.Int))
	return makeFromOwnedBigInt(quo, 0), makeFromOwnedBigInt(rem, maxPrec)
}

// Mod returns the same remainder component as QuoRem (truncated division).
// It panics if d2 is zero.
func (d Decimal) Mod(d2 Decimal) Decimal {
	_, rem := d.QuoRem(d2)
	return rem
}

// IntPart returns the integer part of d.
func (d Decimal) IntPart() *big.Int {
	if d.IsZero() {
		return new(big.Int)
	}
	prec := d.Precision()
	if prec == 0 {
		return d.toBigInt()
	}
	if d.big == nil {
		if prec > maxU128Pow10 {
			return new(big.Int)
		}
		q, _ := u128Div128(u128{lo: d.lo, hi: d.hi}, pow10u128[prec])
		return u128ToBigInt(q.lo, q.hi, d.meta&flagBit != 0)
	}
	if prec >= d.big.BitLen() {
		// |coefficient| < 2^BitLen <= 10^prec, so the integer part is zero.
		return new(big.Int)
	}
	return new(big.Int).Quo(d.big, safeGetPrecisionMultiplier(prec))
}

// Remainder returns the integer part truncated toward zero and the signed
// fractional coefficient at d's scale. The returned integers are independent.
func (d Decimal) Remainder() (intPart *big.Int, fractionPart *big.Int) {
	if d.IsZero() {
		return new(big.Int), new(big.Int)
	}
	prec := d.Precision()
	if prec == 0 {
		return d.toBigInt(), new(big.Int)
	}
	if d.big == nil {
		if prec > maxU128Pow10 {
			return new(big.Int), d.toBigInt()
		}
		q, r := u128Div128(u128{lo: d.lo, hi: d.hi}, pow10u128[prec])
		neg := d.meta&flagBit != 0
		return u128ToBigInt(q.lo, q.hi, neg), u128ToBigInt(r.lo, r.hi, neg)
	}
	if prec >= d.big.BitLen() {
		// |coefficient| < 2^BitLen <= 10^prec, so division is unnecessary.
		return new(big.Int), d.toBigInt()
	}
	return new(big.Int).QuoRem(d.big, safeGetPrecisionMultiplier(prec), new(big.Int))
}

// Power returns d raised to power at d's precision using RoundHalfEven.
// Only the final result is rounded; zero to the zeroth power is defined as 1.
// It panics on a negative power of zero or when an exact
// intermediate would exceed the supported precision or integer bit length.
func (d Decimal) Power(power int64) Decimal {
	d = initializeIfNeeded(d)
	prec := d.Precision()
	if power == 0 {
		return One.Rescale(prec, RoundUnnecessary)
	}
	if d.IsZero() {
		if power < 0 {
			panic(ErrDivideByZero)
		}
		return makeZero(prec)
	}
	// Strip redundant scale before exponentiation, including the +/-1 cases.
	base := d.StripTrailingZeros()
	basePrec := base.Precision()
	magnitude := uint64(power)
	if power < 0 {
		magnitude = uint64(-(power + 1)) + 1
	}
	if basePrec == 0 && base.big == nil && base.hi == 0 && base.lo == 1 {
		result := One
		if base.IsNegative() && magnitude%2 != 0 {
			result = result.Neg()
		}
		return result.Rescale(prec, RoundUnnecessary)
	}
	// MulExact already limits intermediate scales to MaxInt32. Check before
	// exponentiation as well, so MinInt64 cannot wrap or request an impossible
	// big.Int allocation. Apply the same bound to the coefficient's bit length.
	size := max(1, basePrec, base.BitLen())
	if magnitude > uint64(stdmath.MaxInt32)/uint64(size) {
		panic(fmt.Errorf("power overflow: %w", ErrOverflow))
	}
	var scratch big.Int
	coeff := new(big.Int).Exp(base.borrowBigInt(&scratch), new(big.Int).SetUint64(magnitude), nil)
	exact := makeFromOwnedBigInt(coeff, basePrec*int(magnitude))
	if power < 0 {
		return One.QuoWithPrec(exact, prec, RoundHalfEven)
	}
	return exact.Rescale(prec, RoundHalfEven)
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
	return d.Rescale(prec, RoundDown)
}

// Rescale returns d rescaled to prec decimal places using roundingMode.
// It panics if prec is negative or roundingMode is invalid.
func (d Decimal) Rescale(prec int, roundingMode RoundingMode) Decimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(roundingMode)
	if d.IsZero() {
		return makeZero(prec)
	}
	curPrec := d.Precision()
	if curPrec == prec {
		return d
	}

	diff := curPrec - prec
	if diff < 0 {
		// Increasing scale is exact.
		return d.rescaleUp(prec)
	}

	if d.big == nil {
		neg := d.meta&flagBit != 0
		if diff > maxU128Pow10 {
			// |mag| < 2^128 < 10^39 / 2.
			return finishTinyRounding(neg, prec, roundingMode)
		}
		div := pow10u128[diff]
		quo, rem := u128Div128(u128{lo: d.lo, hi: d.hi}, div)
		return finishDivRounding(quo, rem, div, neg, prec, roundingMode)
	}

	rounded := roundBigInt(d.big, diff, roundingMode)
	return makeFromOwnedBigInt(rounded, prec)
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
	curPrec := d.Precision()
	if places < 0 && int64(curPrec) > stdmath.MaxInt64+int64(places) {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	targetPrec := int64(curPrec) - int64(places)
	if targetPrec < 0 {
		if d.IsZero() {
			return Zero
		}
		shift := int(-targetPrec)
		if d.big == nil && shift <= maxU128Pow10 {
			if scaled, ov := u128Mul128(u128{lo: d.lo, hi: d.hi}, pow10u128[shift]); !ov {
				return makeInline(scaled.lo, scaled.hi, d.meta&flagBit != 0, 0)
			}
		}
		var scratch big.Int
		return makeFromOwnedBigInt(new(big.Int).Mul(d.borrowBigInt(&scratch), safeGetPrecisionMultiplier(shift)), 0)
	}
	if targetPrec > stdmath.MaxInt32 {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	d.meta = (d.meta & flagBit) | uint64(targetPrec)
	return d
}

// StripTrailingZeros returns a Decimal which is numerically equal to this one
// but with any trailing zeros removed from the representation.
func (d Decimal) StripTrailingZeros() Decimal {
	if d.IsZero() {
		return Zero
	}
	prec := d.Precision()
	if prec == 0 {
		return d
	}

	if d.big == nil {
		neg := d.meta&flagBit != 0
		if d.hi == 0 {
			v := d.lo
			if v%10 != 0 {
				return d
			}
			k := 0
			for k < prec && v%10 == 0 {
				v /= 10
				k++
			}
			return makeInline(v, 0, neg, prec-k)
		}
		mag := u128{lo: d.lo, hi: d.hi}
		q, r := u128Div64(mag, 10)
		if r != 0 {
			return d
		}
		mag = q
		k := 1
		const pow10_9 uint64 = 1_000_000_000
		for prec-k >= 9 {
			q, r = u128Div64(mag, pow10_9)
			if r != 0 {
				break
			}
			mag = q
			k += 9
		}
		for k < prec {
			q, r = u128Div64(mag, 10)
			if r != 0 {
				break
			}
			mag = q
			k++
		}
		return makeInline(mag.lo, mag.hi, neg, prec-k)
	}

	// Large numbers: pre-allocate quo and mod, then binary search.
	quo := new(big.Int)
	mod := new(big.Int)

	// Quick check: if last digit is non-zero, no trailing zeros.
	quo.QuoRem(d.big, tenInt, mod)
	if mod.Sign() != 0 {
		return d
	}

	// Binary search for the number of trailing zeros k (known k >= 1).
	// 10^k > 2^(3*k), so the coefficient bounds the possible tail
	// independently of its scale. This also keeps midpoints from overflowing.
	lo, hi := 1, min(prec, (d.big.BitLen()-1)/3)
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		quo.QuoRem(d.big, safeGetPrecisionMultiplier(mid), mod)
		if mod.Sign() == 0 {
			lo = mid
		} else {
			hi = mid - 1
		}
	}

	value := new(big.Int).Quo(d.big, safeGetPrecisionMultiplier(lo))
	return makeFromOwnedBigInt(value, prec-lo)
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
	lower, _ := bits.Mul64(uint64(d.BitLen()-1), log10TwoFixed)
	digits := int(lower) + 1
	if figures > digits {
		return d
	}
	if d.big == nil {
		if digits <= maxU128Pow10 && u128Cmp(u128{lo: d.lo, hi: d.hi}, pow10u128[digits]) >= 0 {
			digits++
		}
	} else if d.big.CmpAbs(safeGetPrecisionMultiplier(digits)) >= 0 {
		digits++
	}
	if figures == digits {
		return d
	}
	discard := digits - figures
	curPrec := d.Precision()
	targetPrec := curPrec - discard
	if targetPrec >= 0 {
		return d.Rescale(targetPrec, roundingMode)
	}

	// Round to tens/hundreds/etc. when significant figures fall within the integer part.
	if d.big == nil && discard <= maxU128Pow10 {
		neg := d.meta&flagBit != 0
		div := pow10u128[discard]
		quo, rem := u128Div128(u128{lo: d.lo, hi: d.hi}, div)
		rounded := finishDivRounding(quo, rem, div, neg, 0, roundingMode)
		shift := -targetPrec
		if rounded.big == nil && shift <= maxU128Pow10 {
			if scaled, ov := u128Mul128(u128{lo: rounded.lo, hi: rounded.hi}, pow10u128[shift]); !ov {
				return makeInline(scaled.lo, scaled.hi, rounded.isNeg(), 0)
			}
		}
		var rs big.Int
		return makeFromOwnedBigInt(new(big.Int).Mul(rounded.borrowBigInt(&rs), safeGetPrecisionMultiplier(shift)), 0)
	}

	var scratch big.Int
	rounded := roundBigInt(d.borrowBigInt(&scratch), discard, roundingMode)
	rounded.Mul(rounded, safeGetPrecisionMultiplier(-targetPrec))
	return makeFromOwnedBigInt(rounded, 0)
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
	p1, p2 := d.Precision(), d2.Precision()
	if p1 == p2 {
		if d.big == nil && d2.big == nil {
			c := u128Cmp(u128{lo: d.lo, hi: d.hi}, u128{lo: d2.lo, hi: d2.hi})
			if sign < 0 {
				return -c
			}
			return c
		}
		if d.big != nil && d2.big != nil {
			return d.big.Cmp(d2.big)
		}
		// Normalization invariant: big != nil strictly exceeds any inline uint128.
		if d.big != nil {
			return sign
		}
		return -sign
	}
	swapped := false
	if p1 > p2 {
		d, d2 = d2, d
		p1, p2 = p2, p1
		sign = -sign
		swapped = true
	}
	// Here d has the smaller scale (p1 < p2).
	shift := p2 - p1
	if d.big == nil && d2.big == nil {
		if shift > maxU128Pow10 {
			// |d| * 10^shift >= 10^39 > 2^128 > |d2|.
			return sign
		}
		scaled, ov := u128Mul128(u128{lo: d.lo, hi: d.hi}, pow10u128[shift])
		if ov {
			// |d| * 10^shift >= 2^128 > |d2|.
			return sign
		}
		c := u128Cmp(scaled, u128{lo: d2.lo, hi: d2.hi})
		if sign < 0 {
			return -c
		}
		return c
	}
	// Bound rescaled magnitude using 2^(3*shift) < 10^shift < 2^(4*shift),
	// without constructing 10^shift or overflowing native integers.
	gap := d2.BitLen() - d.BitLen()
	if gap < 0 || shift > gap/3 {
		return sign
	}
	if gap > 0 && shift <= (gap-1)/4 {
		return -sign
	}
	var s1, s2 big.Int
	b1 := new(big.Int).Mul(d.borrowBigInt(&s1), safeGetPrecisionMultiplier(shift))
	c := b1.Cmp(d2.borrowBigInt(&s2))
	if swapped {
		return -c
	}
	return c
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
	if d.big != nil {
		return d.big.Sign()
	}
	if (d.lo | d.hi) == 0 {
		return 0
	}
	if d.meta&flagBit != 0 {
		return -1
	}
	return 1
}

// IsNegative returns true if d is negative.
func (d Decimal) IsNegative() bool {
	return d.Sign() < 0
}

// IsNil returns true if d has no underlying value.
func (d Decimal) IsNil() bool {
	return d.big == nil && (d.lo|d.hi) == 0 && d.meta&flagBit == 0
}

// IsZero returns true if d is zero or nil.
func (d Decimal) IsZero() bool {
	return d.big == nil && (d.lo|d.hi) == 0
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
	if d.IsZero() {
		return true
	}
	prec := d.Precision()
	if prec == 0 {
		return true
	}
	if d.big == nil {
		if prec > maxU128Pow10 {
			return false
		}
		_, rem := u128Div128(u128{lo: d.lo, hi: d.hi}, pow10u128[prec])
		return rem.isZero()
	}
	if prec >= d.big.BitLen() {
		return false
	}
	var remainder big.Int
	return remainder.Rem(d.big, safeGetPrecisionMultiplier(prec)).Sign() == 0
}

// HasFraction returns true if d has a fractional part.
func (d Decimal) HasFraction() bool {
	return !d.IsInteger()
}

// Neg returns the negated decimal.
func (d Decimal) Neg() Decimal {
	if d.big != nil {
		return Decimal{big: new(big.Int).Neg(d.big), meta: d.meta}
	}
	if (d.lo | d.hi) == 0 {
		return makeZero(d.Precision())
	}
	d.meta ^= flagBit
	return d
}

// Abs returns the absolute value of d.
func (d Decimal) Abs() Decimal {
	if d.big != nil {
		if d.big.Sign() < 0 {
			return Decimal{big: new(big.Int).Neg(d.big), meta: d.meta}
		}
		return d
	}
	if (d.lo | d.hi) == 0 {
		return makeZero(d.Precision())
	}
	d.meta &^= flagBit
	return d
}

// BigInt returns a copy of the underlying big.Int value.
func (d Decimal) BigInt() *big.Int {
	return d.toBigInt()
}

// BigRat returns d as an exact rational value.
func (d Decimal) BigRat() *big.Rat {
	prec := d.Precision()
	var scratch big.Int
	// big.Rat.SetFrac copies its inputs internally, so passing the borrowed
	// coefficient and cached precision multiplier directly is safe.
	return new(big.Rat).SetFrac(d.borrowBigInt(&scratch), safeGetPrecisionMultiplier(prec))
}

// Float64 returns the nearest float64 value for d and whether it is exact.
func (d Decimal) Float64() (float64, bool) {
	if d.IsZero() {
		return 0, true
	}
	prec := d.Precision()
	var scratch big.Int
	bi := d.borrowBigInt(&scratch)
	if prec == 0 {
		value, accuracy := bi.Float64()
		return value, accuracy == big.Exact
	}
	rat := new(big.Rat).SetFrac(bi, safeGetPrecisionMultiplier(prec))
	return rat.Float64()
}

// Float32 returns the nearest float32 value for d and whether it is exact.
func (d Decimal) Float32() (float32, bool) {
	if d.IsZero() {
		return 0, true
	}
	prec := d.Precision()
	var scratch big.Int
	bi := d.borrowBigInt(&scratch)
	if prec == 0 {
		// SetInt represents the integer exactly; Float32 rounds just once.
		// Going through Float64 could lose which side of a Float32 midpoint it is on.
		value, accuracy := new(big.Float).SetInt(bi).Float32()
		return value, accuracy == big.Exact
	}
	rat := new(big.Rat).SetFrac(bi, safeGetPrecisionMultiplier(prec))
	return rat.Float32()
}

// Int64 returns d as an int64 if it is an exact integer in range.
func (d Decimal) Int64() (int64, bool) {
	if d.IsZero() {
		return 0, true
	}
	prec := d.Precision()
	if d.big == nil {
		mag := u128{lo: d.lo, hi: d.hi}
		neg := d.meta&flagBit != 0
		if prec > 0 {
			if prec > maxU128Pow10 {
				return 0, false
			}
			q, r := u128Div128(mag, pow10u128[prec])
			if !r.isZero() {
				return 0, false
			}
			mag = q
		}
		if mag.hi != 0 {
			return 0, false
		}
		if neg {
			if mag.lo > 1<<63 {
				return 0, false
			}
			return -int64(mag.lo), true
		}
		if mag.lo > stdmath.MaxInt64 {
			return 0, false
		}
		return int64(mag.lo), true
	}
	if prec == 0 {
		return 0, false
	}
	if prec >= d.big.BitLen() {
		return 0, false
	}
	var intPart, fractionPart big.Int
	intPart.QuoRem(d.big, safeGetPrecisionMultiplier(prec), &fractionPart)
	if fractionPart.Sign() != 0 || !intPart.IsInt64() {
		return 0, false
	}
	return intPart.Int64(), true
}

// Uint64 returns d as a uint64 if it is a non-negative exact integer in range.
func (d Decimal) Uint64() (uint64, bool) {
	if d.IsZero() {
		return 0, true
	}
	if d.isNeg() {
		return 0, false
	}
	prec := d.Precision()
	if d.big == nil {
		mag := u128{lo: d.lo, hi: d.hi}
		if prec > 0 {
			if prec > maxU128Pow10 {
				return 0, false
			}
			q, r := u128Div128(mag, pow10u128[prec])
			if !r.isZero() {
				return 0, false
			}
			mag = q
		}
		if mag.hi != 0 {
			return 0, false
		}
		return mag.lo, true
	}
	if prec == 0 {
		return 0, false
	}
	if prec >= d.big.BitLen() {
		return 0, false
	}
	var intPart, fractionPart big.Int
	intPart.QuoRem(d.big, safeGetPrecisionMultiplier(prec), &fractionPart)
	if fractionPart.Sign() != 0 || !intPart.IsUint64() {
		return 0, false
	}
	return intPart.Uint64(), true
}

// BitLen returns the bit length of d's underlying integer representation.
func (d Decimal) BitLen() int {
	if d.big != nil {
		return d.big.BitLen()
	}
	return u128{lo: d.lo, hi: d.hi}.bitLen()
}

// Precision returns the number of decimal places in d.
func (d Decimal) Precision() int {
	return int(d.meta & precMask)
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
	maxPrec = max(d1.Precision(), d2.Precision())
	rescaledD1 = d1.RescaleDown(maxPrec)
	rescaledD2 = d2.RescaleDown(maxPrec)
	return
}

func initializeIfNeeded(value Decimal) Decimal {
	if value.IsNil() {
		return Zero
	}
	return value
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
	if d.big == nil {
		return d
	}
	return Decimal{big: new(big.Int).Set(d.big), meta: d.meta}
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
		var scratch big.Int
		core = dInit.borrowBigInt(&scratch).Text(2) + "p-" + strconv.Itoa(dInit.Precision())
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
	if abs.big == nil {
		var buf [40]byte
		b := appendU128Decimal(buf[:0], u128{lo: abs.lo, hi: abs.hi})
		exp = len(b) - 1 - abs.Precision()
		end := len(b)
		for end > 0 && b[end-1] == '0' {
			end--
		}
		return string(b[:end]), exp
	}
	digits = abs.big.Text(10)
	exp = len(digits) - 1 - abs.Precision()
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
			return scientificDigits(digits, exp, len(digits)-1, upper, d.IsNegative())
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
