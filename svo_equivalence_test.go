package decimal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

// refDecimal is a standalone reference implementation mirroring the pre-SVO
// *big.Int Decimal semantics verbatim. It is used by boundary matrix and fuzz
// tests to verify strict numerical, precision, panic, and byte-level equivalence.
type refDecimal struct {
	i    *big.Int
	prec int
}

func refInit(d refDecimal) refDecimal {
	if d.i == nil {
		return refDecimal{i: big.NewInt(0), prec: 0}
	}
	return d
}

func refNew(v int64, prec int) refDecimal {
	return refDecimal{i: big.NewInt(v), prec: prec}
}

func refFromBigInt(v *big.Int, prec int) refDecimal {
	return refDecimal{i: new(big.Int).Set(v), prec: prec}
}

func refFromDecimal(d Decimal) refDecimal {
	if d.IsNil() {
		return refDecimal{}
	}
	return refDecimal{i: d.BigInt(), prec: d.Precision()}
}

func (r refDecimal) IsNil() bool  { return r.i == nil }
func (r refDecimal) IsZero() bool { return r.i == nil || r.i.Sign() == 0 }
func (r refDecimal) Sign() int {
	r = refInit(r)
	return r.i.Sign()
}

func (r refDecimal) Rescale(prec int, mode RoundingMode) refDecimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(mode)
	r = refInit(r)
	if r.prec == prec {
		return r
	}
	diff := r.prec - prec
	if diff < 0 {
		return refDecimal{i: new(big.Int).Mul(r.i, safeGetPrecisionMultiplier(-diff)), prec: prec}
	}
	return refDecimal{i: roundBigInt(r.i, diff, mode), prec: prec}
}

func refRescalePair(a, b refDecimal) (refDecimal, refDecimal, int) {
	a = refInit(a)
	b = refInit(b)
	mp := max(a.prec, b.prec)
	return a.Rescale(mp, RoundDown), b.Rescale(mp, RoundDown), mp
}

func (r refDecimal) Add(o refDecimal) refDecimal {
	a, b, mp := refRescalePair(r, o)
	return refDecimal{i: new(big.Int).Add(a.i, b.i), prec: mp}
}

func (r refDecimal) Sub(o refDecimal) refDecimal {
	a, b, mp := refRescalePair(r, o)
	return refDecimal{i: new(big.Int).Sub(a.i, b.i), prec: mp}
}

func (r refDecimal) AddRaw(i int64) refDecimal {
	r = refInit(r)
	return refDecimal{i: new(big.Int).Add(r.i, big.NewInt(i)), prec: r.prec}
}

func (r refDecimal) SubRaw(i int64) refDecimal {
	r = refInit(r)
	return refDecimal{i: new(big.Int).Sub(r.i, big.NewInt(i)), prec: r.prec}
}

func (r refDecimal) Neg() refDecimal {
	r = refInit(r)
	return refDecimal{i: new(big.Int).Neg(r.i), prec: r.prec}
}

func (r refDecimal) Abs() refDecimal {
	r = refInit(r)
	if r.i.Sign() < 0 {
		return r.Neg()
	}
	return r
}

func (r refDecimal) MulExact(o refDecimal) refDecimal {
	r = refInit(r)
	o = refInit(o)
	if r.prec > math.MaxInt32 || o.prec > math.MaxInt32-r.prec {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	return refDecimal{i: new(big.Int).Mul(r.i, o.i), prec: r.prec + o.prec}
}

func (r refDecimal) Mul(o refDecimal, mode RoundingMode) refDecimal {
	validateRoundingMode(mode)
	r = refInit(r)
	o = refInit(o)
	prod := new(big.Int).Mul(r.i, o.i)
	discard := min(r.prec, o.prec)
	if discard > 0 && prod.Sign() != 0 {
		var rem big.Int
		div := safeGetPrecisionMultiplier(discard)
		prod.QuoRem(prod, div, &rem)
		if rem.Sign() != 0 {
			applyDivisionRounding(prod, &rem, div, mode)
		}
	}
	return refDecimal{i: prod, prec: max(r.prec, o.prec)}
}

func (r refDecimal) MulWithPrec(o refDecimal, prec int, mode RoundingMode) refDecimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(mode)
	r = refInit(r)
	o = refInit(o)
	prod := new(big.Int).Mul(r.i, o.i)
	if prod.Sign() == 0 {
		return refDecimal{i: prod, prec: prec}
	}
	scale := uint(r.prec) + uint(o.prec)
	if scale < uint(prec) {
		prod.Mul(prod, safeGetPrecisionMultiplier(int(uint(prec)-scale)))
	} else if scale > uint(prec) {
		discard := scale - uint(prec)
		var rem big.Int
		div := tenInt
		if discard > uint(prod.BitLen()) {
			rem.SetInt64(int64(prod.Sign()))
			prod.SetInt64(0)
		} else {
			div = safeGetPrecisionMultiplier(int(discard))
			prod.QuoRem(prod, div, &rem)
		}
		if rem.Sign() != 0 {
			applyDivisionRounding(prod, &rem, div, mode)
		}
	}
	return refDecimal{i: prod, prec: prec}
}

func (r refDecimal) QuoWithPrec(o refDecimal, prec int, mode RoundingMode) refDecimal {
	requireNonNegativePrecision(prec)
	validateRoundingMode(mode)
	r = refInit(r)
	o = refInit(o)
	if o.i.Sign() == 0 {
		panic(ErrDivideByZero)
	}
	if r.i.Sign() == 0 {
		return refDecimal{i: big.NewInt(0), prec: prec}
	}
	num, den := r.i, o.i
	shift := prec - r.prec
	if shift > math.MaxInt-o.prec {
		panic(fmt.Errorf("division scale overflow: %w", ErrOverflow))
	}
	shift += o.prec
	if shift > 0 {
		num = new(big.Int).Mul(num, safeGetPrecisionMultiplier(shift))
	} else if shift < 0 {
		den = new(big.Int).Mul(den, safeGetPrecisionMultiplier(-shift))
	}
	quo, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() != 0 {
		applyDivisionRounding(quo, rem, den, mode)
	}
	return refDecimal{i: quo, prec: prec}
}

func (r refDecimal) QuoRem(o refDecimal) (refDecimal, refDecimal) {
	a, b, mp := refRescalePair(r, o)
	if b.i.Sign() == 0 {
		panic(ErrDivideByZero)
	}
	quo, rem := new(big.Int).QuoRem(a.i, b.i, new(big.Int))
	return refDecimal{i: quo, prec: 0}, refDecimal{i: rem, prec: mp}
}

func (r refDecimal) Cmp(o refDecimal) int {
	s1, s2 := r.Sign(), o.Sign()
	if s1 != s2 {
		if s1 < s2 {
			return -1
		}
		return 1
	}
	if s1 == 0 {
		return 0
	}
	a, b, _ := refRescalePair(r, o)
	return a.i.Cmp(b.i)
}

func (r refDecimal) FloorWithPrec(prec int) refDecimal {
	requireNonNegativePrecision(prec)
	r = refInit(r)
	tr := r.Rescale(prec, RoundDown)
	if r.Sign() < 0 && r.Cmp(tr) < 0 {
		return tr.SubRaw(1)
	}
	return tr
}

func (r refDecimal) Shift(places int) refDecimal {
	r = refInit(r)
	if places == 0 {
		return r
	}
	if places < 0 && int64(r.prec) > math.MaxInt64+int64(places) {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	tp := int64(r.prec) - int64(places)
	if tp < 0 {
		return refDecimal{i: new(big.Int).Mul(r.i, safeGetPrecisionMultiplier(int(-tp))), prec: 0}
	}
	if tp > math.MaxInt32 {
		panic(fmt.Errorf("precision overflow: %w", ErrOverflow))
	}
	return refDecimal{i: new(big.Int).Set(r.i), prec: int(tp)}
}

func (r refDecimal) StripTrailingZeros() refDecimal {
	r = refInit(r)
	if r.i.Sign() == 0 {
		return refDecimal{i: big.NewInt(0), prec: 0}
	}
	if r.prec == 0 {
		return r
	}
	v := new(big.Int).Set(r.i)
	var rem big.Int
	p := r.prec
	for p > 0 {
		q, _ := new(big.Int).QuoRem(v, tenInt, &rem)
		if rem.Sign() != 0 {
			break
		}
		v = q
		p--
	}
	return refDecimal{i: v, prec: p}
}

func (r refDecimal) appendString(dst []byte, strip bool) []byte {
	r = refInit(r)
	if r.i.Sign() == 0 {
		if !strip && r.prec > 0 {
			dst = append(dst, '0', '.')
			for range r.prec {
				dst = append(dst, '0')
			}
			return dst
		}
		return append(dst, '0')
	}
	if strip {
		r = r.StripTrailingZeros()
	}
	if r.prec == 0 {
		return r.i.Append(dst, 10)
	}
	intStr := r.i.Append(nil, 10)
	if len(intStr) > 0 && intStr[0] == '-' {
		dst = append(dst, '-')
		intStr = intStr[1:]
	}
	if len(intStr) <= r.prec {
		dst = append(dst, '0', '.')
		for range r.prec - len(intStr) {
			dst = append(dst, '0')
		}
		return append(dst, intStr...)
	}
	pos := len(intStr) - r.prec
	dst = append(dst, intStr[:pos]...)
	dst = append(dst, '.')
	return append(dst, intStr[pos:]...)
}

func (r refDecimal) String() string                  { return string(r.appendString(nil, true)) }
func (r refDecimal) StringWithTrailingZeros() string { return string(r.appendString(nil, false)) }

func (r refDecimal) MarshalBinary() ([]byte, error) {
	if r.i == nil {
		return nil, nil
	}
	r = r.StripTrailingZeros()
	if r.prec > maxParsedPrecision {
		return nil, fmt.Errorf("binary precision %d exceeds maximum %d: %w", r.prec, maxParsedPrecision, ErrInvalidPrecision)
	}
	out := make([]byte, PrecisionFixedSize)
	binary.BigEndian.PutUint32(out, uint32(r.prec))
	ib, err := r.i.GobEncode()
	if err != nil {
		return nil, err
	}
	return append(out, ib...), nil
}

func refNewFromString(str string) (refDecimal, error) {
	str = strings.TrimSpace(str)
	if len(str) == 0 {
		return refDecimal{}, ErrInvalidFormat
	}
	var expOffset int64
	if eIdx := strings.IndexAny(str, "Ee"); eIdx != -1 {
		expStr := str[eIdx+1:]
		if len(expStr) == 0 {
			return refDecimal{}, ErrInvalidFormat
		}
		expInt, err := strconv.ParseInt(expStr, 10, 32)
		if err != nil {
			return refDecimal{}, ErrInvalidFormat
		}
		expOffset = expInt
		str = str[:eIdx]
	}
	neg := false
	if len(str) > 0 && (str[0] == '-' || str[0] == '+') {
		neg = str[0] == '-'
		str = str[1:]
	}
	if len(str) == 0 {
		return refDecimal{}, ErrInvalidFormat
	}
	var prec int
	parts := strings.Split(str, ".")
	combinedStr := parts[0]
	if len(parts) == 2 {
		prec = len(parts[1])
		if len(combinedStr) == 0 || prec == 0 {
			return refDecimal{}, ErrInvalidFormat
		}
		combinedStr += parts[1]
	} else if len(parts) > 2 {
		return refDecimal{}, ErrInvalidFormat
	}
	if combinedStr == "" {
		return refDecimal{}, ErrInvalidFormat
	}
	for i := 0; i < len(combinedStr); i++ {
		if combinedStr[i] < '0' || combinedStr[i] > '9' {
			return refDecimal{}, ErrInvalidFormat
		}
	}
	prec -= int(expOffset)
	if prec > maxParsedPrecision || prec < -maxParsedPrecision {
		return refDecimal{}, ErrInvalidFormat
	}
	combined, ok := new(big.Int).SetString(combinedStr, 10)
	if !ok {
		return refDecimal{}, ErrInvalidFormat
	}
	if prec < 0 {
		combined.Mul(combined, safeGetPrecisionMultiplier(-prec))
		prec = 0
	}
	if neg {
		combined.Neg(combined)
	}
	if combined.Sign() == 0 {
		prec = 0
	}
	return refDecimal{i: combined, prec: prec}, nil
}

// assertDecimalInvariant verifies the canonical representation invariant of Decimal.
func assertDecimalInvariant(t testing.TB, d Decimal) {
	t.Helper()
	if d.big != nil {
		if d.lo != 0 || d.hi != 0 {
			t.Fatalf("invariant violated: big != nil but lo=%d hi=%d", d.lo, d.hi)
		}
		if d.meta&flagBit != 0 {
			t.Fatalf("invariant violated: big != nil but flagBit set in meta=%x", d.meta)
		}
		if d.big.Sign() == 0 {
			t.Fatalf("invariant violated: big != nil with zero value")
		}
		if d.big.BitLen() <= 128 {
			t.Fatalf("invariant violated: big != nil with BitLen=%d <= 128 (val=%s)", d.big.BitLen(), d.big)
		}
		return
	}
	if (d.lo | d.hi) == 0 {
		// Either completely uninitialized Decimal{} or initialized zero (flagBit set).
		if d.meta&flagBit == 0 && d.meta != 0 {
			t.Fatalf("invariant violated: zero inline magnitude with non-zero prec but flagBit clear: meta=%x", d.meta)
		}
	}
}

func assertEquivalent(t testing.TB, op string, got Decimal, want refDecimal) {
	t.Helper()
	assertDecimalInvariant(t, got)
	if got.IsNil() != want.IsNil() {
		t.Fatalf("%s: IsNil got=%v want=%v (got=%+v want=%+v)", op, got.IsNil(), want.IsNil(), got, want)
	}
	if got.IsZero() != want.IsZero() {
		t.Fatalf("%s: IsZero got=%v want=%v", op, got.IsZero(), want.IsZero())
	}
	if got.Sign() != want.Sign() {
		t.Fatalf("%s: Sign got=%d want=%d", op, got.Sign(), want.Sign())
	}
	if got.Precision() != want.prec {
		t.Fatalf("%s: Precision got=%d want=%d (got=%s want=%s)", op, got.Precision(), want.prec, got.StringWithTrailingZeros(), want.StringWithTrailingZeros())
	}
	if !want.IsNil() {
		if got.BigInt().Cmp(want.i) != 0 {
			t.Fatalf("%s: BigInt got=%s want=%s (prec=%d)", op, got.BigInt(), want.i, want.prec)
		}
	}
	if want.prec <= 2000 {
		if gs, ws := got.String(), want.String(); gs != ws {
			t.Fatalf("%s: String got=%q want=%q", op, gs, ws)
		}
		if gs, ws := got.StringWithTrailingZeros(), want.StringWithTrailingZeros(); gs != ws {
			t.Fatalf("%s: StringWithTrailingZeros got=%q want=%q", op, gs, ws)
		}
		gt, err := got.MarshalText()
		if err != nil || string(gt) != want.String() {
			t.Fatalf("%s: MarshalText got=%q err=%v want=%q", op, gt, err, want.String())
		}
		gb, gerr := got.MarshalBinary()
		wb, werr := want.MarshalBinary()
		if (gerr == nil) != (werr == nil) || !bytes.Equal(gb, wb) {
			t.Fatalf("%s: MarshalBinary mismatch: got=(%x, %v) want=(%x, %v)", op, gb, gerr, wb, werr)
		}
		if gerr == nil && gb != nil {
			var rt Decimal
			if err := rt.UnmarshalBinary(gb); err != nil {
				t.Fatalf("%s: UnmarshalBinary failed: %v", op, err)
			}
			assertDecimalInvariant(t, rt)
			stripped := want.StripTrailingZeros()
			if rt.Precision() != stripped.prec || rt.BigInt().Cmp(stripped.i) != 0 {
				t.Fatalf("%s: UnmarshalBinary roundtrip mismatch: got=(%s, p=%d) want=(%s, p=%d)", op, rt.BigInt(), rt.Precision(), stripped.i, stripped.prec)
			}
		}
	}
}

func capturePanic(fn func()) (p any) {
	defer func() { p = recover() }()
	fn()
	return nil
}

func checkSamePanic(t testing.TB, op string, gotPanic, wantPanic any) {
	t.Helper()
	if (gotPanic == nil) != (wantPanic == nil) {
		t.Fatalf("%s: panic mismatch: got=%v want=%v", op, gotPanic, wantPanic)
	}
	if gotPanic != nil {
		ge, gok := gotPanic.(error)
		we, wok := wantPanic.(error)
		if gok && wok {
			for _, sentinel := range []error{ErrOverflow, ErrDivideByZero, ErrInvalidPrecision, ErrRoundUnnecessary} {
				if errors.Is(ge, sentinel) != errors.Is(we, sentinel) {
					t.Fatalf("%s: panic error mismatch: got=%v want=%v", op, ge, we)
				}
			}
		}
	}
}

func TestPow10U128Table(t *testing.T) {
	ten := big.NewInt(10)
	for i := 0; i <= maxU128Pow10; i++ {
		want := new(big.Int).Exp(ten, big.NewInt(int64(i)), nil)
		got := u128ToBigInt(pow10u128[i].lo, pow10u128[i].hi, false)
		if got.Cmp(want) != 0 {
			t.Fatalf("pow10u128[%d] = %s, want %s", i, got, want)
		}
	}
	p39 := new(big.Int).Exp(ten, big.NewInt(39), nil)
	if p39.BitLen() <= 128 {
		t.Fatalf("expected 10^39 to exceed 128 bits, got BitLen=%d", p39.BitLen())
	}
}

func u256ToBigInt(v u256) *big.Int {
	res := new(big.Int)
	for i := 3; i >= 0; i-- {
		res.Lsh(res, 64)
		res.Or(res, new(big.Int).SetUint64(v[i]))
	}
	return res
}

func TestU128AndU256BoundaryOps(t *testing.T) {
	edgeU128 := []u128{
		{0, 0},
		{1, 0},
		{2, 0},
		{10, 0},
		{math.MaxUint64 - 1, 0},
		{math.MaxUint64, 0},
		{0, 1},
		{1, 1},
		{math.MaxUint64, 1},
		{0, 1 << 63},
		{1, 1 << 63},
		{math.MaxUint64, (1 << 63) - 1},
		{math.MaxUint64, 1 << 63},
		{math.MaxUint64 - 1, math.MaxUint64},
		{math.MaxUint64, math.MaxUint64},
		pow10u128[19],
		pow10u128[38],
		// Knuth Algorithm D D6 add-back trigger patterns:
		{0, 0x8000000000000000},
		{math.MaxUint64, 0x8000000000000000},
		{math.MaxUint64, 0x8000000000000001},
	}

	limit128 := new(big.Int).Lsh(big.NewInt(1), 128)

	for _, a := range edgeU128 {
		ab := u128ToBigInt(a.lo, a.hi, false)
		// appendU128Decimal
		if got := string(appendU128Decimal(nil, a)); got != ab.String() {
			t.Fatalf("appendU128Decimal(%+v) = %q, want %q", a, got, ab.String())
		}
		if a.bitLen() != ab.BitLen() {
			t.Fatalf("bitLen(%+v) = %d, want %d", a, a.bitLen(), ab.BitLen())
		}

		for _, b := range edgeU128 {
			bb := u128ToBigInt(b.lo, b.hi, false)

			// u128Add
			sum, carry := u128Add(a, b)
			wantSum := new(big.Int).Add(ab, bb)
			gotSum := u128ToBigInt(sum.lo, sum.hi, false)
			if carry != 0 {
				gotSum.Add(gotSum, limit128)
			}
			if gotSum.Cmp(wantSum) != 0 {
				t.Fatalf("u128Add(%s, %s) = %s, want %s", ab, bb, gotSum, wantSum)
			}

			// u128Sub (when a >= b)
			if u128Cmp(a, b) >= 0 {
				diff, borrow := u128Sub(a, b)
				if borrow != 0 || u128ToBigInt(diff.lo, diff.hi, false).Cmp(new(big.Int).Sub(ab, bb)) != 0 {
					t.Fatalf("u128Sub(%s, %s) failed", ab, bb)
				}
			}

			// u128Mul128 and u128MulWide
			wantProd := new(big.Int).Mul(ab, bb)
			wide := u128MulWide(a, b)
			if gotWide := u256ToBigInt(wide); gotWide.Cmp(wantProd) != 0 {
				t.Fatalf("u128MulWide(%s, %s) = %s, want %s", ab, bb, gotWide, wantProd)
			}
			prod, ov := u128Mul128(a, b)
			wantOv := wantProd.BitLen() > 128
			if ov != wantOv || (!ov && u128ToBigInt(prod.lo, prod.hi, false).Cmp(wantProd) != 0) {
				t.Fatalf("u128Mul128(%s, %s) = (%+v, %v), want (%s, %v)", ab, bb, prod, ov, wantProd, wantOv)
			}

			// u128Div128 & u256DivU128
			if !b.isZero() {
				q, r := u128Div128(a, b)
				wq, wr := new(big.Int).QuoRem(ab, bb, new(big.Int))
				if u128ToBigInt(q.lo, q.hi, false).Cmp(wq) != 0 || u128ToBigInt(r.lo, r.hi, false).Cmp(wr) != 0 {
					t.Fatalf("u128Div128(%s, %s) = (%+v, %+v), want (%s, %s)", ab, bb, q, r, wq, wr)
				}

				// Also test dividing a*c by b in 256-bit space!
				for _, c := range []u128{{1, 0}, {math.MaxUint64, 0}, pow10u128[19], pow10u128[38], {math.MaxUint64, math.MaxUint64}} {
					n256 := u128MulWide(a, c)
					nb := u256ToBigInt(n256)
					wq2, wr2 := new(big.Int).QuoRem(nb, bb, new(big.Int))
					q2, r2, ov2 := u256DivU128(n256, b)
					wantOv2 := wq2.BitLen() > 128
					if ov2 != wantOv2 {
						t.Fatalf("u256DivU128(%s, %s) overflow=%v, want %v", nb, bb, ov2, wantOv2)
					}
					if !ov2 {
						if u128ToBigInt(q2.lo, q2.hi, false).Cmp(wq2) != 0 || u128ToBigInt(r2.lo, r2.hi, false).Cmp(wr2) != 0 {
							t.Fatalf("u256DivU128(%s, %s) = (%+v, %+v), want (%s, %s)", nb, bb, q2, r2, wq2, wr2)
						}
					}
				}
			}
		}
	}

	// Explicit Knuth D6 add-back trigger test:
	// v = (0x8000000000000000, 0xffffffffffffffff), u2=0x7fffffffffffffff, u1=0xffffffffffffffff, u0=0
	d6Div := u128{lo: math.MaxUint64, hi: 1 << 63}
	u2, u1, u0 := uint64(1<<63)-1, uint64(math.MaxUint64), uint64(0)
	q, r := div192by128(u2, u1, u0, d6Div)
	nb := u256ToBigInt(u256{u0, u1, u2, 0})
	db := u128ToBigInt(d6Div.lo, d6Div.hi, false)
	wq, wr := new(big.Int).QuoRem(nb, db, new(big.Int))
	if new(big.Int).SetUint64(q).Cmp(wq) != 0 || u128ToBigInt(r.lo, r.hi, false).Cmp(wr) != 0 {
		t.Fatalf("Knuth D6 trigger mismatch: got (%x, %+v), want (%s, %s)", q, r, wq, wr)
	}
}

func TestSVOBoundaryMatrix(t *testing.T) {
	u128MaxBig := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))
	twoPow128 := new(big.Int).Lsh(big.NewInt(1), 128)
	twoPow64 := new(big.Int).Lsh(big.NewInt(1), 64)
	ten38 := new(big.Int).Exp(big.NewInt(10), big.NewInt(38), nil)
	ten39 := new(big.Int).Exp(big.NewInt(10), big.NewInt(39), nil)

	type pair struct {
		name string
		d    Decimal
		r    refDecimal
	}

	makePairBig := func(name string, v *big.Int, prec int) pair {
		return pair{
			name: name,
			d:    NewFromBigIntWithPrec(v, prec),
			r:    refFromBigInt(v, prec),
		}
	}

	negZero, err := NewFromString("-0.00")
	if err != nil {
		t.Fatal(err)
	}
	refNegZero, _ := refNewFromString("-0.00")

	values := []pair{
		{"nil", Decimal{}, refDecimal{}},
		{"zero-p0", New(0), refNew(0, 0)},
		{"zero-p8", NewWithPrec(0, 8), refNew(0, 8)},
		{"zero-p39", NewWithPrec(0, 39), refNew(0, 39)},
		{"neg-zero-str", negZero, refNegZero},
		{"one", New(1), refNew(1, 0)},
		{"neg-one", New(-1), refNew(-1, 0)},
		{"minInt64", New(math.MinInt64), refNew(math.MinInt64, 0)},
		{"maxInt64", New(math.MaxInt64), refNew(math.MaxInt64, 0)},
		{"maxUint64", NewFromUint64(math.MaxUint64, 4), refFromBigInt(new(big.Int).SetUint64(math.MaxUint64), 4)},
		makePairBig("2^64", twoPow64, 2),
		makePairBig("-2^64", new(big.Int).Neg(twoPow64), 2),
		makePairBig("2^64+1", new(big.Int).Add(twoPow64, big.NewInt(1)), 6),
		makePairBig("u128Max-1", new(big.Int).Sub(u128MaxBig, big.NewInt(1)), 0),
		makePairBig("u128Max", u128MaxBig, 0),
		makePairBig("-u128Max", new(big.Int).Neg(u128MaxBig), 0),
		makePairBig("u128Max-p8", u128MaxBig, 8),
		makePairBig("-u128Max-p8", new(big.Int).Neg(u128MaxBig), 8),
		makePairBig("2^128", twoPow128, 0),
		makePairBig("-2^128", new(big.Int).Neg(twoPow128), 0),
		makePairBig("2^128+1", new(big.Int).Add(twoPow128, big.NewInt(1)), 8),
		makePairBig("10^38", ten38, 38),
		makePairBig("-10^38", new(big.Int).Neg(ten38), 38),
		makePairBig("10^39", ten39, 39),
		makePairBig("-10^39", new(big.Int).Neg(ten39), 39),
		// Halfway / tie values
		{"pos-half", MustFromString("2.5"), refNew(25, 1)},
		{"neg-half", MustFromString("-2.5"), refNew(-25, 1)},
		{"pos-odd-half", MustFromString("3.5"), refNew(35, 1)},
		{"neg-odd-half", MustFromString("-3.5"), refNew(-35, 1)},
		{"tiny-pos", NewWithPrec(1, 40), refNew(1, 40)},
		{"tiny-neg", NewWithPrec(-1, 40), refNew(-1, 40)},
	}

	allModes := []RoundingMode{
		RoundDown, RoundUp, RoundCeiling,
		RoundHalfUp, RoundHalfDown, RoundHalfEven,
		RoundUnnecessary,
	}

	// Verify base values, unary ops, Int64/Uint64/IsInteger, Rescale, Shift, StripTrailingZeros.
	for _, a := range values {
		assertEquivalent(t, "base/"+a.name, a.d, a.r)
		assertEquivalent(t, "Neg/"+a.name, a.d.Neg(), a.r.Neg())
		assertEquivalent(t, "Abs/"+a.name, a.d.Abs(), a.r.Abs())
		assertEquivalent(t, "Strip/"+a.name, a.d.StripTrailingZeros(), a.r.StripTrailingZeros())

		for _, raw := range []int64{0, 1, -1, math.MaxInt64, math.MinInt64} {
			assertEquivalent(t, fmt.Sprintf("AddRaw(%s,%d)", a.name, raw), a.d.AddRaw(raw), a.r.AddRaw(raw))
			assertEquivalent(t, fmt.Sprintf("SubRaw(%s,%d)", a.name, raw), a.d.SubRaw(raw), a.r.SubRaw(raw))
		}

		for _, places := range []int{-40, -38, -1, 0, 1, 8, 38, 40} {
			assertEquivalent(t, fmt.Sprintf("Shift(%s,%d)", a.name, places), a.d.Shift(places), a.r.Shift(places))
		}

		for _, targetPrec := range []int{0, 1, 2, 8, 19, 38, 39, 45} {
			assertEquivalent(t, fmt.Sprintf("Floor(%s,%d)", a.name, targetPrec), a.d.FloorWithPrec(targetPrec), a.r.FloorWithPrec(targetPrec))
			for _, mode := range allModes {
				var gd Decimal
				var wr refDecimal
				gp := capturePanic(func() { gd = a.d.Rescale(targetPrec, mode) })
				wp := capturePanic(func() { wr = a.r.Rescale(targetPrec, mode) })
				checkSamePanic(t, fmt.Sprintf("Rescale(%s,%d,%d)", a.name, targetPrec, mode), gp, wp)
				if gp == nil {
					assertEquivalent(t, fmt.Sprintf("Rescale(%s,%d,%d)", a.name, targetPrec, mode), gd, wr)
				}
			}
		}
	}

	// Pairwise matrix: Cmp, Add, Sub, MulExact, Mul, MulWithPrec, QuoWithPrec, QuoRem.
	for _, a := range values {
		for _, b := range values {
			tag := a.name + "," + b.name
			if got, want := a.d.Cmp(b.d), a.r.Cmp(b.r); got != want {
				t.Fatalf("Cmp(%s): got=%d want=%d", tag, got, want)
			}
			assertEquivalent(t, "Add/"+tag, a.d.Add(b.d), a.r.Add(b.r))
			assertEquivalent(t, "Sub/"+tag, a.d.Sub(b.d), a.r.Sub(b.r))
			assertEquivalent(t, "MulExact/"+tag, a.d.MulExact(b.d), a.r.MulExact(b.r))

			if !b.r.IsZero() {
				gq, gr := a.d.QuoRem(b.d)
				wq, wr := a.r.QuoRem(b.r)
				assertEquivalent(t, "QuoRem.q/"+tag, gq, wq)
				assertEquivalent(t, "QuoRem.r/"+tag, gr, wr)
			}

			for _, mode := range allModes {
				var gd Decimal
				var wr refDecimal
				gp := capturePanic(func() { gd = a.d.Mul(b.d, mode) })
				wp := capturePanic(func() { wr = a.r.Mul(b.r, mode) })
				checkSamePanic(t, fmt.Sprintf("Mul(%s,%d)", tag, mode), gp, wp)
				if gp == nil {
					assertEquivalent(t, fmt.Sprintf("Mul(%s,%d)", tag, mode), gd, wr)
				}

				for _, tp := range []int{0, 4, 16, 40} {
					gp = capturePanic(func() { gd = a.d.MulWithPrec(b.d, tp, mode) })
					wp = capturePanic(func() { wr = a.r.MulWithPrec(b.r, tp, mode) })
					checkSamePanic(t, fmt.Sprintf("MulWithPrec(%s,%d,%d)", tag, tp, mode), gp, wp)
					if gp == nil {
						assertEquivalent(t, fmt.Sprintf("MulWithPrec(%s,%d,%d)", tag, tp, mode), gd, wr)
					}

					gp = capturePanic(func() { gd = a.d.QuoWithPrec(b.d, tp, mode) })
					wp = capturePanic(func() { wr = a.r.QuoWithPrec(b.r, tp, mode) })
					checkSamePanic(t, fmt.Sprintf("QuoWithPrec(%s,%d,%d)", tag, tp, mode), gp, wp)
					if gp == nil {
						assertEquivalent(t, fmt.Sprintf("QuoWithPrec(%s,%d,%d)", tag, tp, mode), gd, wr)
					}
				}
			}
		}
	}

	// Explicit test: overflowing 128-bit -> big.Int and shrinking BACK to inline (big == nil).
	t.Run("overflow-and-shrink-back", func(t *testing.T) {
		maxInline := NewFromBigIntWithPrec(u128MaxBig, 0)
		if maxInline.big != nil {
			t.Fatal("u128Max should be inline")
		}
		overflowed := maxInline.Add(One) // 2^128
		if overflowed.big == nil {
			t.Fatal("2^128 must use big.Int")
		}
		assertDecimalInvariant(t, overflowed)

		shrunkSub := overflowed.Sub(One)
		if shrunkSub.big != nil {
			t.Fatal("2^128 - 1 must normalize back to inline")
		}
		assertEquivalent(t, "shrink-sub", shrunkSub, refFromBigInt(u128MaxBig, 0))

		shrunkRaw := overflowed.SubRaw(1)
		if shrunkRaw.big != nil {
			t.Fatal("SubRaw(1) from 2^128 must normalize back to inline")
		}
		assertEquivalent(t, "shrink-subraw", shrunkRaw, refFromBigInt(u128MaxBig, 0))

		shrunkQuo := overflowed.QuoWithPrec(New(2), 0, RoundDown)
		if shrunkQuo.big != nil {
			t.Fatal("2^128 / 2 must normalize back to inline")
		}
		assertEquivalent(t, "shrink-quo", shrunkQuo, refFromBigInt(new(big.Int).Lsh(big.NewInt(1), 127), 0))

		// Rounding u128Max.9 up to 2^128 (carry past 128 bits inside finishDivRounding)
		nearMaxFrac := NewFromBigIntWithPrec(u128MaxBig, 0).Add(MustFromString("0.9"))
		// nearMaxFrac is > 2^128 because scaled by 10, so test directly with u128Max / 10^0 via QuoWithPrec:
		// (2^128 - 1) + 0.6 -> QuoWithPrec: (u128Max*2 + 1) / 2 rounded HalfUp
		// Also test exact carry out of finishDivRounding: quo = u128Max, rem != 0, inc = true!
		// Take d = u128Max at prec=0, d2 = 1 at prec=0 -> no rem.
		// Take d = (u128Max * 10 + 5) / 10 -> wait, d is big; instead use QuoWithPrec with inline u128Max:
		// num = u128Max, den = 1, prec = 0 has rem=0; for rem != 0 and quo = u128Max:
		// num = u128Max * 10 (in u256!) / den = 10 -> no rem;
		// num = u128Max, den = 1 -> instead: u128Max at prec=1, QuoWithPrec(0.1, 0) -> no;
		// num = u128Max (prec=0), shift = 1 => num256 = u128Max * 10. Divide by den = 10 - 0? No, if den = 9: quo > u128Max.
		// If num = u128Max, prec = 1, den = 10, shift = 1: num256 = u128Max * 10, den = 10 -> exact.
		// To get quo = u128Max and rem > 0 in u256DivU128: need u128Max*den + r = num * 10^shift.
		// Choose den = 3, shift = 1: we need floor(num * 10 / 3) == u128Max and (num*10)%3 != 0.
		// u128Max * 3 = 1020847100762815390390123822295304634365; / 10 = 102084710076281539039012382229530463436 + rem 5.
		// So num = 102084710076281539039012382229530463437 (< u128Max!), den = 3, shift = 1:
		// num * 10 = 1020847100762815390390123822295304634370 = u128Max * 3 + 5? Wait: 5 >= 3, so num = ...36 gives *10 = ...360 = u128Max*3 - 5.
		// With den = 7: u128Max * 7 = 2381976568446569244243622252022377480185.
		// Wait: 2381976568446569244243622252022377480190 / 7 = u128Max rem 5!
		// So num = 238197656844656924424362225202237748019 (< u128Max), prec=0, den = 7 (prec=0), targetPrec = 1 (shift = 1):
		// num * 10 = 2381976568446569244243622252022377480190 = u128Max * 7 + 5!
		// Quo = u128Max, Rem = 5, Div = 7 -> 2*5 = 10 > 7 -> rounds UP to 2^128!!
		carryNum := MustFromString("238197656844656924424362225202237748019")
		if carryNum.big != nil {
			t.Fatal("carryNum must be inline")
		}
		for _, sign := range []int64{1, -1} {
			cn := carryNum
			if sign < 0 {
				cn = cn.Neg()
			}
			for _, mode := range []RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven} {
				got := cn.QuoWithPrec(New(7), 1, mode)
				want := refFromDecimal(cn).QuoWithPrec(refNew(7, 0), 1, mode)
				assertEquivalent(t, fmt.Sprintf("carry-u128Max(sign=%d,mode=%d)", sign, mode), got, want)
			}
		}
		_ = nearMaxFrac

		// StripTrailingZeros shrinking big.Int back to inline
		bigWithZeros := NewFromBigIntWithPrec(new(big.Int).Mul(big.NewInt(12345), ten39), 42)
		if bigWithZeros.big == nil {
			t.Fatal("expected big-backed value")
		}
		stripped := bigWithZeros.StripTrailingZeros()
		if stripped.big != nil {
			t.Fatal("StripTrailingZeros must normalize back to inline")
		}
		assertEquivalent(t, "shrink-strip", stripped, refFromDecimal(bigWithZeros).StripTrailingZeros())
	})

	// Explicit test: rem.hi >= 1<<63 in finishDivRounding (where 2*rem overflows u128)
	t.Run("halfway-high-bit-remainder", func(t *testing.T) {
		// den = 2^128 - 2 (even), half = 2^127 - 1.
		// Also den = 2^128 - 1 (odd), rem = 2^127 (rem.hi == 1<<63 -> 2*rem == 2^128 > den!).
		den := NewFromBigIntWithPrec(u128MaxBig, 0)
		num := NewFromBigIntWithPrec(new(big.Int).Lsh(big.NewInt(1), 127), 0)
		for _, sign := range []int64{1, -1} {
			n := num
			if sign < 0 {
				n = n.Neg()
			}
			for _, mode := range []RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven} {
				got := n.QuoWithPrec(den, 0, mode)
				want := refFromDecimal(n).QuoWithPrec(refFromDecimal(den), 0, mode)
				assertEquivalent(t, fmt.Sprintf("rem-hi-bit(sign=%d,mode=%d)", sign, mode), got, want)
			}
		}
	})
}

func TestZeroAllocHotPaths(t *testing.T) {
	price := MustFromString("68425.12500000")
	otherPrice := MustFromString("68425.13000000")
	size := MustFromString("12.34567890")
	openFee := MustFromString("0.00050000")
	closeFee := MustFromString("0.00020000")
	lev := MustFromString("20")
	mixed := MustFromString("100.5")
	notional := price.MulExact(size)
	trailing := MustFromString("12345.67000000")
	binBytes, err := price.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var textBuf [64]byte
	var dstDec Decimal

	cases := []struct {
		name string
		fn   func()
	}{
		{"New", func() { benchDecimalResult = New(123456789) }},
		{"NewFromInt", func() { benchDecimalResult = NewFromInt(123456789) }},
		{"NewFromInt64", func() { benchDecimalResult = NewFromInt64(-6842512500000, 8) }},
		{"NewFromUint64", func() { benchDecimalResult = NewFromUint64(6842512500000, 8) }},
		{"NewWithPrec", func() { benchDecimalResult = NewWithPrec(6842512500000, 8) }},
		{"NewWithAppendPrec", func() { benchDecimalResult = NewWithAppendPrec(68425, 8) }},
		{"NewFromUintWithAppendPrec", func() { benchDecimalResult = NewFromUintWithAppendPrec(68425, 8) }},
		{"NewFromString/plain", func() { benchDecimalResult, _ = NewFromString("-68425.12500000") }},
		{"NewFromString/sci", func() { benchDecimalResult, _ = NewFromString("1.23456789e-8") }},
		{"Cmp/same", func() { benchIntResult = price.Cmp(otherPrice) }},
		{"Cmp/mixed", func() { benchIntResult = price.Cmp(mixed) }},
		{"Equal", func() { allocationBool = price.Equal(otherPrice) }},
		{"NotEqual", func() { allocationBool = price.NotEqual(otherPrice) }},
		{"GT", func() { allocationBool = price.GT(otherPrice) }},
		{"GTE", func() { allocationBool = price.GTE(otherPrice) }},
		{"LT", func() { allocationBool = price.LT(otherPrice) }},
		{"LTE", func() { allocationBool = price.LTE(otherPrice) }},
		{"Sign", func() { benchIntResult = price.Sign() }},
		{"IsZero", func() { allocationBool = price.IsZero() }},
		{"IsNotZero", func() { allocationBool = price.IsNotZero() }},
		{"IsPositive", func() { allocationBool = price.IsPositive() }},
		{"IsNegative", func() { allocationBool = price.IsNegative() }},
		{"IsInteger", func() { allocationBool = price.IsInteger() }},
		{"Int64", func() { allocationInt, allocationBool = lev.Int64() }},
		{"Uint64", func() { allocationUint, allocationBool = lev.Uint64() }},
		{"Min", func() { benchDecimalResult = price.Min(otherPrice) }},
		{"Max", func() { benchDecimalResult = price.Max(otherPrice) }},
		{"Abs", func() { benchDecimalResult = price.Abs() }},
		{"Neg", func() { benchDecimalResult = price.Neg() }},
		{"Clone", func() { benchDecimalResult = price.Clone() }},
		{"Add/same", func() { benchDecimalResult = price.Add(otherPrice) }},
		{"Add/mixed", func() { benchDecimalResult = price.Add(mixed) }},
		{"Sub/same", func() { benchDecimalResult = price.Sub(otherPrice) }},
		{"Sub/mixed", func() { benchDecimalResult = price.Sub(mixed) }},
		{"SafeAdd", func() { benchDecimalResult = price.SafeAdd(otherPrice) }},
		{"SafeSub", func() { benchDecimalResult = otherPrice.SafeSub(price) }},
		{"AddRaw", func() { benchDecimalResult = price.AddRaw(100) }},
		{"SubRaw", func() { benchDecimalResult = price.SubRaw(100) }},
		{"MulExact", func() { benchDecimalResult = size.MulExact(price) }},
		{"Mul", func() { benchDecimalResult = size.Mul(price, RoundHalfEven) }},
		{"MulDown", func() { benchDecimalResult = size.MulDown(price) }},
		{"MulWithPrec", func() { benchDecimalResult = notional.MulWithPrec(openFee, 12, RoundHalfEven) }},
		{"QuoWithPrec", func() { benchDecimalResult = notional.QuoWithPrec(lev, 8, RoundHalfEven) }},
		{"Quo", func() { benchDecimalResult = notional.Quo(lev, RoundHalfEven) }},
		{"QuoDown", func() { benchDecimalResult = notional.QuoDown(lev) }},
		{"QuoRem", func() { benchDecimalResult, _ = price.QuoRem(mixed) }},
		{"Mod", func() { benchDecimalResult = price.Mod(mixed) }},
		{"Rescale/shrink", func() { benchDecimalResult = notional.Rescale(8, RoundHalfEven) }},
		{"Rescale/expand", func() { benchDecimalResult = mixed.Rescale(8, RoundHalfEven) }},
		{"RescaleDown", func() { benchDecimalResult = notional.RescaleDown(8) }},
		{"RoundWithPrec", func() { benchDecimalResult = notional.RoundWithPrec(8) }},
		{"FloorWithPrec", func() { benchDecimalResult = notional.Neg().FloorWithPrec(8) }},
		{"CeilWithPrec", func() { benchDecimalResult = notional.CeilWithPrec(8) }},
		{"TruncateWithPrec", func() { benchDecimalResult = notional.TruncateWithPrec(8) }},
		{"Shift/left", func() { benchDecimalResult = price.Shift(-4) }},
		{"Shift/right", func() { benchDecimalResult = price.Shift(10) }},
		{"StripTrailingZeros", func() { benchDecimalResult = trailing.StripTrailingZeros() }},
		{"AppendText", func() { benchBytesResult, _ = price.AppendText(textBuf[:0]) }},
		{"AppendTextWithTrailingZeros", func() { benchBytesResult, _ = price.AppendTextWithTrailingZeros(textBuf[:0]) }},
		{"UnmarshalBinary", func() { _ = dstDec.UnmarshalBinary(binBytes) }},
		{"MarginFormula", func() {
			feeTotal := openFee.Add(closeFee)
			feeFactor := One.Add(feeTotal.MulExact(lev))
			n := size.MulExact(price)
			gross := n.MulWithPrec(feeFactor, 16, RoundHalfEven)
			benchDecimalResult = gross.QuoWithPrec(lev, 8, RoundHalfEven)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allocs := testing.AllocsPerRun(500, tc.fn)
			if allocs != 0 {
				t.Fatalf("%s allocated %.2f allocs/op, want 0", tc.name, allocs)
			}
		})
	}
}

func FuzzU128AndU256Ops(f *testing.F) {
	f.Add(uint64(0), uint64(0), uint64(1), uint64(0), uint64(1), uint64(0))
	f.Add(uint64(math.MaxUint64), uint64(math.MaxUint64), uint64(1), uint64(1<<63), uint64(math.MaxUint64), uint64(0))
	f.Add(uint64(math.MaxUint64), uint64(1<<63-1), uint64(math.MaxUint64), uint64(1<<63), uint64(math.MaxUint64), uint64(math.MaxUint64))
	f.Fuzz(func(t *testing.T, alo, ahi, blo, bhi, clo, chi uint64) {
		a := u128{lo: alo, hi: ahi}
		b := u128{lo: blo, hi: bhi}
		c := u128{lo: clo, hi: chi}
		ab := u128ToBigInt(a.lo, a.hi, false)
		bb := u128ToBigInt(b.lo, b.hi, false)

		if string(appendU128Decimal(nil, a)) != ab.String() {
			t.Fatalf("appendU128Decimal mismatch for %s", ab)
		}

		wide := u128MulWide(a, b)
		wantProd := new(big.Int).Mul(ab, bb)
		if u256ToBigInt(wide).Cmp(wantProd) != 0 {
			t.Fatalf("u128MulWide mismatch")
		}

		if !c.isZero() {
			cb := u128ToBigInt(c.lo, c.hi, false)
			q, r := u128Div128(a, c)
			wq, wr := new(big.Int).QuoRem(ab, cb, new(big.Int))
			if u128ToBigInt(q.lo, q.hi, false).Cmp(wq) != 0 || u128ToBigInt(r.lo, r.hi, false).Cmp(wr) != 0 {
				t.Fatalf("u128Div128(%s, %s) mismatch", ab, cb)
			}

			q2, r2, ov2 := u256DivU128(wide, c)
			wq2, wr2 := new(big.Int).QuoRem(wantProd, cb, new(big.Int))
			if ov2 != (wq2.BitLen() > 128) {
				t.Fatalf("u256DivU128 overflow mismatch")
			}
			if !ov2 && (u128ToBigInt(q2.lo, q2.hi, false).Cmp(wq2) != 0 || u128ToBigInt(r2.lo, r2.hi, false).Cmp(wr2) != 0) {
				t.Fatalf("u256DivU128(%s, %s) mismatch", wantProd, cb)
			}
		}
	})
}

func buildFuzzPair(lo, hi uint64, extraByte uint8, neg bool, prec int) (Decimal, refDecimal) {
	v := u128ToBigInt(lo, hi, false)
	// When extraByte != 0, exercise >128-bit values as well (129..136 bits).
	if extraByte&0x03 == 0x03 {
		v.Add(v, new(big.Int).Lsh(big.NewInt(int64(extraByte>>2)+1), 128))
	}
	if neg {
		v.Neg(v)
	}
	return NewFromBigIntWithPrec(v, prec), refFromBigInt(v, prec)
}

func FuzzSVOArithmeticEquivalence(f *testing.F) {
	f.Add(uint64(123456789), uint64(0), uint8(0), false, uint8(4), uint64(98765), uint64(0), uint8(0), true, uint8(8), uint8(6), uint8(5))
	f.Add(uint64(math.MaxUint64), uint64(math.MaxUint64), uint8(0), false, uint8(0), uint64(1), uint64(0), uint8(0), false, uint8(0), uint8(0), uint8(3))
	f.Add(uint64(math.MaxUint64), uint64(math.MaxUint64), uint8(7), true, uint8(38), uint64(10), uint64(0), uint8(0), false, uint8(39), uint8(18), uint8(5))
	f.Fuzz(func(t *testing.T, alo, ahi uint64, aex uint8, aneg bool, ap uint8, blo, bhi uint64, bex uint8, bneg bool, bp, tp, modeIdx uint8) {
		p1 := int(ap % 45)
		p2 := int(bp % 45)
		target := int(tp % 45)
		modes := [...]RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven, RoundUnnecessary}
		mode := modes[int(modeIdx)%len(modes)]

		a, ra := buildFuzzPair(alo, ahi, aex, aneg, p1)
		b, rb := buildFuzzPair(blo, bhi, bex, bneg, p2)

		assertEquivalent(t, "a", a, ra)
		assertEquivalent(t, "b", b, rb)

		if a.Cmp(b) != ra.Cmp(rb) {
			t.Fatalf("Cmp mismatch: a=%s b=%s", a.StringWithTrailingZeros(), b.StringWithTrailingZeros())
		}
		assertEquivalent(t, "Add", a.Add(b), ra.Add(rb))
		assertEquivalent(t, "Sub", a.Sub(b), ra.Sub(rb))
		assertEquivalent(t, "MulExact", a.MulExact(b), ra.MulExact(rb))
		assertEquivalent(t, "Neg", a.Neg(), ra.Neg())
		assertEquivalent(t, "Abs", a.Abs(), ra.Abs())
		assertEquivalent(t, "Strip", a.StripTrailingZeros(), ra.StripTrailingZeros())
		assertEquivalent(t, "Floor", a.FloorWithPrec(target), ra.FloorWithPrec(target))
		assertEquivalent(t, "Shift", a.Shift(int(int8(tp%80))-40), ra.Shift(int(int8(tp%80))-40))

		var gd Decimal
		var wr refDecimal
		gp := capturePanic(func() { gd = a.Rescale(target, mode) })
		wp := capturePanic(func() { wr = ra.Rescale(target, mode) })
		checkSamePanic(t, "Rescale", gp, wp)
		if gp == nil {
			assertEquivalent(t, "Rescale", gd, wr)
		}

		gp = capturePanic(func() { gd = a.Mul(b, mode) })
		wp = capturePanic(func() { wr = ra.Mul(rb, mode) })
		checkSamePanic(t, "Mul", gp, wp)
		if gp == nil {
			assertEquivalent(t, "Mul", gd, wr)
		}

		gp = capturePanic(func() { gd = a.MulWithPrec(b, target, mode) })
		wp = capturePanic(func() { wr = ra.MulWithPrec(rb, target, mode) })
		checkSamePanic(t, "MulWithPrec", gp, wp)
		if gp == nil {
			assertEquivalent(t, "MulWithPrec", gd, wr)
		}

		if !rb.IsZero() {
			gq, gr := a.QuoRem(b)
			wq, wr2 := ra.QuoRem(rb)
			assertEquivalent(t, "QuoRem.q", gq, wq)
			assertEquivalent(t, "QuoRem.r", gr, wr2)

			gp = capturePanic(func() { gd = a.QuoWithPrec(b, target, mode) })
			wp = capturePanic(func() { wr = ra.QuoWithPrec(rb, target, mode) })
			checkSamePanic(t, "QuoWithPrec", gp, wp)
			if gp == nil {
				assertEquivalent(t, "QuoWithPrec", gd, wr)
			}
		}
	})
}

func FuzzSVOStringAndBinaryEquivalence(f *testing.F) {
	seeds := []string{
		"0", "-0", "+0", "0.000", "-0.00000000",
		"1", "-1", "123.4500", "-0.00000000123456789",
		"9223372036854775807", "-9223372036854775808", "18446744073709551615",
		"9999999999999999.999", "1844674407370955.1615", "1844674407370955.1616",
		"340282366920938463463374607431768211455",
		"-340282366920938463463374607431768211455",
		"340282366920938463463374607431768211456",
		"340282366920938463463.374607431768211455",
		"340282366920938463463.374607431768211456",
		"340282366920938463463374607431768211456.1234567890123456789x",
		"1.23456789e12", "-4.56E-18", "1e38", "1e39", "1e-39",
		"00000000000000000000000000000000000000000001.2300",
		"", ".", "1.", ".1", "1..2", "1e", "1e--2", "abc", "1e2000000",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		got, gerr := NewFromString(input)
		want, werr := refNewFromString(input)
		if (gerr == nil) != (werr == nil) {
			t.Fatalf("NewFromString(%q): gotErr=%v wantErr=%v", input, gerr, werr)
		}
		if gerr != nil {
			return
		}
		assertEquivalent(t, fmt.Sprintf("NewFromString(%q)", input), got, want)
	})
}
