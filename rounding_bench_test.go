package decimal

import (
	"strings"
	"testing"
)

func BenchmarkRescaleRounding(b *testing.B) {
	inputs := []struct {
		name  string
		value Decimal
	}{
		{"positive-tie", MustFromString("12345.685")},
		{"negative-tie", MustFromString("-12345.685")},
		{"negative-exact", MustFromString("-12345.680")},
	}
	for _, input := range inputs {
		for _, mode := range []struct {
			name  string
			value RoundingMode
		}{{"half-even", RoundHalfEven}, {"up", RoundUp}, {"down", RoundDown}} {
			b.Run(input.name+"/"+mode.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					benchDecimalResult = input.value.Rescale(2, mode.value)
				}
			})
		}
	}
}

func BenchmarkSignificantFiguresRounding(b *testing.B) {
	half := strings.Repeat("1234567890", 100)
	wide := MustFromString(half + "." + half)
	for _, input := range []struct {
		name    string
		value   Decimal
		figures int
	}{
		{"positive", MustFromString("123456.7"), 3},
		{"negative", MustFromString("-123456.7"), 3},
		{"keep-scale", MustFromString("-0.0012300"), 5},
		{"2000-digits-round", wide, 1000},
		{"2000-digits-keep", wide, 2000},
	} {
		b.Run(input.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchDecimalResult = input.value.SignificantFigures(input.figures, RoundHalfEven)
			}
		})
	}
}
