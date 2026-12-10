package decimal

import (
	"math/big"
	"strconv"
	"sync"
	"testing"
)

var ownershipCases = []struct {
	name, literal string
	heap          bool
}{
	{"inline", "1234.5607", false},
	{"heap", "-12345678901234567890123456789012345678901234567890.5607", true},
}

func forEachOwnershipCase(t *testing.T, check func(*testing.T, Decimal, refDecimal)) {
	t.Helper()
	for _, tc := range ownershipCases {
		t.Run(tc.name, func(t *testing.T) {
			d := MustFromString(tc.literal)
			ref := mustReferenceDecimal(t, tc.literal)
			if (d.big != nil) != tc.heap {
				t.Fatal("fixture uses the wrong coefficient representation")
			}
			assertReferenceState(t, "fixture", d, ref)
			check(t, d, ref)
			assertReferenceState(t, "fixture after operations", d, ref)
		})
	}
}

func runConcurrentWorkers(work func(int)) {
	var workers sync.WaitGroup
	for id := range 32 {
		workers.Go(func() { work(id) })
	}
	workers.Wait()
}

func TestConcurrentReadsImmutable(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, d Decimal, ref refDecimal) {
		compact, fixed := ref.String(), ref.StringWithTrailingZeros()
		rational := ref.rational()
		integer := new(big.Int).Quo(rational.Num(), rational.Denom())
		unit := refPowerOfTen(ref.prec)
		wantSum := new(big.Int).Add(ref.i, unit)
		wantDifference := new(big.Int).Sub(ref.i, unit)
		wantProduct := new(big.Int).Mul(ref.i, big.NewInt(10))
		runConcurrentWorkers(func(id int) {
			for range 128 {
				if d.String() != compact || d.StringWithTrailingZeros() != fixed ||
					d.IntPart().Cmp(integer) != 0 || d.Cmp(Zero) != ref.i.Sign() ||
					!matchesCoefficient(d, ref.i, ref.prec) {
					t.Errorf("worker %d observed an incorrect read", id)
					return
				}
				if !matchesCoefficient(d.Add(One), wantSum, ref.prec) ||
					!matchesCoefficient(d.Sub(One), wantDifference, ref.prec) ||
					!matchesCoefficient(d.Mul(Ten, RoundHalfEven), wantProduct, ref.prec) {
					t.Errorf("worker %d observed an incorrect arithmetic result", id)
					return
				}
			}
		})
	})
}

func matchesCoefficient(d Decimal, coefficient *big.Int, scale int) bool {
	return !d.IsNil() && d.Precision() == scale && d.BigInt().Cmp(coefficient) == 0 &&
		(d.big != nil) == (coefficient.BitLen() > 128)
}

func TestConcurrentOperationsOnSeparateValues(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, _ Decimal, ref refDecimal) {
		runConcurrentWorkers(func(id int) {
			coefficient := new(big.Int).Add(ref.i, big.NewInt(int64(id)))
			base := NewFromBigIntWithPrec(coefficient, ref.prec)
			for i := range 128 {
				stepCoeff := big.NewInt(int64(i + 1))
				step := NewWithPrec(int64(i+1), ref.prec)
				sum := base.Add(step)
				if !matchesCoefficient(sum, new(big.Int).Add(coefficient, stepCoeff), ref.prec) ||
					!matchesCoefficient(sum.Sub(step), coefficient, ref.prec) ||
					!matchesCoefficient(base.Mul(Ten, RoundHalfEven), new(big.Int).Mul(coefficient, big.NewInt(10)), ref.prec) ||
					!matchesCoefficient(base, coefficient, ref.prec) ||
					!matchesCoefficient(step, stepCoeff, ref.prec) {
					t.Errorf("worker %d, iteration %d: wrong result or mutated operand", id, i)
					return
				}
			}
		})
	})
}

func TestBigIntReturnsCopy(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, d Decimal, ref refDecimal) {
		got := d.BigInt()
		if got.Cmp(ref.i) != 0 {
			t.Fatalf("BigInt = %s, want %s", got, ref.i)
		}
		got.Add(got, big.NewInt(999))
	})
}

func TestBigRatReturnsCopy(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, d Decimal, ref refDecimal) {
		got := d.BigRat()
		if want := ref.rational(); got.Cmp(want) != 0 {
			t.Fatalf("BigRat = %s, want %s", got, want)
		}
		got.Num().Add(got.Num(), big.NewInt(999))
		got.Denom().Add(got.Denom(), big.NewInt(7))
	})
}

func TestBigIntConstructorsCopyInput(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, _ Decimal, ref refDecimal) {
		coefficient := new(big.Int).Set(ref.i)
		integer := NewFromBigInt(coefficient)
		scaled := NewFromBigIntWithPrec(coefficient, ref.prec)
		if coefficient.Cmp(ref.i) != 0 {
			t.Fatal("constructor mutated the supplied coefficient")
		}
		// Modify the existing words as well as the sign in the input.
		coefficient.Add(coefficient, big.NewInt(1)).Neg(coefficient)
		assertReferenceState(t, "NewFromBigInt", integer, refFromBigInt(ref.i, 0))
		assertReferenceState(t, "NewFromBigIntWithPrec", scaled, ref)
	})
}

func TestConcurrentJSONMarshal(t *testing.T) {
	forEachOwnershipCase(t, func(t *testing.T, d Decimal, ref refDecimal) {
		want := strconv.Quote(ref.String())
		runConcurrentWorkers(func(id int) {
			for range 128 {
				got, err := d.MarshalJSON()
				if err != nil || string(got) != want {
					t.Errorf("worker %d: MarshalJSON = %q, %v, want %q", id, got, err, want)
					return
				}
			}
		})
	})
}
