package decimal

import (
	"math/big"
	"math/bits"
	"strconv"
)

const (
	// flagBit occupies bit 63 of Decimal.meta.
	//   - When big == nil && (lo|hi) != 0: bit 63 is the sign bit (1 = negative).
	//   - When big == nil && (lo|hi) == 0: bit 63 distinguishes initialized zero (1)
	//     from the uninitialized Go zero value Decimal{} (0).
	//   - When big != nil: bit 63 is always 0 (sign lives in big).
	flagBit uint64 = 1 << 63

	// precMask extracts the non-negative decimal precision (bits 0..62, up to math.MaxInt).
	precMask uint64 = ^flagBit

	// maxU128Pow10 is the largest k such that 10^k fits in uint128 (10^38 < 2^128 < 10^39).
	maxU128Pow10 = 38

	// pow10_19 is 10^19, the largest power of 10 that fits in uint64.
	pow10_19 uint64 = 10_000_000_000_000_000_000
)

// u128 is an unsigned 128-bit integer stored as (lo, hi) in little-endian word order.
type u128 struct {
	lo uint64
	hi uint64
}

// u256 is an unsigned 256-bit integer in little-endian word order (w[0] is LSB).
type u256 [4]uint64

// pow10u128 stores exact powers 10^0 .. 10^38 as compile-time-safe u128 values.
// Initialized in init() before any caller can invoke package functions.
var pow10u128 [maxU128Pow10 + 1]u128

const smallsDigits = "00010203040506070809" +
	"10111213141516171819" +
	"20212223242526272829" +
	"30313233343536373839" +
	"40414243444546474849" +
	"50515253545556575859" +
	"60616263646566676869" +
	"70717273747576777879" +
	"80818283848586878889" +
	"90919293949596979899"

func initPow10Table() {
	pow10u128[0] = u128{lo: 1}
	for i := 1; i <= maxU128Pow10; i++ {
		pow10u128[i], _ = u128Mul64(pow10u128[i-1], 10)
	}
}

func (u u128) isZero() bool {
	return (u.lo | u.hi) == 0
}

func (u u128) bitLen() int {
	if u.hi != 0 {
		return 64 + bits.Len64(u.hi)
	}
	return bits.Len64(u.lo)
}

func u128Cmp(a, b u128) int {
	if a.hi != b.hi {
		if a.hi < b.hi {
			return -1
		}
		return 1
	}
	if a.lo < b.lo {
		return -1
	}
	if a.lo > b.lo {
		return 1
	}
	return 0
}

func u128Add(a, b u128) (u128, uint64) {
	lo, c := bits.Add64(a.lo, b.lo, 0)
	hi, carry := bits.Add64(a.hi, b.hi, c)
	return u128{lo: lo, hi: hi}, carry
}

func u128Add1(a u128) (u128, uint64) {
	lo, c := bits.Add64(a.lo, 1, 0)
	hi, carry := bits.Add64(a.hi, 0, c)
	return u128{lo: lo, hi: hi}, carry
}

func u128Sub(a, b u128) (u128, uint64) {
	lo, br := bits.Sub64(a.lo, b.lo, 0)
	hi, borrow := bits.Sub64(a.hi, b.hi, br)
	return u128{lo: lo, hi: hi}, borrow
}

func u128Mul64(a u128, b uint64) (u128, bool) {
	hi0, lo := bits.Mul64(a.lo, b)
	if a.hi == 0 {
		return u128{lo: lo, hi: hi0}, false
	}
	hi1, mid := bits.Mul64(a.hi, b)
	hi, c := bits.Add64(hi0, mid, 0)
	return u128{lo: lo, hi: hi}, (hi1 | c) != 0
}

func u128Mul128(a, b u128) (u128, bool) {
	if b.hi == 0 {
		return u128Mul64(a, b.lo)
	}
	if a.hi == 0 {
		return u128Mul64(b, a.lo)
	}
	// Both operands are >= 2^64, so their product is >= 2^128.
	return u128{}, true
}

// u128MulWide computes the exact 256-bit product a * b.
func u128MulWide(a, b u128) u256 {
	var p u256
	// Fast path when both fit in 64 bits.
	if (a.hi | b.hi) == 0 {
		p[1], p[0] = bits.Mul64(a.lo, b.lo)
		return p
	}
	// Partial products:
	//   a.lo * b.lo -> (p1_a, p0)
	//   a.lo * b.hi -> (p2_a, p1_b)
	//   a.hi * b.lo -> (p2_b, p1_c)
	//   a.hi * b.hi -> (p3_a, p2_c)
	hi00, lo00 := bits.Mul64(a.lo, b.lo)
	hi01, lo01 := bits.Mul64(a.lo, b.hi)
	hi10, lo10 := bits.Mul64(a.hi, b.lo)
	hi11, lo11 := bits.Mul64(a.hi, b.hi)

	p[0] = lo00

	s1, c1a := bits.Add64(hi00, lo01, 0)
	s1, c1b := bits.Add64(s1, lo10, 0)
	p[1] = s1

	s2, c2a := bits.Add64(hi01, hi10, c1a)
	s2, c2b := bits.Add64(s2, lo11, c1b)
	p[2] = s2

	p[3] = hi11 + c2a + c2b
	return p
}

// u128Div64 computes quotient and remainder of n / d where d > 0.
func u128Div64(n u128, d uint64) (u128, uint64) {
	if n.hi < d {
		qlo, rem := bits.Div64(n.hi, n.lo, d)
		return u128{lo: qlo}, rem
	}
	qhi, r1 := bits.Div64(0, n.hi, d)
	qlo, rem := bits.Div64(r1, n.lo, d)
	return u128{lo: qlo, hi: qhi}, rem
}

// u128Div128 computes quotient and remainder of n / d where d > 0.
func u128Div128(n, d u128) (u128, u128) {
	if d.hi == 0 {
		q, r := u128Div64(n, d.lo)
		return q, u128{lo: r}
	}
	if u128Cmp(n, d) < 0 {
		return u128{}, n
	}
	// Since d >= 2^64 and n < 2^128, quotient fits in uint64.
	// Use Hacker's Delight normalized 128-by-128 division estimate + exact correction.
	s := uint(bits.LeadingZeros64(d.hi))
	var d1 uint64
	if s == 0 {
		d1 = d.hi
	} else {
		d1 = (d.hi << s) | (d.lo >> (64 - s))
	}
	// With B = 2^64, the two floors give q = floor(n / (d1 * 2^(64-s))).
	// That denominator is d rounded down to a multiple of 2^(64-s),
	// so q starts at or above the true quotient and only needs to decrease.
	q1, _ := bits.Div64(n.hi>>1, (n.hi<<63)|(n.lo>>1), d1)
	q := q1 >> (63 - s)

	prod, ov := u128Mul64(d, q)
	for ov || u128Cmp(prod, n) > 0 {
		q--
		if ov {
			prod, ov = u128Mul64(d, q)
		} else {
			prod, _ = u128Sub(prod, d)
		}
	}
	rem, _ := u128Sub(n, prod)
	return u128{lo: q}, rem
}

// div192by128 computes (q, r) such that (u2<<128 | u1<<64 | u0) = q*d + r,
// assuming d.hi != 0 and u128{lo: u1, hi: u2} < d (so q < 2^64).
// Implements normalized Knuth Algorithm D for a 2-limb divisor.
func div192by128(u2, u1, u0 uint64, d u128) (uint64, u128) {
	s := uint(bits.LeadingZeros64(d.hi))
	var v1, v0, un2, un1, un0 uint64
	if s == 0 {
		v1, v0 = d.hi, d.lo
		un2, un1, un0 = u2, u1, u0
	} else {
		v1 = (d.hi << s) | (d.lo >> (64 - s))
		v0 = d.lo << s
		un2 = (u2 << s) | (u1 >> (64 - s))
		un1 = (u1 << s) | (u0 >> (64 - s))
		un0 = u0 << s
	}

	var qhat, rhat, c uint64
	if un2 == v1 {
		qhat = ^uint64(0)
		rhat, c = bits.Add64(un1, v1, 0)
	} else {
		qhat, rhat = bits.Div64(un2, un1, v1)
	}

	if c == 0 {
		for {
			pHi, pLo := bits.Mul64(qhat, v0)
			if pHi < rhat || (pHi == rhat && pLo <= un0) {
				break
			}
			qhat--
			rhat, c = bits.Add64(rhat, v1, 0)
			if c != 0 {
				break
			}
		}
	}

	// For B = 2^64, the trial starts at min(B-1, floor((un2*B+un1)/v1)),
	// an upper bound on the quotient digit. With rhat = un2*B+un1-qhat*v1,
	// D3 decrements exactly while qhat*v0 > rhat*B+un0, i.e. while the
	// full product exceeds the dividend. If rhat carries, the inequality
	// is false because qhat*v0 < B^2. Thus the digit is exact, no D6
	// add-back is needed, and the remainder fits in the low two limbs.
	m0Hi, p0 := bits.Mul64(qhat, v0)
	_, m1Lo := bits.Mul64(qhat, v1)
	p1 := m1Lo + m0Hi
	r0, b0 := bits.Sub64(un0, p0, 0)
	r1, _ := bits.Sub64(un1, p1, b0)

	if s == 0 {
		return qhat, u128{lo: r0, hi: r1}
	}
	return qhat, u128{
		lo: (r0 >> s) | (r1 << (64 - s)),
		hi: r1 >> s,
	}
}

// u256DivU128 divides a 256-bit dividend n by a non-zero 128-bit divisor d.
// Returns overflow=true if floor(n/d) >= 2^128.
func u256DivU128(n u256, d u128) (q u128, r u128, overflow bool) {
	if (n[2] | n[3]) == 0 {
		q, r = u128Div128(u128{lo: n[0], hi: n[1]}, d)
		return q, r, false
	}
	// Quotient fits in u128 iff n < d * 2^128, i.e. (n[3], n[2]) < d.
	if u128Cmp(u128{lo: n[2], hi: n[3]}, d) >= 0 {
		return u128{}, u128{}, true
	}
	if d.hi == 0 {
		// Since (n[3], n[2]) < (0, d.lo), n[3] == 0 and n[2] < d.lo.
		qhi, r1 := bits.Div64(n[2], n[1], d.lo)
		qlo, r0 := bits.Div64(r1, n[0], d.lo)
		return u128{lo: qlo, hi: qhi}, u128{lo: r0}, false
	}
	qhi, r1 := div192by128(n[3], n[2], n[1], d)
	qlo, r0 := div192by128(r1.hi, r1.lo, n[0], d)
	return u128{lo: qlo, hi: qhi}, r0, false
}

func u256Cmp(a, b u256) int {
	for i := 3; i >= 0; i-- {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// putFourDigits writes four digits with leading zeros. v must be below 10,000.
func putFourDigits(b []byte, v uint32) {
	hi, lo := v/100*2, v%100*2
	_ = b[3]
	b[0], b[1], b[2], b[3] = smallsDigits[hi], smallsDigits[hi+1], smallsDigits[lo], smallsDigits[lo+1]
}

// appendUint19Padded appends v (0 <= v < 10^19) as exactly 19 zero-padded ASCII digits.
func appendUint19Padded(dst []byte, v uint64) []byte {
	start := len(dst)
	dst = append(dst, make([]byte, 19)...)
	buf := dst[start:]
	// Split into 3 + 8 + 8 digits so the groups can be formatted independently.
	lo, hi := uint32(v%100_000_000), v/100_000_000
	mid, top := uint32(hi%100_000_000), uint32(hi/100_000_000)
	putFourDigits(buf[15:], lo%10_000)
	putFourDigits(buf[11:], lo/10_000)
	putFourDigits(buf[7:], mid%10_000)
	putFourDigits(buf[3:], mid/10_000)
	p := top % 100 * 2
	buf[0], buf[1], buf[2] = byte('0'+top/100), smallsDigits[p], smallsDigits[p+1]
	return dst
}

// appendU128Decimal appends the base-10 ASCII representation of u to dst.
func appendU128Decimal(dst []byte, u u128) []byte {
	if u.hi == 0 {
		return strconv.AppendUint(dst, u.lo, 10)
	}
	q1, r0 := u128Div64(u, pow10_19)
	if q1.hi == 0 && q1.lo < pow10_19 {
		dst = strconv.AppendUint(dst, q1.lo, 10)
		return appendUint19Padded(dst, r0)
	}
	q2, r1 := u128Div64(q1, pow10_19)
	dst = append(dst, byte('0'+q2.lo))
	dst = appendUint19Padded(dst, r1)
	return appendUint19Padded(dst, r0)
}

// makeZero constructs an initialized zero Decimal with the given non-negative precision.
func makeZero(prec int) Decimal {
	return Decimal{meta: flagBit | uint64(prec)}
}

// makeInline constructs an inline Decimal from an unsigned 128-bit magnitude,
// sign, and non-negative precision. Zero magnitude is canonicalized to makeZero(prec).
func makeInline(lo, hi uint64, neg bool, prec int) Decimal {
	if (lo | hi) == 0 {
		return Decimal{meta: flagBit | uint64(prec)}
	}
	meta := uint64(prec)
	if neg {
		meta |= flagBit
	}
	return Decimal{lo: lo, hi: hi, meta: meta}
}

// newFromInt64 constructs an inline Decimal from int64 and non-negative prec.
func newFromInt64(value int64, prec int) Decimal {
	if value == 0 {
		return makeZero(prec)
	}
	if value > 0 {
		return Decimal{lo: uint64(value), meta: uint64(prec)}
	}
	return Decimal{lo: uint64(-value), meta: flagBit | uint64(prec)}
}

// bigIntAbsToU128 extracts the lower 128 bits of |v|. Caller ensures v.BitLen() <= 128.
func bigIntAbsToU128(v *big.Int) (lo, hi uint64) {
	words := v.Bits()
	if bits.UintSize == 64 {
		switch len(words) {
		case 0:
			return 0, 0
		case 1:
			return uint64(words[0]), 0
		default:
			return uint64(words[0]), uint64(words[1])
		}
	}
	if len(words) > 0 {
		lo = uint64(words[0])
	}
	if len(words) > 1 {
		lo |= uint64(words[1]) << 32
	}
	if len(words) > 2 {
		hi = uint64(words[2])
	}
	if len(words) > 3 {
		hi |= uint64(words[3]) << 32
	}
	return lo, hi
}

// setU128BigInt writes signed (lo, hi, neg) into dst and returns dst.
func setU128BigInt(dst *big.Int, lo, hi uint64, neg bool) *big.Int {
	if (lo | hi) == 0 {
		return dst.SetInt64(0)
	}
	if bits.UintSize == 64 {
		if hi == 0 {
			dst.SetUint64(lo)
		} else {
			dst.SetBits([]big.Word{big.Word(lo), big.Word(hi)})
		}
	} else {
		var words [4]big.Word
		words[0] = big.Word(lo)
		words[1] = big.Word(lo >> 32)
		words[2] = big.Word(hi)
		words[3] = big.Word(hi >> 32)
		n := 4
		for n > 0 && words[n-1] == 0 {
			n--
		}
		dst.SetBits(words[:n])
	}
	if neg {
		dst.Neg(dst)
	}
	return dst
}

func u128ToBigInt(lo, hi uint64, neg bool) *big.Int {
	return setU128BigInt(new(big.Int), lo, hi, neg)
}

// makeFromOwnedBigInt canonicalizes an owned *big.Int into a Decimal.
// Any value fitting in 128 bits is stored inline (never retaining v).
func makeFromOwnedBigInt(v *big.Int, prec int) Decimal {
	sign := v.Sign()
	if sign == 0 {
		return makeZero(prec)
	}
	if v.BitLen() <= 128 {
		lo, hi := bigIntAbsToU128(v)
		return makeInline(lo, hi, sign < 0, prec)
	}
	return Decimal{big: v, meta: uint64(prec)}
}

// makeFromU128Carry constructs a big-backed Decimal for (carry<<128 | sum) with carry > 0.
func makeFromU128Carry(sum u128, carry uint64, neg bool, prec int) Decimal {
	v := new(big.Int)
	if bits.UintSize == 64 {
		v.SetBits([]big.Word{big.Word(sum.lo), big.Word(sum.hi), big.Word(carry)})
	} else {
		v.SetBits([]big.Word{
			big.Word(sum.lo),
			big.Word(sum.lo >> 32),
			big.Word(sum.hi),
			big.Word(sum.hi >> 32),
			big.Word(carry),
		})
	}
	if neg {
		v.Neg(v)
	}
	return Decimal{big: v, meta: uint64(prec)}
}

// finishDivRounding applies roundingMode to truncated unsigned (quo, rem) with
// divisor > 0 and signed result direction neg. Handles carry past 2^128.
func finishDivRounding(quo, rem, divisor u128, neg bool, prec int, mode RoundingMode) Decimal {
	if rem.isZero() {
		return makeInline(quo.lo, quo.hi, neg, prec)
	}
	inc := false
	switch mode {
	case RoundDown:
		// already truncated toward zero
	case RoundUp:
		inc = true
	case RoundCeiling:
		inc = !neg
	case RoundHalfUp, RoundHalfDown, RoundHalfEven:
		var cmp int
		if rem.hi >= 1<<63 {
			// 2*rem >= 2^128 > divisor
			cmp = 1
		} else {
			twiceRem := u128{
				lo: rem.lo << 1,
				hi: (rem.hi << 1) | (rem.lo >> 63),
			}
			cmp = u128Cmp(twiceRem, divisor)
		}
		switch mode {
		case RoundHalfUp:
			inc = cmp >= 0
		case RoundHalfDown:
			inc = cmp > 0
		case RoundHalfEven:
			inc = cmp > 0 || (cmp == 0 && (quo.lo&1) != 0)
		}
	case RoundUnnecessary:
		panic(ErrRoundUnnecessary)
	default:
		panic("invalid rounding mode")
	}
	if !inc {
		return makeInline(quo.lo, quo.hi, neg, prec)
	}
	sum, carry := u128Add1(quo)
	if carry == 0 {
		return makeInline(sum.lo, sum.hi, neg, prec)
	}
	return makeFromU128Carry(sum, carry, neg, prec)
}

// finishZeroQuoRounding rounds a strictly non-zero value with magnitude < 1 ULP
// (so truncated quotient is 0), given cmp = compare(2*|rem|, |divisor|).
func finishZeroQuoRounding(cmp int, neg bool, prec int, mode RoundingMode) Decimal {
	inc := false
	switch mode {
	case RoundDown:
	case RoundUp:
		inc = true
	case RoundCeiling:
		inc = !neg
	case RoundHalfUp:
		inc = cmp >= 0
	case RoundHalfDown:
		inc = cmp > 0
	case RoundHalfEven:
		// Truncated quotient is 0 (even), so exact tie rounds toward zero.
		inc = cmp > 0
	case RoundUnnecessary:
		panic(ErrRoundUnnecessary)
	default:
		panic("invalid rounding mode")
	}
	if !inc {
		return makeZero(prec)
	}
	return makeInline(1, 0, neg, prec)
}

// finishTinyRounding rounds a strictly non-zero value whose magnitude is
// strictly less than 0.5 ULP (i.e. 2*|rem| < |divisor|, so cmp == -1).
func finishTinyRounding(neg bool, prec int, mode RoundingMode) Decimal {
	return finishZeroQuoRounding(-1, neg, prec, mode)
}
