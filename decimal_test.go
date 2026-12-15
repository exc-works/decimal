package decimal

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

func mustDecimal(t *testing.T, input string) Decimal {
	t.Helper()

	d, err := NewFromString(input)
	if err != nil {
		t.Fatalf("NewFromString(%q) returned error: %v", input, err)
	}
	return d
}

func assertPanic(t *testing.T, fn func()) {
	t.Helper()

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic, got nil")
		}
	}()
	fn()
}

func TestNewFromString(t *testing.T) {
	largeZeroFraction := "0." + strings.Repeat("0", 1000)

	tests := []struct {
		name          string
		input         string
		want          string
		wantPrecision int
		wantNeg       bool
		wantErr       bool
	}{
		{name: "empty", input: "", wantErr: true},
		{name: "trailing dot", input: "1.", wantErr: true},
		{name: "leading dot", input: ".1", wantErr: true},
		{name: "sign only", input: "-", wantErr: true},
		{name: "negative trailing dot", input: "-1.", wantErr: true},
		{name: "negative leading dot", input: "-.1", wantErr: true},
		{name: "large fractional zero precision", input: largeZeroFraction, want: "0", wantPrecision: 0, wantNeg: false},
		{name: "integer", input: "1", want: "1", wantPrecision: 0, wantNeg: false},
		{name: "zero", input: "0", want: "0", wantPrecision: 0, wantNeg: false},
		{name: "negative integer", input: "-1", want: "-1", wantPrecision: 0, wantNeg: true},
		{name: "fraction", input: "1.0001", want: "1.0001", wantPrecision: 4, wantNeg: false},
		{name: "negative fraction", input: "-1.0001", want: "-1.0001", wantPrecision: 4, wantNeg: true},
		{name: "scientific lower", input: "3.7154500000000011e-15", want: "0.0000000000000037154500000000011", wantPrecision: 31, wantNeg: false},
		{name: "scientific upper", input: "3.7154500000000011E-15", want: "0.0000000000000037154500000000011", wantPrecision: 31, wantNeg: false},
		{name: "scientific positive exponent", input: "3.7154e3", want: "3715.4", wantPrecision: 1, wantNeg: false},
		{name: "scientific negative exponent", input: "-3.7154e5", want: "-371540", wantPrecision: 0, wantNeg: true},
		{name: "exponent past precision cap rejected", input: "1e2000000000", wantErr: true},
		{name: "negative exponent past precision cap rejected", input: "1e-2000000000", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewFromString(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NewFromString(%q) expected error, got %s", tc.input, got.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("NewFromString(%q) returned error: %v", tc.input, err)
			}
			if got.Precision() != tc.wantPrecision {
				t.Fatalf("NewFromString(%q) precision = %d, want %d", tc.input, got.Precision(), tc.wantPrecision)
			}
			if got.IsNegative() != tc.wantNeg {
				t.Fatalf("NewFromString(%q) negative = %v, want %v", tc.input, got.IsNegative(), tc.wantNeg)
			}
			if got.String() != tc.want {
				t.Fatalf("NewFromString(%q) = %s, want %s", tc.input, got.String(), tc.want)
			}
		})
	}
}

func TestParseEightDigits(t *testing.T) {
	// Include non-ASCII bytes and every possible position of a carry or borrow.
	for i := range 8 {
		block := []byte("09090909")
		for b := range 256 {
			block[i] = byte(b)
			s := string(block)
			got, ok := parseEightDigits(s)
			want, err := strconv.ParseUint(s, 10, 64)
			if ok != (err == nil) || ok && got != want {
				t.Fatalf("parseEightDigits(%q) = (%d, %v), want (%d, %v)", s, got, ok, want, err == nil)
			}
		}
	}
}

func TestParseChunkBoundaries(t *testing.T) {
	// Put both the point and exponent at offsets around the 8-byte and
	// 19-digit boundaries, including coefficients that exceed uint128.
	lengths := []int{1, 7, 8, 9, 15, 16, 17, 18, 19, 20, 37, 38, 39, 40}
	digits := strings.Repeat("9876543210", 4)
	for _, left := range lengths {
		for _, right := range lengths {
			input := "-" + digits[:left] + "." + digits[:right] + "E-3"
			assertReferenceState(t, input, mustDecimal(t, input), mustReferenceDecimal(t, input))
		}
	}
	for _, input := range []string{
		"1.23", "0.00001", "0.00000000", "-0.00000000000000000000",
		"1e50", "-12345678901234567890.12345678E+40",
		"340282366920938463463374607431768211455",
		"340282366920938463463374607431768211456",
		strings.Repeat("0", 80) + "1.2300",
	} {
		assertReferenceState(t, input, mustDecimal(t, input), mustReferenceDecimal(t, input))
	}
}

func TestParseMalformedChunks(t *testing.T) {
	for _, tc := range []struct{ input, reason string }{
		{"12345678.12345678.0", "invalid decimal string"},
		{"12345678.e2", "invalid decimal string"},
		{"1234567\xff12345678", "mantissa is not numeric"},
		{strings.Repeat("9", 60) + ".12345678x", "mantissa is not numeric"},
		{"1.2.3e--2", "exponent is not numeric"},
		{"xE", "missing exponent"},
	} {
		got, err := NewFromString(tc.input)
		if !got.IsNil() || !errors.Is(err, ErrInvalidFormat) || !strings.Contains(err.Error(), tc.reason) {
			t.Fatalf("NewFromString(%q) = (%v, %v), want uninitialized value and %q", tc.input, got, err, tc.reason)
		}
	}
}

func TestNewFromFloat64(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		want  string
	}{
		{name: "zero", value: 0, want: "0"},
		{name: "negative zero", value: math.Copysign(0, -1), want: "0"},
		{name: "negative", value: -0.1, want: "-0.1"},
		{name: "largest finite", value: math.MaxFloat64, want: "1.7976931348623157e308"},
		{name: "smallest subnormal", value: math.SmallestNonzeroFloat64, want: "5e-324"},
		{name: "one", value: 1, want: "1"},
		{name: "one point one", value: 1.1, want: "1.1"},
		{name: "one point zero one", value: 1.01, want: "1.01"},
		{name: "one point zero zero one", value: 1.001, want: "1.001"},
		{name: "one point one billionth", value: 1.000000001, want: "1.000000001"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := NewFromFloat64(tc.value)
			assertReferenceState(t, "NewFromFloat64", got, mustReferenceDecimal(t, tc.want))
			if got.IsZero() && got.IsNegative() {
				t.Fatal("float zero retained a negative sign")
			}
		})
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(strconv.FormatFloat(value, 'g', -1, 64), func(t *testing.T) {
			got := capturePanic(func() { NewFromFloat64(value) })
			if err, ok := got.(error); !ok || !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("panic = %v, want ErrInvalidFormat", got)
			}
		})
	}
}

func TestNewFromStringSigns(t *testing.T) {
	for _, input := range []string{
		"--1", "-+1", "+-1", "++1", "--0.1", "-+0.1", "+-0.1", "++0.1",
		"1e--2", "1e-+2", "1e+-2", "1e++2", "1E--2", "--1e2",
		"1.2-3", "1e2-3", "+.1", "-.1", "+1.", "-1.", "+", "1e+", "1e-",
	} {
		t.Run(input, func(t *testing.T) {
			_, err := NewFromString(input)
			if !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("NewFromString(%q): got %v, want ErrInvalidFormat", input, err)
			}
		})
	}
	for _, tc := range []struct{ input, want string }{
		{"+1", "1"}, {"-1", "-1"}, {"+1.25", "1.25"}, {"-1.25", "-1.25"},
		{"1e+2", "100"}, {"1E-2", "0.01"}, {"-1e-2", "-0.01"},
		{" +1.20e+2 ", "120"}, {"-0.00e-2", "0"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := NewFromString(tc.input)
			if err != nil || got.String() != tc.want {
				t.Fatalf("NewFromString(%q): got %s, err %v; want %s", tc.input, got, err, tc.want)
			}
		})
	}
}

func TestInvalidRoundingModes(t *testing.T) {
	d := mustDecimal(t, "1.25")
	for _, mode := range []RoundingMode{-1, 99} {
		for _, tc := range []struct {
			name string
			call func()
		}{
			{"rescale same precision", func() { d.Rescale(2, mode) }},
			{"rescale increase precision", func() { d.Rescale(3, mode) }},
			{"rescale decrease precision", func() { d.Rescale(1, mode) }},
			{"rescale uninitialized", func() { (Decimal{}).Rescale(0, mode) }},
			{"significant zero", func() { Zero.SignificantFigures(2, mode) }},
			{"significant unchanged", func() { d.SignificantFigures(4, mode) }},
			{"significant fraction", func() { d.SignificantFigures(2, mode) }},
			{"significant integer", func() { New(123).SignificantFigures(2, mode) }},
			{"rational zero", func() { _, _ = NewFromBigRatWithPrec(new(big.Rat), 2, mode) }},
			{"rational exact", func() { _, _ = NewFromBigRatWithPrec(big.NewRat(1, 4), 2, mode) }},
			{"rational inexact", func() { _, _ = NewFromBigRatWithPrec(big.NewRat(1, 3), 2, mode) }},
			{"multiply exact", func() { One.Mul(One, mode) }},
			{"divide exact", func() { One.Quo(One, mode) }},
			{"divide with precision", func() { One.QuoWithPrec(One, 2, mode) }},
		} {
			t.Run(tc.name+"/"+strconv.Itoa(int(mode)), func(t *testing.T) { assertPanic(t, tc.call) })
		}
	}
}

func TestNewFromFloat32(t *testing.T) {
	tests := []struct {
		name  string
		value float32
		want  string
	}{
		{name: "zero", value: 0, want: "0"},
		{name: "negative zero", value: float32(math.Copysign(0, -1)), want: "0"},
		{name: "negative", value: -0.1, want: "-0.1"},
		{name: "largest finite", value: math.MaxFloat32, want: "3.4028235e38"},
		{name: "smallest subnormal", value: math.SmallestNonzeroFloat32, want: "1e-45"},
		{name: "one", value: 1, want: "1"},
		{name: "half", value: 0.5, want: "0.5"},
		{name: "fraction", value: 12.34, want: "12.34"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := NewFromFloat32(tc.value)
			assertReferenceState(t, "NewFromFloat32", got, mustReferenceDecimal(t, tc.want))
			if got.IsZero() && got.IsNegative() {
				t.Fatal("float zero retained a negative sign")
			}
		})
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(strconv.FormatFloat(value, 'g', -1, 32), func(t *testing.T) {
			got := capturePanic(func() { NewFromFloat32(float32(value)) })
			if err, ok := got.(error); !ok || !errors.Is(err, ErrInvalidFormat) {
				t.Fatalf("panic = %v, want ErrInvalidFormat", got)
			}
		})
	}
}

func TestNewFromBigRat(t *testing.T) {
	tests := []struct {
		name      string
		value     *big.Rat
		want      string
		wantPrec  int
		wantError bool
	}{
		{name: "half", value: big.NewRat(1, 2), want: "0.5", wantPrec: 1},
		{name: "negative fraction", value: big.NewRat(-7, 4), want: "-1.75", wantPrec: 2},
		{name: "integer", value: big.NewRat(5, 1), want: "5", wantPrec: 0},
		{name: "zero", value: big.NewRat(0, 7), want: "0", wantPrec: 0},
		{name: "non terminating", value: big.NewRat(1, 3), wantError: true},
		{name: "nil", value: nil, wantError: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.value != nil {
				before := tc.value.RatString()
				t.Cleanup(func() {
					if tc.value.RatString() != before {
						t.Error("constructor mutated the rational")
					}
				})
			}
			got, err := NewFromBigRat(tc.value)
			if tc.wantError {
				if err == nil {
					t.Fatalf("NewFromBigRat(%v) expected error, got %s", tc.value, got.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("NewFromBigRat(%v) returned error: %v", tc.value, err)
			}

			assertReferenceState(t, "NewFromBigRat", got, mustReferenceDecimal(t, tc.want).Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}
}

func TestNewFromBigRatWithPrec(t *testing.T) {
	tests := []struct {
		name      string
		value     *big.Rat
		prec      int
		mode      RoundingMode
		want      string
		wantPrec  int
		wantError bool
	}{
		{name: "non terminating round down", value: big.NewRat(1, 3), prec: 2, mode: RoundDown, want: "0.33", wantPrec: 2},
		{name: "non terminating round up", value: big.NewRat(1, 3), prec: 2, mode: RoundUp, want: "0.34", wantPrec: 2},
		{name: "negative non terminating round down", value: big.NewRat(-1, 3), prec: 2, mode: RoundDown, want: "-0.33", wantPrec: 2},
		{name: "negative non terminating round up", value: big.NewRat(-1, 3), prec: 2, mode: RoundUp, want: "-0.34", wantPrec: 2},
		{name: "half even tie", value: big.NewRat(1, 8), prec: 2, mode: RoundHalfEven, want: "0.12", wantPrec: 2},
		{name: "round up with tail beyond guard digit", value: big.NewRat(3300001, 10000000), prec: 2, mode: RoundUp, want: "0.34", wantPrec: 2},
		{name: "half even with tail beyond guard digit", value: big.NewRat(3250001, 10000000), prec: 2, mode: RoundHalfEven, want: "0.33", wantPrec: 2},
		{name: "keep zero scale", value: big.NewRat(0, 7), prec: 4, mode: RoundHalfEven, want: "0", wantPrec: 4},
		{name: "nil", value: nil, prec: 2, mode: RoundHalfEven, wantError: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.value != nil {
				before := tc.value.RatString()
				t.Cleanup(func() {
					if tc.value.RatString() != before {
						t.Error("constructor mutated the rational")
					}
				})
			}
			got, err := NewFromBigRatWithPrec(tc.value, tc.prec, tc.mode)
			if tc.wantError {
				if err == nil {
					t.Fatalf("NewFromBigRatWithPrec(%v, %d, %v) expected error, got %s", tc.value, tc.prec, tc.mode, got.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("NewFromBigRatWithPrec(%v, %d, %v) returned error: %v", tc.value, tc.prec, tc.mode, err)
			}

			assertReferenceState(t, "NewFromBigRatWithPrec", got, mustReferenceDecimal(t, tc.want).Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}

	t.Run("negative precision panics", func(t *testing.T) {
		assertPanic(t, func() {
			_, _ = NewFromBigRatWithPrec(big.NewRat(1, 3), -1, RoundHalfEven)
		})
	})
}

func TestNewFromBigRatWithPrecAgainstRationalRounding(t *testing.T) {
	inputs := []string{
		"0",
		"1.25",
		"-1.25",
		"2.345",
		"-2.345",
		"9.995",
		"-9.995",
		"123456789.5000",
	}

	targetPrecs := []int{0, 1, 2, 3, 4}
	modes := []RoundingMode{
		RoundDown,
		RoundUp,
		RoundCeiling,
		RoundHalfUp,
		RoundHalfDown,
		RoundHalfEven,
		RoundUnnecessary,
	}

	for _, input := range inputs {
		rat := mustReferenceDecimal(t, input).rational()

		for _, prec := range targetPrecs {
			for _, mode := range modes {
				name := input + "/prec=" + strconv.Itoa(prec) + "/mode=" + strconv.Itoa(int(mode))
				t.Run(name, func(t *testing.T) {
					before := rat.RatString()
					checkRationalRounding(t, rat, prec, mode, func() Decimal {
						got, err := NewFromBigRatWithPrec(rat, prec, mode)
						if err != nil {
							t.Fatal(err)
						}
						return got
					})
					if rat.RatString() != before {
						t.Fatal("constructor changed its input")
					}
				})
			}
		}
	}
}

func TestNewWithPrec(t *testing.T) {
	got := NewWithPrec(0, 18)
	if got.Precision() != 18 {
		t.Fatalf("Precision() = %d, want 18", got.Precision())
	}
	if got.Sign() != 0 {
		t.Fatalf("Sign() = %d, want 0", got.Sign())
	}
	if got.String() != "0" {
		t.Fatalf("String() = %s, want 0", got.String())
	}
	if got.StringWithTrailingZeros() != "0.000000000000000000" {
		t.Fatalf("StringWithTrailingZeros() = %s, want 0.000000000000000000", got.StringWithTrailingZeros())
	}
}

func TestNewFromUintWithAppendPrec(t *testing.T) {
	got := NewFromUintWithAppendPrec(1, 4)
	if got.Precision() != 4 {
		t.Fatalf("Precision() = %d, want 4", got.Precision())
	}
	if got.String() != "1" {
		t.Fatalf("String() = %s, want 1", got.String())
	}
	if got.StringWithTrailingZeros() != "1.0000" {
		t.Fatalf("StringWithTrailingZeros() = %s, want 1.0000", got.StringWithTrailingZeros())
	}
}

func TestNegativePrecisionPanics(t *testing.T) {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "new with prec", fn: func() { NewWithPrec(1, -1) }},
		{name: "new from int64", fn: func() { NewFromInt64(1, -1) }},
		{name: "new from uint64", fn: func() { NewFromUint64(1, -1) }},
		{name: "new from big int with prec", fn: func() { NewFromBigIntWithPrec(big.NewInt(1), -1) }},
		{name: "rescale", fn: func() { New(1).Rescale(-1, RoundDown) }},
		{name: "floor with prec", fn: func() { New(1).FloorWithPrec(-1) }},
		{name: "ceil with prec", fn: func() { New(1).CeilWithPrec(-1) }},
		{name: "truncate with prec", fn: func() { New(1).TruncateWithPrec(-1) }},
		{name: "round with prec", fn: func() { New(1).RoundWithPrec(-1) }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertPanic(t, tc.fn)
		})
	}
}

func TestDecimalAdd(t *testing.T) {
	tests := []struct {
		name  string
		left  Decimal
		right Decimal
		want  refDecimal
	}{
		{
			name:  "mixed precision",
			left:  NewFromUint64(1, 0),
			right: NewFromUint64(50, 1),
			want:  refNew(60, 1),
		},
		{
			name:  "same precision",
			left:  NewFromUint64(10, 1),
			right: NewFromUint64(5, 1),
			want:  refNew(15, 1),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("Add changed an operand")
				}
			})
			assertReferenceState(t, tc.name, tc.left.Add(tc.right), tc.want)
		})
	}
}

func TestDecimalSafeAdd(t *testing.T) {
	tests := []struct {
		name      string
		left      Decimal
		right     Decimal
		want      refDecimal
		wantPanic bool
	}{
		{
			name:  "positive result",
			left:  NewFromInt64(1, 0),
			right: NewFromUint64(5, 1),
			want:  refNew(15, 1),
		},
		{
			name:  "zero result",
			left:  NewFromInt64(1, 0),
			right: NewFromInt64(-10, 1),
			want:  refNew(0, 1),
		},
		{
			name:      "negative result panics",
			left:      NewFromInt64(1, 0),
			right:     NewFromInt64(-20, 1),
			wantPanic: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("SafeAdd changed an operand")
				}
			})
			if tc.wantPanic {
				assertPanic(t, func() {
					_ = tc.left.SafeAdd(tc.right)
				})
				return
			}
			assertReferenceState(t, tc.name, tc.left.SafeAdd(tc.right), tc.want)
		})
	}
}

func TestDecimalSafeSub(t *testing.T) {
	tests := []struct {
		name      string
		left      Decimal
		right     Decimal
		want      refDecimal
		wantPanic bool
	}{
		{
			name:  "positive result",
			left:  NewFromInt64(1, 0),
			right: NewFromUint64(5, 1),
			want:  refNew(5, 1),
		},
		{
			name:  "negative operand",
			left:  NewFromInt64(1, 0),
			right: NewFromInt64(-10, 1),
			want:  refNew(20, 1),
		},
		{
			name:      "negative result panics",
			left:      NewFromInt64(1, 0),
			right:     NewFromUint64(20, 1),
			wantPanic: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("SafeSub changed an operand")
				}
			})
			if tc.wantPanic {
				assertPanic(t, func() {
					_ = tc.left.SafeSub(tc.right)
				})
				return
			}
			assertReferenceState(t, tc.name, tc.left.SafeSub(tc.right), tc.want)
		})
	}
}

func TestDecimalMul(t *testing.T) {
	tests := []struct {
		name  string
		left  Decimal
		right Decimal
		mode  RoundingMode
		want  refDecimal
	}{
		{
			name:  "round down",
			left:  mustDecimal(t, "1.111"),
			right: mustDecimal(t, "1.111"),
			mode:  RoundDown,
			want:  mustReferenceDecimal(t, "1.234"),
		},
		{
			name:  "round up",
			left:  mustDecimal(t, "1.111"),
			right: mustDecimal(t, "1.111"),
			mode:  RoundUp,
			want:  mustReferenceDecimal(t, "1.235"),
		},
		{
			name:  "negative result",
			left:  mustDecimal(t, "-1.333"),
			right: mustDecimal(t, "1.333"),
			mode:  RoundUp,
			want:  mustReferenceDecimal(t, "-1.777"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("Mul changed an operand")
				}
			})
			got := tc.left.Mul(tc.right, tc.mode)
			assertReferenceState(t, tc.name, got, tc.want)
		})
	}
}

func TestDecimalMulExact(t *testing.T) {
	tests := []struct {
		name  string
		left  Decimal
		right Decimal
		want  refDecimal
	}{
		{
			name:  "precision is sum of inputs",
			left:  mustDecimal(t, "1.20"),
			right: mustDecimal(t, "2.30"),
			want:  mustReferenceDecimal(t, "2.7600"),
		},
		{
			name:  "mixed precision",
			left:  mustDecimal(t, "1.234"),
			right: mustDecimal(t, "2.5"),
			want:  mustReferenceDecimal(t, "3.0850"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("MulExact changed an operand")
				}
			})
			got := tc.left.MulExact(tc.right)
			assertReferenceState(t, tc.name, got, tc.want)

		})
	}
}

func TestDecimalQuo(t *testing.T) {
	tests := []struct {
		name  string
		left  Decimal
		right Decimal
		want  refDecimal
	}{
		{
			name:  "integer division rounds up",
			left:  mustDecimal(t, "5"),
			right: mustDecimal(t, "2"),
			want:  mustReferenceDecimal(t, "3"),
		},
		{
			name:  "negative over negative",
			left:  mustDecimal(t, "-5"),
			right: mustDecimal(t, "-2"),
			want:  mustReferenceDecimal(t, "3"),
		},
		{
			name:  "fractional division",
			left:  mustDecimal(t, "55"),
			right: mustDecimal(t, "100.0"),
			want:  mustReferenceDecimal(t, "0.6"),
		},
		{
			name:  "negative fractional division",
			left:  mustDecimal(t, "-55"),
			right: mustDecimal(t, "100.0"),
			want:  mustReferenceDecimal(t, "-0.6"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0, before1 := captureDecimalState(tc.left), captureDecimalState(tc.right)
			t.Cleanup(func() {
				if captureDecimalState(tc.left) != before0 || captureDecimalState(tc.right) != before1 {
					t.Error("Quo changed an operand")
				}
			})
			got := tc.left.Quo(tc.right, RoundUp)
			assertReferenceState(t, tc.name, got, tc.want)
		})
	}
}

func TestDecimalPower(t *testing.T) {
	tests := []struct {
		name  string
		value Decimal
		power int64
		want  refDecimal
	}{
		{
			name:  "zero power",
			value: mustDecimal(t, "2"),
			power: 0,
			want:  mustReferenceDecimal(t, "1"),
		},
		{
			name:  "positive power",
			value: mustDecimal(t, "2"),
			power: 3,
			want:  mustReferenceDecimal(t, "8"),
		},
		{
			name:  "negative odd base",
			value: mustDecimal(t, "-2"),
			power: 3,
			want:  mustReferenceDecimal(t, "-8"),
		},
		{
			name:  "fractional base",
			value: mustDecimal(t, "2.5"),
			power: 3,
			want:  mustReferenceDecimal(t, "15.6"),
		},
		{
			name:  "negative power",
			value: NewWithAppendPrec(2, 18),
			power: -1,
			want:  mustReferenceDecimal(t, "0.500000000000000000"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before0 := captureDecimalState(tc.value)
			t.Cleanup(func() {
				if captureDecimalState(tc.value) != before0 {
					t.Error("Power changed an operand")
				}
			})
			got := tc.value.Power(tc.power)
			assertReferenceState(t, tc.name, got, tc.want)
		})
	}
}

func TestQuoWithPrecSingleRounding(t *testing.T) {
	for _, mode := range []RoundingMode{RoundDown, RoundUp, RoundCeiling, RoundHalfUp, RoundHalfDown, RoundHalfEven} {
		for _, input := range []string{"16", "16.0", "-16.0", "17.0", "1.000", "-1.000"} {
			for _, divisor := range []int64{11, -11, 22} {
				a, b := mustDecimal(t, input), New(divisor)
				for prec := 0; prec <= 4; prec++ {
					exact := new(big.Rat).Quo(mustReferenceDecimal(t, input).rational(), big.NewRat(divisor, 1))
					checkRationalRounding(t, exact, prec, mode, func() Decimal {
						return a.QuoWithPrec(b, prec, mode)
					})
				}
			}
		}
	}
	assertReferenceState(t, "exact division", mustDecimal(t, "1.00").QuoWithPrec(New(4), 2, RoundUnnecessary), refNew(25, 2))
	assertPanic(t, func() { One.QuoWithPrec(New(3), 2, RoundUnnecessary) })
	assertPanic(t, func() { One.QuoWithPrec(One, -1, RoundDown) })
	assertPanic(t, func() { One.QuoWithPrec(Zero, 2, RoundDown) })
	assertPanic(t, func() { One.QuoWithPrec(One, 2, RoundingMode(99)) })
}

func TestRootsAcrossMagnitudes(t *testing.T) {
	for _, tc := range []struct {
		input string
		root  int64
		prec  int
		want  string
	}{
		{"1e200", 2, 2, "1e100"},
		{"4e200", 2, 2, "2e100"},
		{"1e20", 10, 2, "100"},
		{"-1e21", 3, 2, "-1e7"},
		{"1e-200", 2, 105, "1e-100"},
		{"8e-90", 3, 35, "2e-30"},
	} {
		got, err := mustDecimal(t, tc.input).ApproxRootWithPrec(tc.root, tc.prec)
		if err != nil {
			t.Fatalf("root(%s, %d): %v", tc.input, tc.root, err)
		}
		if !got.Equal(mustDecimal(t, tc.want)) || got.Precision() != tc.prec {
			t.Fatalf("root(%s, %d): got %s (precision %d), want %s (precision %d)", tc.input, tc.root, got, got.Precision(), tc.want, tc.prec)
		}
	}
}

func TestDecimalSqrtAndApproxRoot(t *testing.T) {
	sqrtTests := []struct {
		name     string
		value    Decimal
		want     refDecimal
		wantPrec int
	}{
		{
			name:     "integer input auto-bumps precision",
			value:    mustDecimal(t, "4"),
			want:     mustReferenceDecimal(t, "2"),
			wantPrec: defaultLogExpPrec,
		},
		{
			name:     "scaled integer input",
			value:    mustDecimal(t, "4.0000"),
			want:     mustReferenceDecimal(t, "2"),
			wantPrec: defaultLogExpPrec,
		},
		{
			name:     "decimal input",
			value:    mustDecimal(t, "16.0"),
			want:     mustReferenceDecimal(t, "4"),
			wantPrec: defaultLogExpPrec,
		},
		{
			name:     "fractional input",
			value:    NewWithPrec(25, 2),
			want:     refNew(5, 1),
			wantPrec: defaultLogExpPrec,
		},
	}

	for _, tc := range sqrtTests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.value.Sqrt()
			if err != nil {
				t.Fatalf("Sqrt() returned error: %v", err)
			}
			assertReferenceState(t, tc.name, got, tc.want.Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}

	t.Run("irrational sqrt(2) correctly rounds at the default scale", func(t *testing.T) {
		got, err := mustDecimal(t, "2").Sqrt()
		if err != nil {
			t.Fatal(err)
		}
		if got.Precision() != 20 || got.StringWithTrailingZeros() != "1.41421356237309504880" {
			t.Fatalf("Sqrt(2) = %s (scale %d)", got.StringWithTrailingZeros(), got.Precision())
		}
	})

	t.Run("SqrtWithPrec respects requested precision", func(t *testing.T) {
		got, err := mustDecimal(t, "2").SqrtWithPrec(18)
		if err != nil {
			t.Fatalf("SqrtWithPrec(18) returned error: %v", err)
		}
		if got.Precision() != 18 {
			t.Fatalf("Precision() = %d, want 18", got.Precision())
		}
		want := mustDecimal(t, "1.414213562373095049")
		if !got.Equal(want) {
			t.Fatalf("SqrtWithPrec(18) = %s, want %s", got, want)
		}
	})

	t.Run("negative input returns error", func(t *testing.T) {
		_, err := mustDecimal(t, "-4").Sqrt()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	approxRootTests := []struct {
		name     string
		value    Decimal
		root     int64
		want     refDecimal
		wantPrec int
	}{
		{
			name:     "fifth root of 3125",
			value:    mustDecimal(t, "3125.0000"),
			root:     5,
			want:     mustReferenceDecimal(t, "5"),
			wantPrec: defaultLogExpPrec,
		},
		{
			name:     "fifth root of 100000",
			value:    mustDecimal(t, "100000.0000"),
			root:     5,
			want:     mustReferenceDecimal(t, "10"),
			wantPrec: defaultLogExpPrec,
		},
	}

	for _, tc := range approxRootTests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.value.ApproxRoot(tc.root)
			if err != nil {
				t.Fatalf("ApproxRoot(%d) returned error: %v", tc.root, err)
			}
			assertReferenceState(t, tc.name, got, tc.want.Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}

	t.Run("ApproxRootWithPrec respects requested precision", func(t *testing.T) {
		got, err := mustDecimal(t, "3125").ApproxRootWithPrec(5, 4)
		if err != nil {
			t.Fatalf("ApproxRootWithPrec returned error: %v", err)
		}
		if got.Precision() != 4 {
			t.Fatalf("Precision() = %d, want 4", got.Precision())
		}
		if !got.Equal(mustDecimal(t, "5")) {
			t.Fatalf("ApproxRootWithPrec(5, 4) = %s, want 5", got)
		}
	})

	t.Run("invalid root", func(t *testing.T) {
		_, err := mustDecimal(t, "16.0").ApproxRoot(0)
		if !errors.Is(err, ErrInvalidRoot) {
			t.Fatalf("expected ErrInvalidRoot for zero root, got %v", err)
		}
		_, err = mustDecimal(t, "16.0").ApproxRoot(-2)
		if !errors.Is(err, ErrInvalidRoot) {
			t.Fatalf("expected ErrInvalidRoot for negative root, got %v", err)
		}
	})

	t.Run("even root of negative value", func(t *testing.T) {
		if _, err := mustDecimal(t, "-16.0").ApproxRoot(2); err == nil {
			t.Fatal("expected error for even root of negative value")
		}
	})
}

func TestDecimalLog2(t *testing.T) {
	bigLogInput := new(big.Int)
	if _, ok := bigLogInput.SetString("200000000000000000", 10); !ok {
		t.Fatal("failed to construct test big.Int")
	}

	tests := []struct {
		name     string
		value    Decimal
		want     refDecimal
		wantPrec int
	}{
		{
			name:     "log2 of 1",
			value:    NewWithAppendPrec(1, 18),
			want:     refNew(0, 0),
			wantPrec: 20,
		},
		{
			name:     "log2 of 2",
			value:    NewWithAppendPrec(2, 18),
			want:     refNew(1, 0),
			wantPrec: 20,
		},
		{
			name:     "log2 of 33",
			value:    NewWithAppendPrec(33, 18),
			want:     mustReferenceDecimal(t, "5.04439411935845343765"),
			wantPrec: 20,
		},
		{
			name:     "log2 of 2.12345678",
			value:    mustDecimal(t, "2.12345678"),
			want:     mustReferenceDecimal(t, "1.08641474493950846685"),
			wantPrec: 20,
		},
		{
			name:     "log2 of 0.2",
			value:    NewFromBigIntWithPrec(bigLogInput, 18),
			want:     mustReferenceDecimal(t, "-2.32192809488736234787"),
			wantPrec: 20,
		},
		{
			name:     "log2 of tiny number",
			value:    NewWithPrec(2, 18),
			want:     mustReferenceDecimal(t, "-58.79470570797252226167"),
			wantPrec: 20,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.value.Log2()
			assertReferenceState(t, tc.name, got, tc.want.Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}
}

func TestDecimalRescale(t *testing.T) {
	tests := []struct {
		name     string
		value    Decimal
		prec     int
		mode     RoundingMode
		want     refDecimal
		wantPrec int
	}{
		{
			name:     "increase precision",
			value:    New(1),
			prec:     2,
			mode:     RoundDown,
			want:     refNew(1, 0),
			wantPrec: 2,
		},
		{
			name:     "round down",
			value:    NewWithPrec(55, 1),
			prec:     0,
			mode:     RoundDown,
			want:     refNew(5, 0),
			wantPrec: 0,
		},
		{
			name:     "round up",
			value:    NewWithPrec(55, 1),
			prec:     0,
			mode:     RoundUp,
			want:     refNew(6, 0),
			wantPrec: 0,
		},
		{
			name:     "round ceiling with negative value",
			value:    NewWithPrec(-55, 1),
			prec:     0,
			mode:     RoundCeiling,
			want:     refNew(-5, 0),
			wantPrec: 0,
		},
		{
			name:     "round half up",
			value:    NewWithPrec(25, 1),
			prec:     0,
			mode:     RoundHalfUp,
			want:     refNew(3, 0),
			wantPrec: 0,
		},
		{
			name:     "round half down",
			value:    NewWithPrec(25, 1),
			prec:     0,
			mode:     RoundHalfDown,
			want:     refNew(2, 0),
			wantPrec: 0,
		},
		{
			name:     "round half even",
			value:    NewWithPrec(25, 1),
			prec:     0,
			mode:     RoundHalfEven,
			want:     refNew(2, 0),
			wantPrec: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.value.Rescale(tc.prec, tc.mode)
			assertReferenceState(t, tc.name, got, tc.want.Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}

	t.Run("round unnecessary panics on inexact value", func(t *testing.T) {
		assertPanic(t, func() {
			NewWithPrec(10001, 4).Rescale(0, RoundUnnecessary)
		})
	})

	t.Run("round unnecessary succeeds on exact value", func(t *testing.T) {
		got := NewWithPrec(10000, 4).Rescale(0, RoundUnnecessary)
		assertReferenceState(t, "exact rescale", got, refNew(1, 0))
	})
}

func TestDecimalShift(t *testing.T) {
	tests := []struct {
		name     string
		input    Decimal
		places   int
		want     refDecimal
		wantPrec int
	}{
		{
			name:     "shift right within precision",
			input:    mustDecimal(t, "12.34"),
			places:   1,
			want:     mustReferenceDecimal(t, "123.4"),
			wantPrec: 1,
		},
		{
			name:     "shift right beyond precision",
			input:    mustDecimal(t, "12.34"),
			places:   4,
			want:     mustReferenceDecimal(t, "123400"),
			wantPrec: 0,
		},
		{
			name:     "shift left",
			input:    mustDecimal(t, "12.34"),
			places:   -3,
			want:     mustReferenceDecimal(t, "0.01234"),
			wantPrec: 5,
		},
		{
			name:     "negative value",
			input:    mustDecimal(t, "-12.34"),
			places:   2,
			want:     mustReferenceDecimal(t, "-1234"),
			wantPrec: 0,
		},
		{
			name:     "zero value",
			input:    NewWithPrec(0, 2),
			places:   -4,
			want:     refNew(0, 6),
			wantPrec: 6,
		},
		{
			name:     "zero places",
			input:    mustDecimal(t, "12.34"),
			places:   0,
			want:     mustReferenceDecimal(t, "12.34"),
			wantPrec: 2,
		},
		{
			name:     "nil decimal",
			input:    Decimal{},
			places:   3,
			want:     refNew(0, 0),
			wantPrec: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.input.Shift(tc.places)
			assertReferenceState(t, tc.name, got, tc.want.Rescale(tc.wantPrec, RoundUnnecessary))
		})
	}
}

func TestDecimalIntegerRoundingMethods(t *testing.T) {
	tests := []struct {
		name         string
		input        Decimal
		wantFloor    string
		wantCeil     string
		wantTruncate string
		wantRound    string
	}{
		{
			name:         "positive fractional",
			input:        mustDecimal(t, "1.9"),
			wantFloor:    "1",
			wantCeil:     "2",
			wantTruncate: "1",
			wantRound:    "2",
		},
		{
			name:         "negative fractional",
			input:        mustDecimal(t, "-1.9"),
			wantFloor:    "-2",
			wantCeil:     "-1",
			wantTruncate: "-1",
			wantRound:    "-2",
		},
		{
			name:         "half even tie rounds down to even",
			input:        mustDecimal(t, "2.5"),
			wantFloor:    "2",
			wantCeil:     "3",
			wantTruncate: "2",
			wantRound:    "2",
		},
		{
			name:         "half even tie rounds up to even",
			input:        mustDecimal(t, "3.5"),
			wantFloor:    "3",
			wantCeil:     "4",
			wantTruncate: "3",
			wantRound:    "4",
		},
		{
			name:         "negative half even tie",
			input:        mustDecimal(t, "-2.5"),
			wantFloor:    "-3",
			wantCeil:     "-2",
			wantTruncate: "-2",
			wantRound:    "-2",
		},
		{
			name:         "trailing zeros integer",
			input:        mustDecimal(t, "2.000"),
			wantFloor:    "2",
			wantCeil:     "2",
			wantTruncate: "2",
			wantRound:    "2",
		},
		{
			name:         "zero value",
			input:        Decimal{},
			wantFloor:    "0",
			wantCeil:     "0",
			wantTruncate: "0",
			wantRound:    "0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cases := []struct {
				name string
				got  Decimal
				want string
			}{
				{name: "Floor", got: tc.input.Floor(), want: tc.wantFloor},
				{name: "Ceil", got: tc.input.Ceil(), want: tc.wantCeil},
				{name: "Truncate", got: tc.input.Truncate(), want: tc.wantTruncate},
				{name: "Round", got: tc.input.Round(), want: tc.wantRound},
			}

			for _, method := range cases {
				t.Run(method.name, func(t *testing.T) {
					want := mustReferenceDecimal(t, method.want).Rescale(0, RoundUnnecessary)
					assertReferenceState(t, method.name, method.got, want)
				})
			}
		})
	}
}

func TestDecimalRoundingMethodsWithPrecision(t *testing.T) {
	tests := []struct {
		name         string
		input        Decimal
		prec         int
		wantFloor    string
		wantCeil     string
		wantTruncate string
		wantRound    string
		wantPrec     int
	}{
		{
			name:         "positive value",
			input:        mustDecimal(t, "1.239"),
			prec:         2,
			wantFloor:    "1.23",
			wantCeil:     "1.24",
			wantTruncate: "1.23",
			wantRound:    "1.24",
			wantPrec:     2,
		},
		{
			name:         "negative value",
			input:        mustDecimal(t, "-1.239"),
			prec:         2,
			wantFloor:    "-1.24",
			wantCeil:     "-1.23",
			wantTruncate: "-1.23",
			wantRound:    "-1.24",
			wantPrec:     2,
		},
		{
			name:         "half even tie",
			input:        mustDecimal(t, "1.245"),
			prec:         2,
			wantFloor:    "1.24",
			wantCeil:     "1.25",
			wantTruncate: "1.24",
			wantRound:    "1.24",
			wantPrec:     2,
		},
		{
			name:         "increase precision",
			input:        mustDecimal(t, "1.2"),
			prec:         4,
			wantFloor:    "1.2",
			wantCeil:     "1.2",
			wantTruncate: "1.2",
			wantRound:    "1.2",
			wantPrec:     4,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cases := []struct {
				name string
				got  Decimal
				want string
			}{
				{name: "FloorWithPrec", got: tc.input.FloorWithPrec(tc.prec), want: tc.wantFloor},
				{name: "CeilWithPrec", got: tc.input.CeilWithPrec(tc.prec), want: tc.wantCeil},
				{name: "TruncateWithPrec", got: tc.input.TruncateWithPrec(tc.prec), want: tc.wantTruncate},
				{name: "RoundWithPrec", got: tc.input.RoundWithPrec(tc.prec), want: tc.wantRound},
			}

			for _, method := range cases {
				t.Run(method.name, func(t *testing.T) {
					want := mustReferenceDecimal(t, method.want).Rescale(tc.wantPrec, RoundUnnecessary)
					assertReferenceState(t, method.name, method.got, want)
				})
			}
		})
	}
}

func TestDecimalIsIntegerAndHasFraction(t *testing.T) {
	tests := []struct {
		name         string
		input        Decimal
		wantInteger  bool
		wantFraction bool
	}{
		{name: "integer", input: New(1), wantInteger: true, wantFraction: false},
		{name: "trailing zeros", input: mustDecimal(t, "1.000"), wantInteger: true, wantFraction: false},
		{name: "fraction", input: mustDecimal(t, "1.2"), wantInteger: false, wantFraction: true},
		{name: "negative trailing zeros", input: mustDecimal(t, "-2.0"), wantInteger: true, wantFraction: false},
		{name: "zero value", input: Decimal{}, wantInteger: true, wantFraction: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.input.IsInteger(); got != tc.wantInteger {
				t.Fatalf("IsInteger() = %v, want %v", got, tc.wantInteger)
			}
			if got := tc.input.HasFraction(); got != tc.wantFraction {
				t.Fatalf("HasFraction() = %v, want %v", got, tc.wantFraction)
			}
			if tc.input.HasFraction() == tc.input.IsInteger() {
				t.Fatal("HasFraction() should be the inverse of IsInteger()")
			}
		})
	}
}

func TestDecimalQuoRem(t *testing.T) {
	tests := []struct {
		name      string
		left      Decimal
		right     Decimal
		wantQuo   string
		wantRem   string
		wantRecom string
	}{
		{
			name:      "positive integers",
			left:      New(7),
			right:     New(3),
			wantQuo:   "2",
			wantRem:   "1",
			wantRecom: "7",
		},
		{
			name:      "positive over negative",
			left:      New(7),
			right:     New(-3),
			wantQuo:   "-2",
			wantRem:   "1",
			wantRecom: "7",
		},
		{
			name:      "negative over positive",
			left:      New(-7),
			right:     New(3),
			wantQuo:   "-2",
			wantRem:   "-1",
			wantRecom: "-7",
		},
		{
			name:      "negative integers",
			left:      New(-7),
			right:     New(-3),
			wantQuo:   "2",
			wantRem:   "-1",
			wantRecom: "-7",
		},
		{
			name:      "fractional operands",
			left:      mustDecimal(t, "5.50"),
			right:     mustDecimal(t, "2.0"),
			wantQuo:   "2",
			wantRem:   "1.50",
			wantRecom: "5.50",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			beforeLeft, beforeRight := captureDecimalState(tc.left), captureDecimalState(tc.right)
			gotQuo, gotRem := tc.left.QuoRem(tc.right)

			assertReferenceState(t, tc.name, gotQuo, mustReferenceDecimal(t, tc.wantQuo))
			assertReferenceState(t, tc.name, gotRem, mustReferenceDecimal(t, tc.wantRem))

			recombined := gotQuo.MulExact(tc.right).Add(gotRem)
			assertReferenceState(t, tc.name, recombined, mustReferenceDecimal(t, tc.wantRecom))
			if captureDecimalState(tc.left) != beforeLeft || captureDecimalState(tc.right) != beforeRight {
				t.Fatal("operation changed an operand")
			}
		})
	}
}

func TestDecimalQuoRemPanicsOnZeroDivisor(t *testing.T) {
	assertPanic(t, func() {
		_, _ = New(1).QuoRem(Zero)
	})
}

func TestDecimalQuoPanicsOnInvalidRoundingMode(t *testing.T) {
	// Exact division must still validate the rounding mode so that the godoc
	// contract ("panics if … roundingMode is invalid") holds even when the
	// remainder is zero.
	t.Run("exact division", func(t *testing.T) {
		assertPanic(t, func() {
			_ = New(4).Quo(New(2), RoundingMode(99))
		})
	})

	t.Run("inexact division", func(t *testing.T) {
		assertPanic(t, func() {
			_ = New(5).Quo(New(2), RoundingMode(99))
		})
	})
}

func TestDecimalQuoPanicsOnZeroDivisor(t *testing.T) {
	assertPanic(t, func() {
		_ = New(1).Quo(Zero, RoundDown)
	})
}

func TestDecimalMod(t *testing.T) {
	tests := []struct {
		name  string
		left  Decimal
		right Decimal
		want  string
	}{
		{name: "positive integers", left: New(7), right: New(3), want: "1"},
		{name: "positive over negative", left: New(7), right: New(-3), want: "1"},
		{name: "negative over positive", left: New(-7), right: New(3), want: "-1"},
		{name: "negative integers", left: New(-7), right: New(-3), want: "-1"},
		{name: "fractional operands", left: mustDecimal(t, "5.50"), right: mustDecimal(t, "2.0"), want: "1.50"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			beforeLeft, beforeRight := captureDecimalState(tc.left), captureDecimalState(tc.right)
			assertReferenceState(t, tc.name, tc.left.Mod(tc.right), mustReferenceDecimal(t, tc.want))
			if captureDecimalState(tc.left) != beforeLeft || captureDecimalState(tc.right) != beforeRight {
				t.Fatal("operation changed an operand")
			}
		})
	}
}

func TestDecimalModPanicsOnZeroDivisor(t *testing.T) {
	assertPanic(t, func() {
		_ = New(1).Mod(Zero)
	})
}

func TestDecimalFloat64(t *testing.T) {
	overflow := NewFromBigInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(400), nil))

	tests := []struct {
		name      string
		input     Decimal
		want      float64
		wantExact bool
		checkInf  bool
		infSign   int
	}{
		{name: "exact integer", input: New(42), want: 42, wantExact: true},
		{name: "exact fraction", input: mustDecimal(t, "0.5"), want: 0.5, wantExact: true},
		{name: "inexact fraction", input: mustDecimal(t, "0.1"), want: 0.1, wantExact: false},
		{name: "zero value", input: Decimal{}, want: 0, wantExact: true},
		{name: "positive overflow", input: overflow, want: math.Inf(1), wantExact: false, checkInf: true, infSign: 1},
		{name: "negative overflow", input: overflow.Neg(), want: math.Inf(-1), wantExact: false, checkInf: true, infSign: -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, exact := tc.input.Float64()
			if tc.checkInf {
				if !math.IsInf(got, tc.infSign) {
					t.Fatalf("Float64() = %v, want %v", got, tc.want)
				}
			} else if got != tc.want {
				t.Fatalf("Float64() = %v, want %v", got, tc.want)
			}
			if exact != tc.wantExact {
				t.Fatalf("Float64() exact = %v, want %v", exact, tc.wantExact)
			}
		})
	}
}

func TestDecimalFloat32(t *testing.T) {
	overflow := NewFromBigInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(400), nil))

	tests := []struct {
		name      string
		input     Decimal
		want      float32
		wantExact bool
		checkInf  bool
		infSign   int
	}{
		{name: "exact integer", input: New(42), want: 42, wantExact: true},
		{name: "exact fraction", input: mustDecimal(t, "0.5"), want: 0.5, wantExact: true},
		{name: "inexact fraction", input: mustDecimal(t, "0.1"), want: 0.1, wantExact: false},
		{name: "zero value", input: Decimal{}, want: 0, wantExact: true},
		{name: "positive overflow", input: overflow, want: float32(math.Inf(1)), wantExact: false, checkInf: true, infSign: 1},
		{name: "negative overflow", input: overflow.Neg(), want: float32(math.Inf(-1)), wantExact: false, checkInf: true, infSign: -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, exact := tc.input.Float32()
			if tc.checkInf {
				if !math.IsInf(float64(got), tc.infSign) {
					t.Fatalf("Float32() = %v, want %v", got, tc.want)
				}
			} else if got != tc.want {
				t.Fatalf("Float32() = %v, want %v", got, tc.want)
			}
			if exact != tc.wantExact {
				t.Fatalf("Float32() exact = %v, want %v", exact, tc.wantExact)
			}
		})
	}
}

func TestDecimalBigRat(t *testing.T) {
	tests := []struct {
		name  string
		input Decimal
		want  *big.Rat
	}{
		{name: "positive integer", input: New(42), want: big.NewRat(42, 1)},
		{name: "negative fraction", input: mustDecimal(t, "-12.34"), want: big.NewRat(-617, 50)},
		{name: "fraction with trailing zeros", input: mustDecimal(t, "1.2300"), want: big.NewRat(123, 100)},
		{name: "zero", input: Zero, want: big.NewRat(0, 1)},
		{name: "zero value", input: Decimal{}, want: big.NewRat(0, 1)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.input.BigRat()
			if got.Cmp(tc.want) != 0 {
				t.Fatalf("BigRat() = %s, want %s", got.RatString(), tc.want.RatString())
			}
		})
	}

	t.Run("returned rat does not mutate decimal", func(t *testing.T) {
		input := mustDecimal(t, "12.34")

		got := input.BigRat()
		got.Add(got, big.NewRat(1, 3))

		assertReferenceState(t, "BigRat input", input, refNew(1234, 2))

		again := input.BigRat()
		want := big.NewRat(617, 50)
		if again.Cmp(want) != 0 {
			t.Fatalf("BigRat() after mutation = %s, want %s", again.RatString(), want.RatString())
		}
	})
}

func TestDecimalInt64(t *testing.T) {
	tests := []struct {
		name   string
		input  Decimal
		want   int64
		wantOK bool
	}{
		{name: "exact integer", input: New(42), want: 42, wantOK: true},
		{name: "exact trailing zeros", input: mustDecimal(t, "42.0"), want: 42, wantOK: true},
		{name: "negative integer", input: New(-42), want: -42, wantOK: true},
		{name: "max int64", input: mustDecimal(t, "9223372036854775807"), want: math.MaxInt64, wantOK: true},
		{name: "min int64", input: mustDecimal(t, "-9223372036854775808"), want: math.MinInt64, wantOK: true},
		{name: "non integer", input: mustDecimal(t, "42.5"), want: 0, wantOK: false},
		{name: "overflow", input: mustDecimal(t, "9223372036854775808"), want: 0, wantOK: false},
		{name: "zero value", input: Decimal{}, want: 0, wantOK: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.input.Int64()
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("Int64() = (%d, %v), want (%d, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestDecimalUint64(t *testing.T) {
	tests := []struct {
		name   string
		input  Decimal
		want   uint64
		wantOK bool
	}{
		{name: "exact integer", input: New(42), want: 42, wantOK: true},
		{name: "exact trailing zeros", input: mustDecimal(t, "42.0"), want: 42, wantOK: true},
		{name: "max uint64", input: mustDecimal(t, "18446744073709551615"), want: math.MaxUint64, wantOK: true},
		{name: "negative integer", input: New(-1), want: 0, wantOK: false},
		{name: "non integer", input: mustDecimal(t, "42.5"), want: 0, wantOK: false},
		{name: "overflow", input: mustDecimal(t, "18446744073709551616"), want: 0, wantOK: false},
		{name: "zero value", input: Decimal{}, want: 0, wantOK: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.input.Uint64()
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("Uint64() = (%d, %v), want (%d, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestDecimalStripTrailingZeros(t *testing.T) {
	tests := []struct {
		name  string
		value Decimal
		want  string
	}{
		{name: "zero", value: mustDecimal(t, "0"), want: "0"},
		{name: "zero with decimals", value: NewWithPrec(0, 2), want: "0"},
		{name: "simple fractional", value: mustDecimal(t, "0.10"), want: "0.1"},
		{name: "already stripped", value: mustDecimal(t, "0.11"), want: "0.11"},
		{name: "large trailing zeros", value: mustDecimal(t, "0.110000000000"), want: "0.11"},
		{name: "positive integer scale", value: mustDecimal(t, "1.100"), want: "1.1"},
		{name: "negative zero with decimals", value: mustDecimal(t, "-0.00"), want: "0"},
		{name: "negative fractional", value: mustDecimal(t, "-0.110000000000"), want: "-0.11"},
		{name: "negative integer scale", value: mustDecimal(t, "-1.100"), want: "-1.1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := captureDecimalState(tc.value)
			got := tc.value.StripTrailingZeros()
			assertReferenceState(t, "StripTrailingZeros", got, mustReferenceDecimal(t, tc.want))
			if got.StringWithTrailingZeros() != tc.want || captureDecimalState(tc.value) != before {
				t.Fatalf("StripTrailingZeros fixed form = %q, want %q, or input changed", got.StringWithTrailingZeros(), tc.want)
			}
		})
	}
}

func TestDecimalSignificantFigures(t *testing.T) {
	tests := []struct {
		name    string
		value   Decimal
		figures int
		mode    RoundingMode
		want    string
	}{
		{name: "zero", value: mustDecimal(t, "0"), figures: 1, mode: RoundUp, want: "0"},
		{name: "scaled zero", value: NewWithPrec(0, 3), figures: 1, mode: RoundUp, want: "0.000"},
		{name: "retained zeros", value: mustDecimal(t, "1.200"), figures: 5, mode: RoundUp, want: "1.200"},
		{name: "subunitary", value: mustDecimal(t, "0.001001"), figures: 1, mode: RoundUp, want: "0.002"},
		{name: "subunitary two figures", value: mustDecimal(t, "0.001001"), figures: 2, mode: RoundUp, want: "0.0011"},
		{name: "subunitary exact", value: mustDecimal(t, "0.001001"), figures: 4, mode: RoundUp, want: "0.001001"},
		{name: "negative subunitary", value: mustDecimal(t, "-0.001001"), figures: 2, mode: RoundUp, want: "-0.0011"},
		{name: "unitary", value: mustDecimal(t, "1.001001"), figures: 2, mode: RoundUp, want: "1.1"},
		{name: "large unitary", value: mustDecimal(t, "1111.001001"), figures: 5, mode: RoundUp, want: "1111.1"},
		{name: "negative large unitary", value: mustDecimal(t, "-1111.001001"), figures: 5, mode: RoundUp, want: "-1111.1"},
		{name: "round to tens", value: mustDecimal(t, "123.456"), figures: 2, mode: RoundHalfEven, want: "120"},
		{name: "round to hundreds", value: mustDecimal(t, "123.456"), figures: 1, mode: RoundHalfEven, want: "100"},
		{name: "round with carry expansion", value: mustDecimal(t, "999"), figures: 2, mode: RoundHalfEven, want: "1000"},
		{name: "negative round to tens", value: mustDecimal(t, "-123.456"), figures: 2, mode: RoundHalfEven, want: "-120"},
		{name: "round down toward zero at tens", value: mustDecimal(t, "199"), figures: 1, mode: RoundDown, want: "100"},
		{name: "round up away from zero at tens", value: mustDecimal(t, "199"), figures: 1, mode: RoundUp, want: "200"},
		{name: "negative round down toward zero at tens", value: mustDecimal(t, "-199"), figures: 1, mode: RoundDown, want: "-100"},
		{name: "negative round up away from zero at tens", value: mustDecimal(t, "-199"), figures: 1, mode: RoundUp, want: "-200"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := captureDecimalState(tc.value)
			got := tc.value.SignificantFigures(tc.figures, tc.mode)
			want := mustReferenceDecimal(t, tc.want)
			// The reference text parser normalizes zero. The fixed-format
			// expectation spells out the scale even for zero.
			if _, fraction, hasPoint := strings.Cut(tc.want, "."); hasPoint {
				want.prec = len(fraction)
			}
			assertReferenceState(t, "SignificantFigures", got, want)
			if got.StringWithTrailingZeros() != tc.want || captureDecimalState(tc.value) != before {
				t.Fatalf("SignificantFigures fixed form = %q, want %q, or input changed", got.StringWithTrailingZeros(), tc.want)
			}
		})
	}
}

func TestDecimalSignificantFiguresInvalidCount(t *testing.T) {
	input := mustDecimal(t, "1.250")
	for _, figures := range []int{0, -1} {
		assertPanic(t, func() { input.SignificantFigures(figures, RoundHalfEven) })
		assertReferenceState(t, "input", input, refNew(1250, 3))
	}
}

func TestConstructorBoundaries(t *testing.T) {
	zero := new(big.Int)
	for _, tc := range []struct {
		name string
		got  Decimal
		want refDecimal
	}{
		{"zero uint with appended scale", NewFromUintWithAppendPrec(0, 41), refNew(0, 41)},
		{"big uint with appended scale", NewFromUintWithAppendPrec(3, 41), mustReferenceDecimal(t, "3."+strings.Repeat("0", 41))},
		{"zero big.Int", NewFromBigIntWithPrec(zero, 41), refNew(0, 41)},
		{"zero uint64", NewFromUint64(0, 7), refNew(0, 7)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertReferenceState(t, tc.name, tc.got, tc.want)
		})
	}
	if zero.Sign() != 0 {
		t.Fatal("constructor mutated its big.Int argument")
	}

	for _, literal := range []string{"no digits", "1234567890123456789012345678901234567890x"} {
		p := capturePanic(func() { MustFromString(literal) })
		if err, ok := p.(error); !ok || !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("MustFromString(%q) panic=%v, want ErrInvalidFormat", literal, p)
		}
	}
}

func TestDecimalMustNonNegative(t *testing.T) {
	for _, tc := range []struct {
		input Decimal
		want  refDecimal
	}{
		{Decimal{}, refDecimal{}},
		{NewWithPrec(0, 3), refNew(0, 3)},
		{NewWithPrec(12, 3), refNew(12, 3)},
		{mustDecimal(t, "1234567890123456789012345678901234567890.10"), mustReferenceDecimal(t, "1234567890123456789012345678901234567890.10")},
	} {
		assertReferenceState(t, "MustNonNegative result", tc.input.MustNonNegative(), refInit(tc.want))
		assertReferenceState(t, "MustNonNegative input", tc.input, tc.want)
	}
	d := NewWithPrec(-12, 3)
	p := capturePanic(func() { d.MustNonNegative() })
	if _, ok := p.(string); !ok {
		t.Fatalf("MustNonNegative panic=%v, want negative value panic", p)
	}
	assertReferenceState(t, "negative input", d, refNew(-12, 3))
}

func TestMostSignificantBit(t *testing.T) {
	for _, n := range []uint{0, 32, 64, 127, 128, 211} {
		power := new(big.Int).Lsh(big.NewInt(1), n)
		below := new(big.Int).Sub(power, big.NewInt(1))
		if got := MostSignificantBit(power); got != n {
			t.Fatalf("MSB of 2^%d = %d", n, got)
		}
		want := uint(0)
		if n > 0 {
			want = n - 1
		}
		if got := MostSignificantBit(below); got != want {
			t.Fatalf("MSB of 2^%d-1 = %d, want %d", n, got, want)
		}
		if power.BitLen() != int(n)+1 || power.Bit(int(n)) != 1 || new(big.Int).Sub(power, below).Cmp(big.NewInt(1)) != 0 {
			t.Fatal("MostSignificantBit mutated an input")
		}
	}
	negative := big.NewInt(-1)
	assertPanic(t, func() { MostSignificantBit(negative) })
	if negative.Cmp(big.NewInt(-1)) != 0 {
		t.Fatal("MostSignificantBit mutated its negative input")
	}
}

func TestDecimalMinMax(t *testing.T) {
	const large = "1234567890123456789012345678901234567890"
	for _, tc := range []struct {
		name, a, b string
		min, max   int
	}{
		{"ascending", "-2.30", large + ".0", 0, 1},
		{"descending", large + ".0", "-2.30", 1, 0},
		{"equal different scales", "1.20", "1.2000", 0, 0},
		{"equal big and SVO", "1." + strings.Repeat("0", 40), "1.0", 0, 0},
		{"nil first", "", "0", 0, 0},
		{"initialized first", "0", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := [2]Decimal{}
			refs := [2]refDecimal{}
			for i, literal := range []string{tc.a, tc.b} {
				if literal != "" {
					args[i], refs[i] = mustDecimal(t, literal), mustReferenceDecimal(t, literal)
				}
			}
			a, b := args[0], args[1]
			assertReferenceState(t, "Min function", Min(a, b), refs[tc.min])
			assertReferenceState(t, "Max function", Max(a, b), refs[tc.max])
			assertReferenceState(t, "Min method", a.Min(b), refs[tc.min])
			assertReferenceState(t, "Max method", a.Max(b), refs[tc.max])
			assertReferenceState(t, "left argument", a, refs[0])
			assertReferenceState(t, "right argument", b, refs[1])
		})
	}
}

func TestDecimalBetween(t *testing.T) {
	for _, tc := range []struct {
		name, value, lower, upper string
		want                      bool
	}{
		{"inside", "1.5", "1", "2", true},
		{"left endpoint", "-2.000", "-2.0", "-1", true},
		{"right endpoint", "-1.0", "-2", "-1.00", true},
		{"below", "-2.1", "-2", "-1", false},
		{"above", "2.1", "1", "2", false},
		{"inverted", "1.5", "2", "1", false},
		{"nil equals zero", "", "0", "0", true},
		{"nil outside", "", "1", "2", false},
		{"big inside", "2e40", "1e40", "3e40", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := [3]Decimal{}
			refs := [3]refDecimal{}
			for i, literal := range []string{tc.value, tc.lower, tc.upper} {
				if literal != "" {
					args[i], refs[i] = mustDecimal(t, literal), mustReferenceDecimal(t, literal)
				}
			}
			if got := Between(args[0], args[1], args[2]); got != tc.want {
				t.Fatalf("Between(%q,%q,%q) = %t, want %t", tc.value, tc.lower, tc.upper, got, tc.want)
			}
			for i, arg := range args {
				assertReferenceState(t, "Between argument", arg, refs[i])
			}
		})
	}
}

func TestApproxRootFastPathsAndErrors(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		degree      int64
		scale       int
	}{
		{"1.245", "1.24", 1, 2},
		{"-1.255", "-1.26", 1, 2},
		{"1.000", "1.00000", 73, 5},
	} {
		t.Run(tc.input, func(t *testing.T) {
			d := mustDecimal(t, tc.input)
			got, err := d.ApproxRootWithPrec(tc.degree, tc.scale)
			if err != nil {
				t.Fatal(err)
			}
			assertReferenceState(t, "ApproxRootWithPrec result", got, mustReferenceDecimal(t, tc.want))
			assertReferenceState(t, "root input", d, mustReferenceDecimal(t, tc.input))
		})
	}
	d := New(-2)
	got, err := d.ApproxRootWithPrec(3, maxParsedPrecision+1)
	if !errors.Is(err, ErrNoConvergence) {
		t.Fatalf("over-budget negative odd root: %v, want ErrNoConvergence", err)
	}
	assertReferenceState(t, "failed odd root", got, refDecimal{})
	assertReferenceState(t, "negative root input", d, refNew(-2, 0))
}

func TestShiftPrecisionOverflow(t *testing.T) {
	d := NewWithPrec(1, math.MaxInt32)
	p := capturePanic(func() { d.Shift(-1) })
	if err, ok := p.(error); !ok || !errors.Is(err, ErrOverflow) {
		t.Fatalf("Shift panic=%v, want ErrOverflow", p)
	}
	assertReferenceState(t, "Shift input", d, refNew(1, math.MaxInt32))
}
