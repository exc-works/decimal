package decimal

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"testing"
)

func TestGeneralFormatRoundingBoundaries(t *testing.T) {
	for _, tc := range []struct{ input, format, want string }{
		{"999.9", "%.3g", "1e+03"},
		{"999.9", "%#.3g", "1.00e+03"},
		{"-999.9", "%.3G", "-1E+03"},
		{"0.00009999", "%.3g", "0.0001"},
		{"0.00009999", "%#.3g", "0.000100"},
		{"-0.00009999", "%#.3G", "-0.000100"},
		{"999.5", "%.3g", "1e+03"},
		{"998.5", "%.3g", "998"},
		{"9.5", "%#.1g", "1.e+01"},
		{"1.25", "%.2g", "1.2"},
		{"1.35", "%.2g", "1.4"},
	} {
		if got := fmt.Sprintf(tc.format, MustFromString(tc.input)); got != tc.want {
			t.Errorf("%s(%s) = %q, want %q", tc.format, tc.input, got, tc.want)
		}
	}
}

func TestGeneralFormatExactBinaryValues(t *testing.T) {
	// These rationals are exactly representable by float64. Standard fmt is
	// an independent notation/rounding oracle, including halfway values.
	for coefficient := int64(-8191); coefficient <= 8191; coefficient += 31 {
		r := new(big.Rat).SetFrac(big.NewInt(coefficient), big.NewInt(256))
		d, err := NewFromBigRat(r)
		if err != nil {
			t.Fatal(err)
		}
		f, exact := r.Float64()
		if !exact {
			t.Fatal("inexact oracle input")
		}
		for _, format := range []string{"%.1g", "%.3g", "%#.4G", "%+012.2g"} {
			if got, want := fmt.Sprintf(format, d), fmt.Sprintf(format, f); got != want {
				t.Fatalf("%s(%s): got %q, want %q", format, d, got, want)
			}
		}
	}
}

func TestScientificExtremeScale(t *testing.T) {
	for _, scale := range []int{131072, math.MaxInt} {
		for _, coefficient := range []int64{1, -100} {
			d := NewWithPrec(coefficient, scale)
			want := "1.000000e-" + fmt.Sprint(scale)
			if coefficient < 0 {
				want = "-1.000000e-" + fmt.Sprint(scale-2)
			}
			if got := fmt.Sprintf("%.6e", d); got != want {
				t.Errorf("coefficient %d scale %d: got %s, want %s", coefficient, scale, got, want)
			}
		}
	}
}

func TestStripTrailingZerosExtremeScale(t *testing.T) {
	for _, sign := range []int64{1, -1} {
		coefficient, _ := new(big.Int).SetString("123456789012345678900", 10)
		coefficient.Mul(coefficient, big.NewInt(sign))
		for _, scale := range []int{1, 2, 131072, math.MaxInt} {
			d := NewFromBigIntWithPrec(coefficient, scale)
			got := d.StripTrailingZeros()
			removed := min(2, scale)
			want := new(big.Int).Quo(coefficient, safeGetPrecisionMultiplier(removed))
			if got.Precision() != scale-removed || got.BigInt().Cmp(want) != 0 || d.BigInt().Cmp(coefficient) != 0 {
				t.Fatalf("incorrect normalization at scale %d", scale)
			}
		}
	}
}

func BenchmarkScientificLargeScale(b *testing.B) {
	d := NewWithPrec(1, 131072)
	b.ReportAllocs()
	for b.Loop() {
		benchStringResult = fmt.Sprintf("%.6e", d)
	}
}

func BenchmarkStripLargeScale(b *testing.B) {
	coefficient, _ := new(big.Int).SetString("123456789012345678900", 10)
	d := NewFromBigIntWithPrec(coefficient, 131072)
	b.ReportAllocs()
	for b.Loop() {
		benchDecimalResult = d.StripTrailingZeros()
	}
}

func TestAlternateDecimalFormat(t *testing.T) {
	const large = "1234567890123456789012345678901234567890"
	formats := [...]string{"%#f", "%#.0f", "%#.0e", "%#.0E", "%#g", "%#.0g", "%#.1g", "%#.4g"}
	for _, tc := range []struct {
		input string
		want  [len(formats)]string
	}{
		{"0", [...]string{"0.", "0.", "0.e+00", "0.E+00", "0.00000", "0.", "0.", "0.000"}},
		{"2.50", [...]string{"2.50", "2.", "2.e+00", "2.E+00", "2.50000", "2.", "2.", "2.500"}},
		{"-3.50", [...]string{"-3.50", "-4.", "-4.e+00", "-4.E+00", "-3.50000", "-4.", "-4.", "-3.500"}},
		{large, [...]string{large + ".", large + ".", "1.e+39", "1.E+39", "1.23457e+39", "1.e+39", "1.e+39", "1.235e+39"}},
		{"-" + large, [...]string{"-" + large + ".", "-" + large + ".", "-1.e+39", "-1.E+39", "-1.23457e+39", "-1.e+39", "-1.e+39", "-1.235e+39"}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			d, ref := MustFromString(tc.input), mustReferenceDecimal(t, tc.input)
			for i, format := range formats {
				if got := fmt.Sprintf(format, d); got != tc.want[i] {
					t.Errorf("%s = %q, want %q", format, got, tc.want[i])
				}
				assertReferenceState(t, "formatted input", d, ref)
			}
		})
	}
}

func TestFormatBigCoefficient(t *testing.T) {
	const input = "-1234567890123456789012345678901234567890.1250"
	d, ref := MustFromString(input), mustReferenceDecimal(t, input)
	for _, tc := range []struct{ format, want string }{
		{"%e", "-1.234568e+39"},
		{"%E", "-1.234568E+39"},
		{"%g", "-1.234567890123456789012345678901234567890125e+39"},
		{"%G", "-1.234567890123456789012345678901234567890125E+39"},
		{"%f", input},
		{"%.2f", "-1234567890123456789012345678901234567890.12"},
	} {
		if got := fmt.Sprintf(tc.format, d); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.format, got, tc.want)
		}
		assertReferenceState(t, "formatted input", d, ref)
	}
}

func FuzzDecimalParseAndFormat(f *testing.F) {
	for _, seed := range []string{
		"", "1e-", "01.2.3", "+003.400", "1e-131073", "1e131072", "1e-131072", "\xff",
		"-0.00", "-0.00009999", "999.9500", "1.25",
		"340282366920938463463374607431768211455",
		"-340282366920938463463374607431768211456.1250",
	} {
		f.Add(seed, uint8(1))
	}
	f.Fuzz(func(t *testing.T, input string, precision uint8) {
		if len(input) > 512 {
			t.Skip()
		}
		want, refErr := refNewFromString(input)
		d, err := NewFromString(input)
		if refErr != nil {
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("invalid decimal: got %v, want ErrInvalidFormat", err)
			}
			assertReferenceState(t, "failed parse", d, refDecimal{})
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		assertReferenceState(t, "parsed decimal", d, want)

		fixed := fmt.Sprintf("%f", d)
		if fixed != want.StringWithTrailingZeros() {
			t.Fatal("fixed form differs from reference")
		}
		reparsed, err := NewFromString(fixed)
		if err != nil {
			t.Fatal(err)
		}
		assertReferenceState(t, "fixed round trip", reparsed, want)

		for _, format := range []string{"%g", "%G"} {
			rendered := fmt.Sprintf(format, d)
			rational, ok := new(big.Rat).SetString(rendered)
			if !ok || rational.Cmp(want.rational()) != 0 {
				t.Fatalf("%s failed to preserve the exact value", format)
			}
		}
		// Bound the requested output scale, independent of the parsed scale.
		scale := int(precision % 33)
		coefficient, _ := roundedRationalReference(want.rational(), scale, RoundHalfEven)
		rounded := refFromBigInt(coefficient, scale)
		if got := fmt.Sprintf("%.*f", scale, d); got != rounded.StringWithTrailingZeros() {
			t.Fatalf("fixed rounding differed at scale %d", scale)
		}
		assertReferenceState(t, "formatted source", d, want)
	})
}
