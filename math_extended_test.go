package decimal

import (
	"errors"
	"testing"
)

func TestDecimalLog10(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"log10 of 1", "1", "0"},
		{"log10 of 10", "10", "1"},
		{"log10 of 100", "100", "2"},
		{"log10 of 1000", "1000", "3"},
		{"log10 of 0.1", "0.1", "-1"},
		{"log10 of 2", "2", "0.301029995663981195"},
		{"log10 of 50", "50", "1.698970004336018805"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDecimal(t, tc.input)
			got, err := d.Log10WithPrec(18)
			if err != nil {
				t.Fatalf("Log10() returned error: %v", err)
			}
			assertReferenceState(t, "Log10", got, mustReferenceDecimal(t, tc.want).Rescale(18, RoundUnnecessary))
			assertReferenceState(t, "Log10 input", d, mustReferenceDecimal(t, tc.input))
		})
	}

	t.Run("log10 of 0 returns error", func(t *testing.T) {
		_, err := mustDecimal(t, "0").Log10()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, ErrInvalidLog) {
			t.Fatalf("expected ErrInvalidLog, got %v", err)
		}
	})

	t.Run("log10 of negative returns error", func(t *testing.T) {
		_, err := mustDecimal(t, "-1").Log10()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, ErrInvalidLog) {
			t.Fatalf("expected ErrInvalidLog, got %v", err)
		}
	})

	t.Run("log10 default precision works for integer receiver", func(t *testing.T) {
		got, err := mustDecimal(t, "100").Log10()
		if err != nil {
			t.Fatalf("Log10() returned error: %v", err)
		}
		assertReferenceState(t, "Log10 default scale", got, mustReferenceDecimal(t, "2.00000000000000000000"))
	})
}

func TestDecimalLn(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"ln of 1", "1", "0"},
		{"ln of 2", "2", "0.693147180559945309"},
		{"ln of 10", "10", "2.302585092994045684"},
		{"ln of 0.5", "0.5", "-0.693147180559945309"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDecimal(t, tc.input)
			got, err := d.LnWithPrec(18)
			if err != nil {
				t.Fatalf("Ln() returned error: %v", err)
			}
			assertReferenceState(t, "Ln", got, mustReferenceDecimal(t, tc.want).Rescale(18, RoundUnnecessary))
			assertReferenceState(t, "Ln input", d, mustReferenceDecimal(t, tc.input))
		})
	}

	t.Run("ln of e is approximately 1", func(t *testing.T) {
		e := mustDecimal(t, "2.718281828459045235360287471352662")
		got, err := e.LnWithPrec(20)
		if err != nil {
			t.Fatalf("Ln(e) returned error: %v", err)
		}
		assertReferenceState(t, "Ln of finite e", got, mustReferenceDecimal(t, "1.00000000000000000000"))
		assertReferenceState(t, "Ln input", e, mustReferenceDecimal(t, "2.718281828459045235360287471352662"))
	})

	t.Run("ln of 0 returns error", func(t *testing.T) {
		_, err := mustDecimal(t, "0").Ln()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, ErrInvalidLog) {
			t.Fatalf("expected ErrInvalidLog, got %v", err)
		}
	})

	t.Run("ln of negative returns error", func(t *testing.T) {
		_, err := mustDecimal(t, "-3.14").Ln()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, ErrInvalidLog) {
			t.Fatalf("expected ErrInvalidLog, got %v", err)
		}
	})
}

func TestDecimalExp(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"exp of 0", "0", "1"},
		{"exp of 1", "1", "2.718281828459045235"},
		{"exp of 2", "2", "7.389056098930650227"},
		{"exp of -1", "-1", "0.367879441171442322"},
		{"exp of 0.5", "0.5", "1.648721270700128147"},
		{"exp of -2", "-2", "0.135335283236612692"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDecimal(t, tc.input)
			got, err := d.ExpWithPrec(18)
			if err != nil {
				t.Fatalf("Exp() returned error: %v", err)
			}
			input := mustReferenceDecimal(t, tc.input)
			want := mustReferenceDecimal(t, tc.want).Rescale(18, RoundUnnecessary)
			certified := independentlyRoundedTranscendental(t, "exp", input.rational(), 18)
			if certified.Cmp(want.i) != 0 {
				t.Fatalf("expected coefficient %s, independent rounding gives %s", want.i, certified)
			}
			assertReferenceState(t, "Exp", got, want)
			assertReferenceState(t, "Exp input", d, input)
		})
	}

	t.Run("exp default precision gives 1 for zero", func(t *testing.T) {
		got, err := New(0).Exp()
		if err != nil {
			t.Fatalf("Exp() returned error: %v", err)
		}
		assertReferenceState(t, "Exp default scale", got, mustReferenceDecimal(t, "1.00000000000000000000"))
	})
}

func TestExpLnRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"round trip for 5", "5"},
		{"round trip for 0.5", "0.5"},
		{"round trip for 12.3456", "12.3456"},
		{"round trip for e", "2.71828182845904523536"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDecimal(t, tc.input)

			// exp(ln(x)) == x
			lnVal, err := d.LnWithPrec(25)
			if err != nil {
				t.Fatalf("Ln() returned error: %v", err)
			}
			expOfLn, err := lnVal.ExpWithPrec(18)
			if err != nil {
				t.Fatalf("Exp() returned error: %v", err)
			}
			// The 25-place intermediate rounding cannot move any of
			// these inputs near an 18-place midpoint.
			want, _ := roundedRationalReference(mustReferenceDecimal(t, tc.input).rational(), 18, RoundHalfEven)
			assertReferenceState(t, "Exp(Ln(x))", expOfLn, refFromBigInt(want, 18))
			assertReferenceState(t, "round-trip input", d, mustReferenceDecimal(t, tc.input))
		})
	}

	t.Run("ln of exp of 2 is 2", func(t *testing.T) {
		two := New(2)
		expVal, err := two.ExpWithPrec(25)
		if err != nil {
			t.Fatalf("Exp() returned error: %v", err)
		}
		lnOfExp, err := expVal.LnWithPrec(18)
		if err != nil {
			t.Fatalf("Ln() returned error: %v", err)
		}
		assertReferenceState(t, "Ln(Exp(2))", lnOfExp, mustReferenceDecimal(t, "2.000000000000000000"))
		assertReferenceState(t, "round-trip input", two, refNew(2, 0))
	})
}

func TestLog10WithPrec_TinyPositive(t *testing.T) {
	d := MustFromString("1e-50")
	got, err := d.Log10WithPrec(18)
	if err != nil {
		t.Fatalf("Log10WithPrec(1e-50): unexpected error %v", err)
	}
	assertReferenceState(t, "Log10(1e-50)", got, mustReferenceDecimal(t, "-50.000000000000000000"))
	assertReferenceState(t, "Log10 input", d, refNew(1, 50))
}

func TestLnWithPrec_TinyPositive(t *testing.T) {
	d := MustFromString("1e-50")
	got, err := d.LnWithPrec(18)
	if err != nil {
		t.Fatalf("LnWithPrec(1e-50): unexpected error %v", err)
	}
	// -50 * ln(10), rounded at scale 18.
	assertReferenceState(t, "Ln(1e-50)", got, mustReferenceDecimal(t, "-115.129254649702284201"))
	assertReferenceState(t, "Ln input", d, refNew(1, 50))
}

func TestLog10_NonPositive_StillErrors(t *testing.T) {
	_, err := Zero.Log10()
	if !errors.Is(err, ErrInvalidLog) {
		t.Fatalf("Log10(0): expected ErrInvalidLog, got %v", err)
	}
	_, err = MustFromString("-1").Log10()
	if !errors.Is(err, ErrInvalidLog) {
		t.Fatalf("Log10(-1): expected ErrInvalidLog, got %v", err)
	}
}

// Exercise the finite ln(2) literal at a scale below its last stored digit.
func TestMathConstantsSanity(t *testing.T) {
	const scale = 60
	t.Run("finite ln(2) literal", func(t *testing.T) {
		ln2 := MustFromString(ln2Literal)
		ref := mustReferenceDecimal(t, ln2Literal)
		got, err := ln2.ExpWithPrec(scale)
		if err != nil {
			t.Fatal(err)
		}
		assertReferenceState(t, "Exp(ln2Literal)", got, refNew(2, 0).Rescale(scale, RoundUnnecessary))
		assertReferenceState(t, "ln2Literal input", ln2, ref)

		got, err = New(2).LnWithPrec(scale)
		if err != nil {
			t.Fatal(err)
		}
		assertReferenceState(t, "Ln(2)", got, ref.Rescale(scale, RoundHalfEven))
	})

	t.Run("compositions with guard digits", func(t *testing.T) {
		// At these inputs, the ten extra working digits leave the exact
		// composition well inside the final 60-place rounding cell.
		const workScale = 70
		ln10, err := New(10).LnWithPrec(workScale)
		if err != nil {
			t.Fatal(err)
		}
		ln2, err := New(2).LnWithPrec(workScale)
		if err != nil {
			t.Fatal(err)
		}
		// Independent log2(10) rounded to 60 places.
		want := mustReferenceDecimal(t, "3.321928094887362347870319429489390175864831393024580612054756")
		assertReferenceState(t, "Ln(10)/Ln(2)", ln10.QuoWithPrec(ln2, scale, RoundHalfEven), want)

		exp, err := ln10.ExpWithPrec(scale)
		if err != nil {
			t.Fatal(err)
		}
		assertReferenceState(t, "Exp(Ln(10))", exp, refNew(10, 0).Rescale(scale, RoundUnnecessary))
	})
}
