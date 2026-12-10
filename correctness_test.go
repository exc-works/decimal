package decimal

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"os"
	"strings"
	"testing"

	yaml "github.com/goccy/go-yaml"
)

func TestYAMLScalarSyntax(t *testing.T) {
	data, err := os.ReadFile("testdata/yaml_scalars.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Input, Want string
		Error       bool
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Input, func(t *testing.T) {
			var value Decimal
			var nullable NullDecimal
			err := yaml.Unmarshal([]byte(tc.Input), &value)
			nullErr := yaml.Unmarshal([]byte(tc.Input), &nullable)
			if tc.Error {
				if err == nil || nullErr == nil {
					t.Fatalf("expected errors, got Decimal=%s (%v), NullDecimal=%s (%v)", value, err, nullable, nullErr)
				}
				return
			}
			if err != nil || nullErr != nil {
				t.Fatalf("Decimal error %v, NullDecimal error %v", err, nullErr)
			}
			want := MustFromString(tc.Want)
			if !value.Equal(want) || !nullable.Valid || !nullable.Decimal.Equal(want) {
				t.Fatalf("got %s and %s, want %s", value, nullable, want)
			}
		})
	}
}

func TestGoccyYAMLTaggedStrings(t *testing.T) {
	previous := MustFromString("9.00")
	for _, tc := range []struct{ input, want string }{
		{"!!str null", ""},
		{"!!str ~", ""},
		{"!!float '012'", "12"},
		{"!!float \"-012\"", "-12"},
		{"!!float 012", "10"},
		{"!!float '9007199254740993.00'", "9007199254740993.00"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			d := previous
			n := NewNullDecimal(previous)
			decimalErr := yaml.Unmarshal([]byte(tc.input), &d)
			nullErr := yaml.Unmarshal([]byte(tc.input), &n)
			want := tc.want
			if want == "" {
				for _, err := range []error{decimalErr, nullErr} {
					if !errors.Is(err, ErrUnmarshal) || !errors.Is(err, ErrInvalidFormat) {
						t.Fatalf("got %v, want ErrUnmarshal and ErrInvalidFormat", err)
					}
				}
				want = previous.StringWithTrailingZeros()
			} else if decimalErr != nil || nullErr != nil {
				t.Fatalf("Decimal error %v, NullDecimal error %v", decimalErr, nullErr)
			}
			if d.StringWithTrailingZeros() != want || !n.Valid || n.Decimal.StringWithTrailingZeros() != want {
				t.Fatalf("got Decimal %s, NullDecimal %s (valid=%t), want %s", d, n, n.Valid, want)
			}
		})
	}
}

func TestPowerNegativeWithoutIntermediateRounding(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		power       int64
	}{
		{"0.1", "100", -2}, {"0.2", "25", -2}, {"0.3", "11.1", -2},
		{"-0.3", "-37.0", -3}, {"1.5", "0.4", -2},
		{"1.00", "1", math.MinInt64}, {"-1.0", "1", math.MinInt64},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got := MustFromString(tc.input).Power(tc.power)
			if !got.Equal(MustFromString(tc.want)) {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestRootExactHalfEvenBoundaries(t *testing.T) {
	for root := int64(2); root <= 9; root++ {
		for prec := 0; prec <= 3; prec++ {
			for k := int64(0); k < 20; k++ {
				midpoint := NewWithPrec(2*k+1, prec).QuoWithPrec(New(2), prec+1, RoundUnnecessary)
				x := One
				for i := int64(0); i < root; i++ {
					x = x.MulExact(midpoint)
				}
				want := NewWithPrec(k+k%2, prec)
				for _, sign := range []int64{1, -1} {
					if sign < 0 && root%2 == 0 {
						continue
					}
					input := x.MulExact(New(sign))
					got, err := input.ApproxRootWithPrec(root, prec)
					if err != nil || !got.Equal(want.MulExact(New(sign))) {
						t.Fatalf("root(%s, %d), prec %d: got %s, err %v, want %s", input, root, prec, got, err, want.MulExact(New(sign)))
					}
				}
			}
		}
	}
}

func TestYAMLScalarPrecision(t *testing.T) {
	for _, input := range []string{"1.23456789012345678901234567890", "9007199254740993.0", "1e1000", "123456789012345678901234567890", "!!float 1.23456789012345678901234567890", "1.23456789012345678901234567890 # comment"} {
		t.Run(input, func(t *testing.T) {
			var value Decimal
			if err := yaml.Unmarshal([]byte(input), &value); err != nil {
				t.Fatal(err)
			}
			var nullable NullDecimal
			if err := yaml.Unmarshal([]byte(input), &nullable); err != nil {
				t.Fatal(err)
			}
			want := input
			want = strings.TrimPrefix(want, "!!float ")
			want, _, _ = strings.Cut(want, " #")
			if !value.Equal(MustFromString(want)) || !nullable.Valid || !nullable.Decimal.Equal(value) {
				t.Fatalf("input %q: Decimal=%s NullDecimal=%s", input, value, nullable)
			}
		})
	}
}

func TestBinaryPrecisionBounds(t *testing.T) {
	if _, err := NewWithPrec(0, int(^uint(0)>>1)).MarshalBinary(); err != nil {
		t.Fatal(err)
	}
	for _, prec := range []int{maxParsedPrecision + 1, math.MaxInt32} {
		if _, err := NewWithPrec(1, prec).MarshalBinary(); !errors.Is(err, ErrInvalidPrecision) {
			t.Fatalf("precision %d: got %v, want ErrInvalidPrecision", prec, err)
		}
	}
	if big.NewInt(int64(^uint(0)>>1)).BitLen() > 32 {
		prec := uint64(1) << 32
		if _, err := NewWithPrec(1, int(prec)).MarshalBinary(); !errors.Is(err, ErrInvalidPrecision) {
			t.Fatalf("overflowing precision: %v", err)
		}
	}
	input := NewWithPrec(1, maxParsedPrecision)
	data, err := input.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var output Decimal
	if err := output.UnmarshalBinary(data); err != nil {
		t.Fatal(err)
	}
	if output.Precision() != input.Precision() || output.BigInt().Cmp(input.BigInt()) != 0 {
		t.Fatal("binary round trip changed the value")
	}
}

// Exercise real decoder interfaces rather than assuming an *any callback target.
func yamlTestDecoder(value any, decodeErr error) func(any) error {
	data, err := yaml.Marshal(value)
	return func(target any) error {
		if decodeErr != nil {
			return decodeErr
		}
		if err != nil {
			return err
		}
		return yaml.Unmarshal(data, target)
	}
}

func TestYAMLScalarTokenPaths(t *testing.T) {
	const anchored = "&amount 1234567890123456789012345678901234567890.1200"
	const literal = "1234567890123456789012345678901234567890.1200"
	for _, tc := range []struct {
		name, source      string
		resolved          any
		wantInvalidFormat bool
	}{
		{"anchor", anchored, float64(0), false},
		{"syntax error", "[unterminated", float64(0), false},
		{"multiple documents", "1\n---\n2\n", uint64(1), true},
		{"invalid integer token", "12x", int64(12), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Supply the two parts of the decoder callback independently.
			// Some framework dispatch paths reject bad syntax earlier or
			// strip anchors before handing the raw scalar to the package.
			decode := func(target any) error {
				switch target := target.(type) {
				case *any:
					*target = tc.resolved
					return nil
				case *yamlDecimalScalar:
					return target.UnmarshalYAML([]byte(tc.source))
				default:
					t.Fatalf("unexpected YAML callback target %T", target)
					return nil
				}
			}
			start := "-9876543210987654321098765432109876543210.50"
			d := MustFromString(start)
			n := NullDecimal{Decimal: d, Valid: false}
			err, nullErr := d.UnmarshalYAML(decode), n.UnmarshalYAML(decode)
			want := mustReferenceDecimal(t, start)
			if tc.name == "anchor" {
				want = mustReferenceDecimal(t, literal)
				if err != nil || nullErr != nil || !n.Valid {
					t.Fatalf("anchored scalar: Decimal=%v, NullDecimal=%v, valid=%v", err, nullErr, n.Valid)
				}
			} else {
				for _, decodeErr := range []error{err, nullErr} {
					if !errors.Is(decodeErr, ErrUnmarshal) || (tc.wantInvalidFormat && !errors.Is(decodeErr, ErrInvalidFormat)) {
						t.Fatalf("YAML decoder lost error identity: %v", decodeErr)
					}
				}
				if n.Valid {
					t.Fatal("failed decode changed Valid")
				}
			}
			assertReferenceState(t, "YAML receiver", d, want)
			assertReferenceState(t, "nullable YAML receiver", n.Decimal, want)
		})
	}
}
