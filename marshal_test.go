package decimal

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

type marshalTest struct {
	Value Decimal
}

// TestDecimalAppendText covers formatting, prefix preservation, buffer reuse,
// and compatibility with encoding.TextAppender.
func TestDecimalAppendText(t *testing.T) {
	cases := []struct {
		name             string
		input            Decimal
		wantStripped     string // == String() output
		wantWithTrailing string // == StringWithTrailingZeros() output
	}{
		{name: "zero-explicit-prec", input: NewWithPrec(0, 3), wantStripped: "0", wantWithTrailing: "0.000"},
		{name: "zero-prec0", input: NewWithPrec(0, 0), wantStripped: "0", wantWithTrailing: "0"},
		{name: "int", input: MustFromString("123456789"), wantStripped: "123456789", wantWithTrailing: "123456789"},
		{name: "same-prec", input: MustFromString("12345.6789"), wantStripped: "12345.6789", wantWithTrailing: "12345.6789"},
		{name: "leading-zero-fraction", input: MustFromString("0.00000000123456789"), wantStripped: "0.00000000123456789", wantWithTrailing: "0.00000000123456789"},
		{name: "negative", input: MustFromString("-123456789.123456789"), wantStripped: "-123456789.123456789", wantWithTrailing: "-123456789.123456789"},
		{name: "trailing-zeros", input: MustFromString("123.450000000000"), wantStripped: "123.45", wantWithTrailing: "123.450000000000"},
		{name: "small-negative-fraction", input: MustFromString("-0.001"), wantStripped: "-0.001", wantWithTrailing: "-0.001"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStrippedBytes, err := tc.input.AppendText(nil)
			if err != nil {
				t.Fatalf("AppendText returned error: %v", err)
			}
			gotStripped := string(gotStrippedBytes)
			if gotStripped != tc.wantStripped {
				t.Errorf("AppendText: got %q, want %q", gotStripped, tc.wantStripped)
			}

			gotWithTrailingBytes, err := tc.input.AppendTextWithTrailingZeros(nil)
			if err != nil {
				t.Fatalf("AppendTextWithTrailingZeros returned error: %v", err)
			}
			gotWithTrailing := string(gotWithTrailingBytes)
			if gotWithTrailing != tc.wantWithTrailing {
				t.Errorf("AppendTextWithTrailingZeros: got %q, want %q", gotWithTrailing, tc.wantWithTrailing)
			}

			// Parity with String / StringWithTrailingZeros.
			if got, want := gotStripped, tc.input.String(); got != want {
				t.Errorf("AppendText != String: %q vs %q", got, want)
			}
			if got, want := gotWithTrailing, tc.input.StringWithTrailingZeros(); got != want {
				t.Errorf("AppendTextWithTrailingZeros != StringWithTrailingZeros: %q vs %q", got, want)
			}

			// Parity with MarshalText (which is now implemented via AppendText).
			gotMT, err := tc.input.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText returned error: %v", err)
			}
			if string(gotMT) != gotStripped {
				t.Errorf("MarshalText != AppendText: %q vs %q", string(gotMT), gotStripped)
			}
		})
	}

	// Prefix preservation: AppendText must extend b, not replace it.
	t.Run("prefix-preservation", func(t *testing.T) {
		d := MustFromString("42.5")
		out, err := d.AppendText([]byte("price="))
		if err != nil {
			t.Fatalf("AppendText returned error: %v", err)
		}
		if got := string(out); got != "price=42.5" {
			t.Fatalf("prefix lost: got %q", got)
		}
	})

	// Both loops reuse the destination between calls. AllocsPerRun warms up
	// the initially nil buffer before measurement.
	t.Run("cap-reuse-no-extra-alloc", func(t *testing.T) {
		d := MustFromString("12345.6789")
		bufNil := []byte(nil)
		bufBig := make([]byte, 0, 64)
		nilAllocs := testing.AllocsPerRun(100, func() {
			bufNil, _ = d.AppendTextWithTrailingZeros(bufNil[:0])
		})
		bigAllocs := testing.AllocsPerRun(100, func() {
			bufBig, _ = d.AppendTextWithTrailingZeros(bufBig[:0])
		})
		if bigAllocs > nilAllocs {
			t.Errorf("pre-sized b allocates more (%v) than nil b (%v)", bigAllocs, nilAllocs)
		}
		// Sanity: large enough cap should not force a grow, so allocs must
		// be deterministic and small (≤ 1 from big.nat.itoa internal).
		if bigAllocs > 1 {
			t.Errorf("AppendTextWithTrailingZeros on cap=64 b: %v allocs/op, want ≤ 1 (stdlib big.nat.itoa internal)", bigAllocs)
		}
	})

	// encoding.TextAppender interface satisfaction (Go 1.24+).
	t.Run("encoding-text-appender-interface", func(t *testing.T) {
		var _ interface {
			AppendText(b []byte) ([]byte, error)
		} = Decimal{}
	})
}

func TestDecimalTextBoundaries(t *testing.T) {
	// Cross the two- and four-digit groups, the stack buffer limit, the
	// zero padding block and both coefficient representation boundaries.
	for _, raw := range []string{
		"0", "1", "-9", "10", "-99", "100", "999", "-1000", "9999", "10000",
		"-100010000", "18446744073709551615", "-18446744073709551616",
		"340282366920938463463374607431768211455",
		"-340282366920938463463374607431768211456",
		"-1230045" + strings.Repeat("0", 100),
	} {
		coefficient, ok := new(big.Int).SetString(raw, 10)
		if !ok {
			t.Fatal(raw)
		}
		for _, scale := range []int{0, 1, 2, 3, 4, 5, 8, 18, 19, 20, 39, 44, 45, 46, 64, 65, 129} {
			d := NewFromBigIntWithPrec(coefficient, scale)
			ref := refFromBigInt(coefficient, scale)
			short, fixed := ref.String(), ref.StringWithTrailingZeros()
			if d.String() != short || d.StringWithTrailingZeros() != fixed {
				t.Fatalf("coefficient %s scale %d: got %q and %q, want %q and %q",
					raw, scale, d.String(), d.StringWithTrailingZeros(), short, fixed)
			}
			for _, tc := range []struct {
				appendText func([]byte) ([]byte, error)
				want       string
			}{{d.AppendText, short}, {d.AppendTextWithTrailingZeros, fixed}} {
				const prefix = "amount="
				buf := make([]byte, len(prefix), len(prefix)+len(tc.want))
				copy(buf, prefix)
				out, err := tc.appendText(buf)
				if err != nil || string(out) != prefix+tc.want || &out[0] != &buf[0] {
					t.Fatalf("coefficient %s scale %d: append returned %q, %v or replaced the buffer", raw, scale, out, err)
				}
			}
			got, err := d.MarshalJSON()
			if err != nil || string(got) != strconv.Quote(short) {
				t.Fatalf("coefficient %s scale %d: JSON = %s, %v", raw, scale, got, err)
			}
		}
	}
}

func TestStringFormatting(t *testing.T) {
	got := Decimal{}
	if got.String() != "0" {
		t.Fatalf("zero value String() = %s, want 0", got.String())
	}

	got = New(0)
	if got.String() != "0" {
		t.Fatalf("New(0).String() = %s, want 0", got.String())
	}

	got = NewFromBigIntWithPrec(big.NewInt(1000), 18)
	if got.String() != "0.000000000000001" {
		t.Fatalf("String() = %s, want 0.000000000000001", got.String())
	}

	got = MustFromString("1.234000000")
	if got.String() != "1.234" {
		t.Fatalf("String() = %s, want 1.234", got.String())
	}

	got = NewFromBigIntWithPrec(big.NewInt(-1000), 18)
	if got.String() != "-0.000000000000001" {
		t.Fatalf("String() = %s, want -0.000000000000001", got.String())
	}

	got = MustFromString("-1.234000000")
	if got.String() != "-1.234" {
		t.Fatalf("String() = %s, want -1.234", got.String())
	}
}

func TestStringWithTrailingZeros(t *testing.T) {
	got := Decimal{}
	if got.StringWithTrailingZeros() != "0" {
		t.Fatalf("zero value StringWithTrailingZeros() = %s, want 0", got.StringWithTrailingZeros())
	}

	got = NewWithPrec(0, 18)
	if got.StringWithTrailingZeros() != "0.000000000000000000" {
		t.Fatalf("StringWithTrailingZeros() = %s, want 0.000000000000000000", got.StringWithTrailingZeros())
	}

	got = MustFromString("1.234000000")
	if got.StringWithTrailingZeros() != "1.234000000" {
		t.Fatalf("StringWithTrailingZeros() = %s, want 1.234000000", got.StringWithTrailingZeros())
	}

	got = MustFromString("-1.234000000")
	if got.StringWithTrailingZeros() != "-1.234000000" {
		t.Fatalf("StringWithTrailingZeros() = %s, want -1.234000000", got.StringWithTrailingZeros())
	}
}

func TestMarshalBinary(t *testing.T) {
	var zero Decimal
	bz, err := zero.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary() returned error: %v", err)
	}
	if bz != nil {
		t.Fatalf("MarshalBinary() = %v, want nil", bz)
	}

	var decoded Decimal
	if err := decoded.UnmarshalBinary(nil); err != nil {
		t.Fatalf("UnmarshalBinary(nil) returned error: %v", err)
	}
	if !decoded.IsZero() {
		t.Fatalf("UnmarshalBinary(nil) produced %s, want zero", decoded.String())
	}

	original := MustFromString("1.234000000")
	bz, err = original.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary() returned error: %v", err)
	}

	var roundTripped Decimal
	if err := roundTripped.UnmarshalBinary(bz); err != nil {
		t.Fatalf("UnmarshalBinary() returned error: %v", err)
	}
	if roundTripped.String() != "1.234" {
		t.Fatalf("round-trip String() = %s, want 1.234", roundTripped.String())
	}
	if roundTripped.Precision() != 3 {
		t.Fatalf("round-trip Precision() = %d, want 3", roundTripped.Precision())
	}
}

func TestJSON(t *testing.T) {
	t.Run("zero value", func(t *testing.T) {
		val := marshalTest{}
		bz, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("json.Marshal returned error: %v", err)
		}
		if string(bz) != `{"Value":null}` {
			t.Fatalf("json.Marshal = %s, want {\"Value\":null}", string(bz))
		}

		var decoded marshalTest
		if err := json.Unmarshal(bz, &decoded); err != nil {
			t.Fatalf("json.Unmarshal returned error: %v", err)
		}
		if !decoded.Value.IsZero() {
			t.Fatalf("json.Unmarshal result = %s, want zero", decoded.Value.String())
		}
	})

	t.Run("non-zero value", func(t *testing.T) {
		val := marshalTest{Value: NewWithPrec(10001, 4)}
		bz, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("json.Marshal returned error: %v", err)
		}
		if string(bz) != `{"Value":"1.0001"}` {
			t.Fatalf("json.Marshal = %s, want {\"Value\":\"1.0001\"}", string(bz))
		}

		var decoded marshalTest
		if err := json.Unmarshal(bz, &decoded); err != nil {
			t.Fatalf("json.Unmarshal returned error: %v", err)
		}
		if !decoded.Value.Equal(val.Value) {
			t.Fatalf("json.Unmarshal result = %s, want %s", decoded.Value.String(), val.Value.String())
		}
	})
}

func TestDecimalUnmarshalJSON(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "null", input: "null", want: "0"},
		{name: "quoted number", input: `"0.123456789"`, want: "0.123456789"},
		{name: "raw number", input: `0.123456789`, want: "0.123456789"},
		{name: "negative quoted number", input: `"-0.123456789"`, want: "-0.123456789"},
		{name: "negative raw number", input: `-0.123456789`, want: "-0.123456789"},
		{name: "large raw integer", input: `999999999999999999999999999999999999999999`, want: "999999999999999999999999999999999999999999"},
		{name: "large quoted integer", input: `"999999999999999999999999999999999999999999"`, want: "999999999999999999999999999999999999999999"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got Decimal
			if err := json.Unmarshal([]byte(tc.input), &got); err != nil {
				t.Fatalf("json.Unmarshal(%s) returned error: %v", tc.input, err)
			}
			if got.String() != tc.want {
				t.Fatalf("json.Unmarshal(%s) = %s, want %s", tc.input, got.String(), tc.want)
			}
		})
	}
}

func TestValueAndMarshalYAML(t *testing.T) {
	t.Run("zero value", func(t *testing.T) {
		var d Decimal
		v, err := d.Value()
		if err != nil {
			t.Fatalf("Value() returned error: %v", err)
		}
		if v != "0" {
			t.Fatalf("Value() = %v, want 0", v)
		}
	})

	t.Run("non-zero value", func(t *testing.T) {
		d := MustFromString("7.5000")
		v, err := d.Value()
		if err != nil {
			t.Fatalf("Value() returned error: %v", err)
		}
		if v != "7.5" {
			t.Fatalf("Value() = %v, want 7.5", v)
		}
	})

	t.Run("marshal yaml", func(t *testing.T) {
		d := MustFromString("1.2300")
		v, err := d.MarshalYAML()
		if err != nil {
			t.Fatalf("MarshalYAML() returned error: %v", err)
		}
		if v != "1.23" {
			t.Fatalf("MarshalYAML() = %v, want 1.23", v)
		}
	})
}

func TestDecimalUnmarshalYAML(t *testing.T) {
	decode := yamlTestDecoder

	t.Run("string", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalYAML(decode("1.2300", nil)); err != nil {
			t.Fatalf("UnmarshalYAML(string) returned error: %v", err)
		}
		if d.StringWithTrailingZeros() != "1.2300" {
			t.Fatalf("UnmarshalYAML(string) = %s, want 1.2300", d.StringWithTrailingZeros())
		}
	})

	t.Run("float64", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalYAML(decode(float64(1.25), nil)); err != nil {
			t.Fatalf("UnmarshalYAML(float64) returned error: %v", err)
		}
		if d.String() != "1.25" {
			t.Fatalf("UnmarshalYAML(float64) = %s, want 1.25", d.String())
		}
	})

	t.Run("int64", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalYAML(decode(int64(42), nil)); err != nil {
			t.Fatalf("UnmarshalYAML(int64) returned error: %v", err)
		}
		if d.String() != "42" {
			t.Fatalf("UnmarshalYAML(int64) = %s, want 42", d.String())
		}
	})

	t.Run("null no-op", func(t *testing.T) {
		d := MustFromString("9.99")
		if err := d.UnmarshalYAML(decode(nil, nil)); err != nil {
			t.Fatalf("UnmarshalYAML(nil) returned error: %v", err)
		}
		if d.String() != "9.99" {
			t.Fatalf("UnmarshalYAML(nil) = %s, want 9.99", d.String())
		}
	})

	t.Run("invalid string", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalYAML(decode("bad", nil)); err == nil {
			t.Fatal("UnmarshalYAML(invalid string) expected error, got nil")
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalYAML(decode(true, nil)); err == nil {
			t.Fatal("UnmarshalYAML(unsupported type) expected error, got nil")
		}
	})
}

func TestMarshalTextAndUnmarshalText(t *testing.T) {
	t.Run("marshal text", func(t *testing.T) {
		bz, err := MustFromString("1.2300").MarshalText()
		if err != nil {
			t.Fatalf("MarshalText() returned error: %v", err)
		}
		if string(bz) != "1.23" {
			t.Fatalf("MarshalText() = %s, want 1.23", string(bz))
		}
	})

	t.Run("marshal text zero value", func(t *testing.T) {
		var d Decimal
		bz, err := d.MarshalText()
		if err != nil {
			t.Fatalf("MarshalText() returned error: %v", err)
		}
		if string(bz) != "0" {
			t.Fatalf("MarshalText() = %s, want 0", string(bz))
		}
	})

	t.Run("unmarshal text", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalText([]byte("1.2300")); err != nil {
			t.Fatalf("UnmarshalText() returned error: %v", err)
		}
		if d.StringWithTrailingZeros() != "1.2300" {
			t.Fatalf("UnmarshalText() = %s, want 1.2300", d.StringWithTrailingZeros())
		}
	})

	t.Run("unmarshal text invalid", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalText([]byte("")); err == nil {
			t.Fatal("UnmarshalText() expected error, got nil")
		}
	})

	t.Run("unmarshal param", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalParam("1.2300"); err != nil {
			t.Fatalf("UnmarshalParam() returned error: %v", err)
		}
		if d.StringWithTrailingZeros() != "1.2300" {
			t.Fatalf("UnmarshalParam() = %s, want 1.2300", d.StringWithTrailingZeros())
		}
	})

	t.Run("unmarshal param invalid", func(t *testing.T) {
		var d Decimal
		if err := d.UnmarshalParam(""); err == nil {
			t.Fatal("UnmarshalParam() expected error, got nil")
		}
	})
}

func TestScan(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		d := MustFromString("1")
		if err := d.Scan(nil); err != nil {
			t.Fatalf("Scan(nil) returned error: %v", err)
		}
		if !d.IsNil() {
			t.Fatal("Scan(nil) should produce nil decimal")
		}
	})

	t.Run("float64", func(t *testing.T) {
		var d Decimal
		if err := d.Scan(float64(1.25)); err != nil {
			t.Fatalf("Scan(float64) returned error: %v", err)
		}
		if d.String() != "1.25" {
			t.Fatalf("Scan(float64) = %s, want 1.25", d.String())
		}
	})

	t.Run("float32", func(t *testing.T) {
		var d Decimal
		if err := d.Scan(float32(1.25)); err != nil {
			t.Fatalf("Scan(float32) returned error: %v", err)
		}
		if d.String() != "1.25" {
			t.Fatalf("Scan(float32) = %s, want 1.25", d.String())
		}
	})

	t.Run("int64", func(t *testing.T) {
		var d Decimal
		if err := d.Scan(int64(42)); err != nil {
			t.Fatalf("Scan(int64) returned error: %v", err)
		}
		if d.String() != "42" {
			t.Fatalf("Scan(int64) = %s, want 42", d.String())
		}
	})

	t.Run("quoted bytes", func(t *testing.T) {
		var d Decimal
		if err := d.Scan([]byte(`"3.1400"`)); err != nil {
			t.Fatalf("Scan([]byte quoted) returned error: %v", err)
		}
		if d.StringWithTrailingZeros() != "3.1400" {
			t.Fatalf("Scan([]byte quoted) = %s, want 3.1400", d.StringWithTrailingZeros())
		}
	})

	t.Run("raw string", func(t *testing.T) {
		var d Decimal
		if err := d.Scan("0.125"); err != nil {
			t.Fatalf("Scan(string) returned error: %v", err)
		}
		if d.String() != "0.125" {
			t.Fatalf("Scan(string) = %s, want 0.125", d.String())
		}
	})
}

func TestScan_NonFiniteFloat(t *testing.T) {
	cases := []struct {
		name  string
		value any
	}{
		{"float64 NaN", math.NaN()},
		{"float64 +Inf", math.Inf(1)},
		{"float64 -Inf", math.Inf(-1)},
		{"float32 NaN", float32(math.NaN())},
		{"float32 +Inf", float32(math.Inf(1))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var d Decimal
			err := d.Scan(tc.value)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !errors.Is(err, ErrUnmarshal) {
				t.Fatalf("expected ErrUnmarshal wrap, got %v", err)
			}
		})
	}
}

func TestUnmarshalYAML_NonFiniteFloat(t *testing.T) {
	cases := []struct {
		name  string
		value any
	}{
		{"float64 NaN", math.NaN()},
		{"float64 +Inf", math.Inf(1)},
		{"float32 -Inf", float32(math.Inf(-1))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var d Decimal
			err := d.UnmarshalYAML(yamlTestDecoder(tc.value, nil))
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !errors.Is(err, ErrUnmarshal) {
				t.Fatalf("expected ErrUnmarshal wrap, got %v", err)
			}
		})
	}
}
