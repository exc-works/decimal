package decimal

import "testing"

var benchIntResult int

// BenchmarkHotPath covers core matching/clearing engine operations and a
// perpetual margin formula: size * price * (1 + (openFee + closeFee) * lev) / lev.
func BenchmarkHotPath(b *testing.B) {
	price := MustFromString("68425.12500000")
	size := MustFromString("12.34567890")
	openFee := MustFromString("0.00050000")
	closeFee := MustFromString("0.00020000")
	lev := MustFromString("20")
	otherPrice := MustFromString("68425.13000000")
	mixedPrec := MustFromString("100.5")
	marginNotional := price.MulExact(size)

	b.Run("NewWithPrec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = NewWithPrec(6842512500000, 8)
		}
	})

	b.Run("Add/same-prec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = price.Add(otherPrice)
		}
	})

	b.Run("Add/mixed-prec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = price.Add(mixedPrec)
		}
	})

	b.Run("Sub/same-prec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = price.Sub(otherPrice)
		}
	})

	b.Run("MulExact", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = size.MulExact(price)
		}
	})

	b.Run("QuoWithPrec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = marginNotional.QuoWithPrec(lev, 8, RoundHalfEven)
		}
	})

	b.Run("Rescale/shrink", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = marginNotional.Rescale(8, RoundHalfEven)
		}
	})

	b.Run("Rescale/expand", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchDecimalResult = mixedPrec.Rescale(8, RoundHalfEven)
		}
	})

	b.Run("Cmp/same-prec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchIntResult = price.Cmp(otherPrice)
		}
	})

	b.Run("Cmp/mixed-prec", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchIntResult = price.Cmp(mixedPrec)
		}
	})

	b.Run("String", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchStringResult = price.String()
		}
	})

	b.Run("AppendText", func(b *testing.B) {
		var buf [64]byte
		b.ReportAllocs()
		for b.Loop() {
			out, _ := price.AppendText(buf[:0])
			benchBytesResult = out
		}
	})

	b.Run("MarginFormula", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			// size * price * (1 + (openFee + closeFee) * lev) / lev
			feeTotal := openFee.Add(closeFee)
			feeFactor := One.Add(feeTotal.MulExact(lev))
			notional := size.MulExact(price)
			gross := notional.MulWithPrec(feeFactor, 16, RoundHalfEven)
			benchDecimalResult = gross.QuoWithPrec(lev, 8, RoundHalfEven)
		}
	})
}
