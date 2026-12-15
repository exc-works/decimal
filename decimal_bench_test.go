package decimal

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
)

var (
	benchDecimalResult Decimal
	benchStringResult  string
	benchBytesResult   []byte
)

func BenchmarkDecimal_Add(b *testing.B) {
	tests := []struct {
		left  Decimal
		right Decimal
		name  string
	}{
		{name: "int/int", left: MustFromString("123456789"), right: MustFromString("37")},
		{name: "same-prec", left: MustFromString("12345.6789"), right: MustFromString("0.3701")},
		{name: "mixed-prec", left: MustFromString("1.23456789"), right: MustFromString("123")},
		{name: "high-prec", left: MustFromString("123456789.123456789123456789"), right: MustFromString("0.00000000123456789")},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchDecimalResult = tt.left.Add(tt.right)
			}
		})
	}
}

func BenchmarkDecimal_Sub(b *testing.B) {
	tests := []struct {
		left  Decimal
		right Decimal
		name  string
	}{
		{name: "int/int", left: MustFromString("123456789"), right: MustFromString("37")},
		{name: "same-prec", left: MustFromString("12345.6789"), right: MustFromString("0.3701")},
		{name: "mixed-prec", left: MustFromString("1.23456789"), right: MustFromString("123")},
		{name: "high-prec", left: MustFromString("123456789.123456789123456789"), right: MustFromString("0.00000000123456789")},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchDecimalResult = tt.left.Sub(tt.right)
			}
		})
	}
}

func BenchmarkDecimal_Mul(b *testing.B) {
	tests := []struct {
		left  Decimal
		right Decimal
		name  string
	}{
		{name: "int/int", left: MustFromString("123456789"), right: MustFromString("37")},
		{name: "same-prec", left: MustFromString("12345.6789"), right: MustFromString("0.3701")},
		{name: "mixed-prec", left: MustFromString("1.23456789"), right: MustFromString("123")},
		{name: "high-prec", left: MustFromString("123456789.123456789123456789"), right: MustFromString("0.00000000123456789")},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchDecimalResult = tt.left.Mul(tt.right, RoundHalfEven)
			}
		})
	}
}

var formatCases = []struct {
	name  string
	input string
}{
	{"int", "123456789"},
	{"short", "1.23"},
	{"tiny", "0.00001"},
	{"same-prec", "12345.6789"},
	{"price", "68425.12500000"},
	{"leading-zero-fraction", "0.00000000123456789"},
	{"negative", "-123456789.123456789"},
	{"trailing-zeros", "123.450000000000"},
	{"inline128", "12345678901234567.1234567890123456"},
	{"max128", "340282366920938463463374607431768211455"},
	{"big", "1234567890123456789012345678901234567890.123456789012345678901234"},
	{"big-trailing", "-1234567890123456789012345678901234567890.123400000000000000000000"},
}

func BenchmarkDecimal_String(b *testing.B) {
	for _, tt := range formatCases {
		d := MustFromString(tt.input)
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchStringResult = d.String()
			}
		})
	}
}

func BenchmarkDecimal_MarshalJSON(b *testing.B) {
	for _, tt := range formatCases {
		d := MustFromString(tt.input)
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchBytesResult, _ = d.MarshalJSON()
			}
		})
	}
}

func BenchmarkDecimal_AppendText(b *testing.B) {
	for _, tt := range formatCases {
		d := MustFromString(tt.input)
		b.Run(tt.name, func(b *testing.B) {
			buf := make([]byte, 0, 96)
			b.ReportAllocs()
			for b.Loop() {
				benchBytesResult, _ = d.AppendText(buf[:0])
			}
		})
	}
}

func BenchmarkDecimal_JSONPrices(b *testing.B) {
	prices := make([]Decimal, 128)
	for i := range prices {
		prices[i] = NewWithPrec(6842512500000+int64(i)*12345, 8)
	}
	b.ReportAllocs()
	for b.Loop() {
		out, err := json.Marshal(prices)
		if err != nil {
			b.Fatal(err)
		}
		benchBytesResult = out
	}
}

func BenchmarkDecimal_NewFromString(b *testing.B) {
	tests := []struct {
		input string
		name  string
	}{
		{name: "zero", input: "0"},
		{name: "short", input: "1.23"},
		{name: "tiny", input: "0.00001"},
		{name: "price", input: "68425.12500000"},
		{name: "int", input: "123456789"},
		{name: "digits19", input: "9999999999999999999"},
		{name: "digits20", input: "18446744073709551615"},
		{name: "inline128", input: "12345678901234567.1234567890123456"},
		{name: "max128", input: "340282366920938463463374607431768211455"},
		{name: "over128", input: "340282366920938463463374607431768211456"},
		{name: "big", input: strings.Repeat("12345678", 32)},
		{name: "large-exponent", input: "1e50"},
		{name: "same-prec", input: "12345.6789"},
		{name: "leading-zero-fraction", input: "0.00000000123456789"},
		{name: "negative", input: "-123456789.123456789"},
		{name: "scientific-positive-exp", input: "1.23456789e9"},
		{name: "scientific-negative-exp", input: "-4.56E-9"},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				d, err := NewFromString(tt.input)
				if err != nil {
					b.Fatalf("NewFromString(%q) returned error: %v", tt.input, err)
				}
				benchDecimalResult = d
			}
		})
	}
}

func BenchmarkDecimal_ParseMixed(b *testing.B) {
	var inputs [4096]string
	for i := range inputs {
		switch i % 3 {
		case 0:
			inputs[i] = fmt.Sprintf("0.%05d", i)
		case 1:
			inputs[i] = fmt.Sprintf("-%d.%02d", i, i%100)
		case 2:
			inputs[i] = fmt.Sprintf("%d.%08d", i, i*7919)
		}
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		d, err := NewFromString(inputs[i])
		if err != nil {
			b.Fatal(err)
		}
		benchDecimalResult = d
		i = (i + 1) % len(inputs)
	}
}

func BenchmarkDecimal_StripTrailingZeros(b *testing.B) {
	tests := []struct {
		input string
	}{
		{input: "1"},
		{input: "1.1"},
		{input: "1.10"},
		{input: "1.100"},
		{input: "1.1000"},
		{input: "1.10000"},
		{input: "1.100000"},
		{input: "1.1000000"},
		{input: "1.10000000"},
		{input: "1.100000000"},
		{input: "1.1000000000"},
		{input: "1.10000000000"},
		{input: "1.100000000000"},
		{input: "1.1000000000000"},
		{input: "1.10000000000000"},
		{input: "1.100000000000000"},
		{input: "1.1000000000000000"},
		{input: "1.10000000000000000"},
		{input: "1.100000000000000000"},
		{input: "1.1000000000000000000"},
		{input: "1.10000000000000000000"},
		{input: "1.100000000000000000000"},
		{input: "1.123456789876000000000000"},
		{input: "1.123456789876543212345670"},
		{input: "1.123456789876543212345600"},
		{input: "1.123456789876543212345000"},
		{input: "1.123456789876543212340000"},
	}
	for _, tt := range tests {
		dec := MustFromString(tt.input)
		b.Run(fmt.Sprintf(`%s/bsearch`, tt.input), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dec.StripTrailingZeros()
			}
		})
		b.Run(fmt.Sprintf(`%s/number`, tt.input), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				numberDiv(dec)
			}
		})
		b.Run(fmt.Sprintf(`%s/string`, tt.input), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				convertToString(dec)
			}
		})
	}
}

func BenchmarkDecimal_NewWithAppendPrec(b *testing.B) {
	for _, prec := range []int{0, 6, 18, 36, 128} {
		b.Run(fmt.Sprintf("prec=%d", prec), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = NewWithAppendPrec(123456789, prec)
			}
		})
	}
}

func BenchmarkDecimal_NewFromUintWithAppendPrec(b *testing.B) {
	for _, prec := range []int{0, 6, 18, 36, 128} {
		b.Run(fmt.Sprintf("prec=%d", prec), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = NewFromUintWithAppendPrec(123456789, prec)
			}
		})
	}
}

func BenchmarkDecimal_Quo(b *testing.B) {
	tests := []struct {
		left  Decimal
		right Decimal
		name  string
	}{
		{name: "int/int", left: MustFromString("123456789"), right: MustFromString("37")},
		{name: "same-prec", left: MustFromString("12345.6789"), right: MustFromString("0.37")},
		{name: "mixed-prec", left: MustFromString("1.23456789"), right: MustFromString("123")},
		{name: "high-prec", left: MustFromString("123456789.123456789123456789"), right: MustFromString("0.00000000123456789")},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = tt.left.Quo(tt.right, RoundHalfEven)
			}
		})
	}
}

func BenchmarkDecimal_QuoWithPrec(b *testing.B) {
	tests := []struct {
		left  Decimal
		right Decimal
		prec  int
		name  string
	}{
		{name: "expand-prec", left: MustFromString("1"), right: MustFromString("8"), prec: 18},
		{name: "same-prec", left: MustFromString("12345.6789"), right: MustFromString("0.37"), prec: 4},
		{name: "shrink-prec", left: MustFromString("12345.6789"), right: MustFromString("0.37"), prec: 2},
		{name: "high-prec", left: MustFromString("123456789.123456789123456789"), right: MustFromString("0.00000000123456789"), prec: 18},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = tt.left.QuoWithPrec(tt.right, tt.prec, RoundHalfEven)
			}
		})
	}
}

func convertToString(d Decimal) {
	if d.Precision() == 0 {
		return
	}
	intPart, fractionPart := d.Remainder()
	if intPart.Sign() < 0 {
		intPart = intPart.Neg(intPart)
	}
	if fractionPart.Sign() < 0 {
		fractionPart = fractionPart.Neg(fractionPart)
	}
	fractionPartStr := strings.TrimRight(fractionPart.String(), "0")
	intPart.Mul(intPart, safeGetPrecisionMultiplier(len(fractionPartStr)))
	if len(fractionPartStr) > 0 {
		fractionPart.SetString(fractionPartStr, 10)
		intPart.Add(intPart, fractionPart)
	}
	if d.IsNegative() {
		intPart = intPart.Neg(intPart)
	}
	_ = makeFromOwnedBigInt(intPart, len(fractionPartStr))
}

func numberDiv(d Decimal) {
	prec := d.Precision()
	if prec == 0 {
		return
	}

	// Create a copy of the internal big.Int to avoid modifying the original.
	value := d.BigInt()

	// Remove trailing zeros.
	mod := new(big.Int) // Safe to reuse mod (mod always 0).
	for prec > 0 {
		value.DivMod(value, tenInt, mod)
		if mod.Cmp(zeroInt) != 0 {
			value = value.Mul(value, tenInt)
			value = value.Add(value, mod) // Restore the last non-zero digit.
			break
		}
		prec--
	}

	_ = makeFromOwnedBigInt(value, prec)
}
