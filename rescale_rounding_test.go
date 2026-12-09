package decimal

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestSignificantFiguresMaxFigures(t *testing.T) {
	for _, text := range []string{"0.0012300", "-0.0012300"} {
		d := MustFromString(text)
		got := d.SignificantFigures(math.MaxInt, RoundUnnecessary)
		if got.Precision() != d.Precision() || !got.Equal(d) {
			t.Fatalf("SignificantFigures changed %s to %s", text, got.StringWithTrailingZeros())
		}
	}
}

func TestSignificantFiguresAtPowersOfTen(t *testing.T) {
	for _, n := range []int{1, 19, 128, 129, 2000} {
		power := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
		for _, delta := range []int64{-1, 0, 1} {
			for _, sign := range []int64{1, -1} {
				coeff := new(big.Int).Add(power, big.NewInt(delta))
				coeff.Mul(coeff, big.NewInt(sign))
				d := NewFromBigIntWithPrec(coeff, n+1)
				// 10^n-1 fits in n digits. At and above 10^n, discard one.
				wantScale := n + 1
				want := new(big.Int).Set(coeff)
				if delta >= 0 {
					wantScale--
					want.Quo(want, big.NewInt(10))
				}
				got := d.SignificantFigures(n, RoundDown)
				if got.Precision() != wantScale || got.BigInt().Cmp(want) != 0 {
					t.Fatalf("wrong rounding for sign=%d, exponent=%d, delta=%d", sign, n, delta)
				}
			}
		}
	}
}

func TestRescaleIndependentRounding(t *testing.T) {
	rng := rand.New(rand.NewPCG(998, 2026))
	for range 500 {
		d := NewWithPrec(rng.Int64N(200001)-100000, rng.IntN(8))
		prec := rng.IntN(10)
		for _, mode := range []RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven, RoundUnnecessary} {
			want, allowed := roundedRationalReference(d.BigRat(), prec, mode)
			checkRoundedResult(t, d, prec, want, allowed, func() Decimal { return d.Rescale(prec, mode) })
		}
	}
}

func TestSignificantFiguresIndependentRounding(t *testing.T) {
	for _, text := range []string{"123456.7", "123500.0", "124500.0", "999500.0", "100000.0", "12.345", "0.001235", "0.001245"} {
		for _, sign := range []string{"", "-"} {
			d := MustFromString(sign + text)
			for _, figures := range []int{1, 3, 6, 12} {
				digits := len(strings.TrimPrefix(d.BigInt().String(), "-"))
				target := figures - (digits - d.Precision())
				for _, mode := range []RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven, RoundUnnecessary} {
					r := d.BigRat()
					prec := min(d.Precision(), max(0, target))
					unit := big.NewInt(1)
					if target < 0 {
						unit.Exp(big.NewInt(10), big.NewInt(int64(-target)), nil)
						r.Quo(r, new(big.Rat).SetInt(unit))
					}
					want, allowed := roundedRationalReference(r, prec, mode)
					if allowed {
						want.Mul(want, unit)
					}
					checkRoundedResult(t, d, prec, want, allowed, func() Decimal { return d.SignificantFigures(figures, mode) })
				}
			}
		}
	}
}

func checkRoundedResult(t *testing.T, input Decimal, prec int, want *big.Int, allowed bool, call func() Decimal) {
	t.Helper()
	before := captureDecimalState(input)
	defer func() {
		if p := recover(); p != nil {
			err, ok := p.(error)
			if allowed || !ok || !errors.Is(err, ErrRoundUnnecessary) {
				t.Fatalf("unexpected panic: %v", p)
			}
		} else if !allowed {
			t.Fatal("missing rounding panic")
		}
		if captureDecimalState(input) != before {
			t.Fatal("rounding mutated input")
		}
	}()
	got := call()
	if !allowed || got.Precision() != prec || got.BigInt().Cmp(want) != 0 {
		t.Fatalf("input=%v got=%v scale=%d want coefficient=%v scale=%d", input, got, got.Precision(), want, prec)
	}
}
