package decimal

import (
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

func TestIntegerInspectionAgainstRationals(t *testing.T) {
	rng := rand.New(rand.NewPCG(112, 2026))
	for range 500 {
		coefficient, scale := rng.Int64(), rng.IntN(16)
		checkIntegerInspection(t, NewWithPrec(coefficient, scale), refNew(coefficient, scale))
	}
}

func checkIntegerInspection(t *testing.T, d Decimal, ref refDecimal) {
	t.Helper()
	assertReferenceState(t, "input", d, ref)
	r := ref.rational()
	wantInt, wantFraction := new(big.Int).QuoRem(refInit(ref).i, refPowerOfTen(ref.prec), new(big.Int))
	if d.isNeg() != (r.Sign() < 0) || d.IsInteger() != r.IsInt() || d.HasFraction() == r.IsInt() {
		t.Fatal("sign or integrality disagrees with independent rational")
	}
	part := d.IntPart()
	integer, fraction := d.Remainder()
	if part.Cmp(wantInt) != 0 || integer.Cmp(wantInt) != 0 || fraction.Cmp(wantFraction) != 0 {
		t.Fatalf("IntPart=%s Remainder=(%s,%s), want (%s,%s)", part, integer, fraction, wantInt, wantFraction)
	}
	gotI, exactI := d.Int64()
	wantI := r.IsInt() && r.Num().IsInt64()
	if exactI != wantI || exactI && gotI != r.Num().Int64() || !exactI && gotI != 0 {
		t.Fatalf("wrong Int64: (%d,%t) for %s", gotI, exactI, r)
	}
	gotU, exactU := d.Uint64()
	wantU := r.IsInt() && r.Num().IsUint64()
	if exactU != wantU || exactU && gotU != r.Num().Uint64() || !exactU && gotU != 0 {
		t.Fatalf("wrong Uint64: (%d,%t) for %s", gotU, exactU, r)
	}
	part.SetInt64(111)
	integer.SetInt64(222)
	fraction.SetInt64(333)
	assertReferenceState(t, "input after inspection and modification of results", d, ref)
}

func TestIntegerInspectionExtremeScale(t *testing.T) {
	for _, coefficient := range []int64{-1, 0, 1} {
		d := NewWithPrec(coefficient, math.MaxInt)
		before := captureDecimalState(d)
		if d.IsInteger() != (coefficient == 0) || d.IntPart().Sign() != 0 {
			t.Fatal("wrong tiny-value inspection")
		}
		if got, ok := d.Int64(); got != 0 || ok != (coefficient == 0) {
			t.Fatal("wrong tiny Int64")
		}
		if got, ok := d.Uint64(); got != 0 || ok != (coefficient == 0) {
			t.Fatal("wrong tiny Uint64")
		}
		if captureDecimalState(d) != before {
			t.Fatal("inspection changed scale or coefficient")
		}
	}
	for _, d := range []Decimal{Decimal{}, Zero} {
		before := captureDecimalState(d)
		part := d.IntPart()
		part.SetInt64(123)
		if !d.IsInteger() || captureDecimalState(d) != before {
			t.Fatal("zero inspection changed initialization or shared zero")
		}
	}
}

func TestRemainderBigCoefficientExtremeScale(t *testing.T) {
	magnitude := new(big.Int).Lsh(big.NewInt(1), 128)
	magnitude.Add(magnitude, big.NewInt(7))
	for _, coefficient := range []*big.Int{magnitude, new(big.Int).Neg(magnitude)} {
		for _, scale := range []int{coefficient.BitLen() - 1, coefficient.BitLen(), math.MaxInt} {
			d := NewFromBigIntWithPrec(coefficient, scale)
			assertDecimalInvariant(t, d)
			if d.big == nil {
				t.Fatal("expected a heap-backed coefficient")
			}
			want := decimalState{coefficient: coefficient.String(), scale: scale}
			// Even the smallest scale in this test gives 10^scale greater
			// than the magnitude. The quotient is zero and the signed
			// remainder is the original coefficient.
			integer, fraction := d.Remainder()
			if integer.Sign() != 0 || fraction.Cmp(coefficient) != 0 {
				t.Fatalf("scale %d: Remainder = (%s, %s), want (0, %s)", scale, integer, fraction, coefficient)
			}
			integer.SetInt64(1)
			if fraction.Cmp(coefficient) != 0 {
				t.Fatal("integer and fractional outputs share storage")
			}
			fraction.SetInt64(2)
			if integer.Cmp(big.NewInt(1)) != 0 || captureDecimalState(d) != want {
				t.Fatal("mutating Remainder outputs changed another result or the input")
			}
		}
	}
}
