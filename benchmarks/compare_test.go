package benchmarks

import (
	"math/big"
	"testing"

	"github.com/cockroachdb/apd/v3"
	decimal "github.com/exc-works/decimal"
	govalues "github.com/govalues/decimal"
	"github.com/quagmt/udecimal"
	shopspring "github.com/shopspring/decimal"
)

type workload struct {
	name        string
	left, right string
	sum, diff   string
	product     string
	rounded     string
}

var (
	money = workload{
		name: "money", left: "1234.565", right: "-3.1275",
		sum: "1231.4375", diff: "1237.6925", product: "-3861.1020375", rounded: "1234.56",
	}
	inline128 = workload{
		name: "inline128", left: "12345678901234567.1234567890123456", right: "-3.125",
		sum: "12345678901234563.9984567890123456", diff: "12345678901234570.2484567890123456",
		product: "-38580246566358022.2608024656635800000", rounded: "12345678901234567.12",
	}
	bigCoefficient = workload{
		name: "big-coefficient", left: "1234567890123456789012345678901234567890.123456789012345678901234", right: "-3.125",
		sum:     "1234567890123456789012345678901234567886.998456789012345678901234",
		diff:    "1234567890123456789012345678901234567893.248456789012345678901234",
		product: "-3858024656635802465663580246566358024656.635802465663580246566356250",
		rounded: "1234567890123456789012345678901234567890.12",
	}
)

func BenchmarkCompare(b *testing.B) {
	libraries := []struct {
		name      string
		benchmark func(*testing.B, workload)
		cases     []workload
	}{
		{"exc-works", benchmarkExcWorks, []workload{money, inline128, bigCoefficient}},
		{"shopspring", benchmarkShopspring, []workload{money, inline128, bigCoefficient}},
		{"apd", benchmarkAPD, []workload{money, inline128, bigCoefficient}},
		{"govalues", benchmarkGovalues, []workload{money}},
		{"udecimal", benchmarkUdecimal, []workload{money, inline128}},
	}
	for _, lib := range libraries {
		for _, w := range lib.cases {
			b.Run(w.name+"/"+lib.name, func(b *testing.B) {
				lib.benchmark(b, w)
			})
		}
	}
}

func checkText(b *testing.B, got, want string, err error) {
	b.Helper()
	if err != nil || got != want {
		b.Fatalf("got %q (error: %v), want %q", got, err, want)
	}
}

func checkValue(b *testing.B, got, want string, err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
	actual, actualOK := new(big.Rat).SetString(got)
	expected, expectedOK := new(big.Rat).SetString(want)
	if !actualOK || !expectedOK || actual.Cmp(expected) != 0 {
		b.Fatalf("got %q, want numerical value %s", got, want)
	}
}

func benchmarkExcWorks(b *testing.B, w workload) {
	x, y := decimal.MustFromString(w.left), decimal.MustFromString(w.right)
	b.Run("Parse", func(b *testing.B) {
		var result decimal.Decimal
		var err error
		for b.Loop() {
			result, err = decimal.NewFromString(w.left)
		}
		checkText(b, result.String(), w.left, err)
	})
	b.Run("String", func(b *testing.B) {
		var result string
		for b.Loop() {
			result = x.String()
		}
		checkText(b, result, w.left, nil)
	})
	b.Run("Add", func(b *testing.B) {
		var result decimal.Decimal
		for b.Loop() {
			result = x.Add(y)
		}
		checkValue(b, result.String(), w.sum, nil)
	})
	b.Run("Sub", func(b *testing.B) {
		var result decimal.Decimal
		for b.Loop() {
			result = x.Sub(y)
		}
		checkValue(b, result.String(), w.diff, nil)
	})
	b.Run("MulExact", func(b *testing.B) {
		var result decimal.Decimal
		for b.Loop() {
			result = x.MulExact(y)
		}
		checkValue(b, result.String(), w.product, nil)
	})
	b.Run("RoundHalfEven", func(b *testing.B) {
		var result decimal.Decimal
		for b.Loop() {
			result = x.Rescale(2, decimal.RoundHalfEven)
		}
		checkValue(b, result.String(), w.rounded, nil)
	})
}

func benchmarkShopspring(b *testing.B, w workload) {
	x, y := shopspring.RequireFromString(w.left), shopspring.RequireFromString(w.right)
	b.Run("Parse", func(b *testing.B) {
		var result shopspring.Decimal
		var err error
		for b.Loop() {
			result, err = shopspring.NewFromString(w.left)
		}
		checkText(b, result.String(), w.left, err)
	})
	b.Run("String", func(b *testing.B) {
		var result string
		for b.Loop() {
			result = x.String()
		}
		checkText(b, result, w.left, nil)
	})
	b.Run("Add", func(b *testing.B) {
		var result shopspring.Decimal
		for b.Loop() {
			result = x.Add(y)
		}
		checkValue(b, result.String(), w.sum, nil)
	})
	b.Run("Sub", func(b *testing.B) {
		var result shopspring.Decimal
		for b.Loop() {
			result = x.Sub(y)
		}
		checkValue(b, result.String(), w.diff, nil)
	})
	b.Run("MulExact", func(b *testing.B) {
		var result shopspring.Decimal
		for b.Loop() {
			result = x.Mul(y)
		}
		checkValue(b, result.String(), w.product, nil)
	})
	b.Run("RoundHalfEven", func(b *testing.B) {
		var result shopspring.Decimal
		for b.Loop() {
			result = x.RoundBank(2)
		}
		checkValue(b, result.String(), w.rounded, nil)
	})
}

func benchmarkAPD(b *testing.B, w workload) {
	x, _, err := apd.NewFromString(w.left)
	if err != nil {
		b.Fatal(err)
	}
	y, _, err := apd.NewFromString(w.right)
	if err != nil {
		b.Fatal(err)
	}
	exact := apd.BaseContext
	round := exact.WithPrecision(uint32(len(w.left)))
	round.Rounding = apd.RoundHalfEven

	b.Run("Parse", func(b *testing.B) {
		var result *apd.Decimal
		var err error
		for b.Loop() {
			result, _, err = apd.NewFromString(w.left)
		}
		if err != nil {
			b.Fatal(err)
		}
		checkText(b, result.Text('f'), w.left, nil)
	})
	b.Run("String", func(b *testing.B) {
		var result string
		for b.Loop() {
			result = x.Text('f')
		}
		checkText(b, result, w.left, nil)
	})
	b.Run("Add", func(b *testing.B) {
		var result apd.Decimal
		var err error
		for b.Loop() {
			_, err = exact.Add(&result, x, y)
		}
		checkValue(b, result.Text('f'), w.sum, err)
	})
	b.Run("Sub", func(b *testing.B) {
		var result apd.Decimal
		var err error
		for b.Loop() {
			_, err = exact.Sub(&result, x, y)
		}
		checkValue(b, result.Text('f'), w.diff, err)
	})
	b.Run("MulExact", func(b *testing.B) {
		var result apd.Decimal
		var err error
		for b.Loop() {
			_, err = exact.Mul(&result, x, y)
		}
		checkValue(b, result.Text('f'), w.product, err)
	})
	b.Run("RoundHalfEven", func(b *testing.B) {
		var result apd.Decimal
		var err error
		for b.Loop() {
			_, err = round.Quantize(&result, x, -2)
		}
		checkValue(b, result.Text('f'), w.rounded, err)
	})
}

func benchmarkGovalues(b *testing.B, w workload) {
	x, y := govalues.MustParse(w.left), govalues.MustParse(w.right)
	b.Run("Parse", func(b *testing.B) {
		var result govalues.Decimal
		var err error
		for b.Loop() {
			result, err = govalues.Parse(w.left)
		}
		checkText(b, result.String(), w.left, err)
	})
	b.Run("String", func(b *testing.B) {
		var result string
		for b.Loop() {
			result = x.String()
		}
		checkText(b, result, w.left, nil)
	})
	b.Run("Add", func(b *testing.B) {
		var result govalues.Decimal
		var err error
		for b.Loop() {
			result, err = x.Add(y)
		}
		checkValue(b, result.String(), w.sum, err)
	})
	b.Run("Sub", func(b *testing.B) {
		var result govalues.Decimal
		var err error
		for b.Loop() {
			result, err = x.Sub(y)
		}
		checkValue(b, result.String(), w.diff, err)
	})
	b.Run("MulExact", func(b *testing.B) {
		var result govalues.Decimal
		var err error
		for b.Loop() {
			result, err = x.Mul(y)
		}
		checkValue(b, result.String(), w.product, err)
	})
	b.Run("RoundHalfEven", func(b *testing.B) {
		var result govalues.Decimal
		for b.Loop() {
			result = x.Round(2)
		}
		checkValue(b, result.String(), w.rounded, nil)
	})
}

func benchmarkUdecimal(b *testing.B, w workload) {
	x, y := udecimal.MustParse(w.left), udecimal.MustParse(w.right)
	b.Run("Parse", func(b *testing.B) {
		var result udecimal.Decimal
		var err error
		for b.Loop() {
			result, err = udecimal.Parse(w.left)
		}
		checkText(b, result.String(), w.left, err)
	})
	b.Run("String", func(b *testing.B) {
		var result string
		for b.Loop() {
			result = x.String()
		}
		checkText(b, result, w.left, nil)
	})
	b.Run("Add", func(b *testing.B) {
		var result udecimal.Decimal
		for b.Loop() {
			result = x.Add(y)
		}
		checkValue(b, result.String(), w.sum, nil)
	})
	b.Run("Sub", func(b *testing.B) {
		var result udecimal.Decimal
		for b.Loop() {
			result = x.Sub(y)
		}
		checkValue(b, result.String(), w.diff, nil)
	})
	b.Run("MulExact", func(b *testing.B) {
		var result udecimal.Decimal
		for b.Loop() {
			result = x.Mul(y)
		}
		checkValue(b, result.String(), w.product, nil)
	})
	b.Run("RoundHalfEven", func(b *testing.B) {
		var result udecimal.Decimal
		for b.Loop() {
			result = x.RoundBank(2)
		}
		checkValue(b, result.String(), w.rounded, nil)
	})
}

// BenchmarkCompareDivision measures 4/7 rounded to 12 decimal places.
// The quotient has no midpoint at this scale, so DivRound agrees with half-even.
func BenchmarkCompareDivision(b *testing.B) {
	const (
		scale = 12
		want  = "0.571428571429"
	)

	b.Run("exc-works", func(b *testing.B) {
		x, y := decimal.New(4), decimal.New(7)
		var result decimal.Decimal
		for b.Loop() {
			result = x.QuoWithPrec(y, scale, decimal.RoundHalfEven)
		}
		checkText(b, result.String(), want, nil)
	})
	b.Run("shopspring", func(b *testing.B) {
		x, y := shopspring.NewFromInt(4), shopspring.NewFromInt(7)
		var result shopspring.Decimal
		for b.Loop() {
			result = x.DivRound(y, scale)
		}
		checkText(b, result.String(), want, nil)
	})
	b.Run("apd", func(b *testing.B) {
		x, y := apd.New(4, 0), apd.New(7, 0)
		// The quotient is between 0.1 and 1, so significant digits match scale.
		context := apd.BaseContext.WithPrecision(scale)
		context.Rounding = apd.RoundHalfEven
		var result apd.Decimal
		var err error
		for b.Loop() {
			_, err = context.Quo(&result, x, y)
		}
		checkText(b, result.Text('f'), want, err)
	})
	b.Run("govalues", func(b *testing.B) {
		x, y := govalues.MustParse("4"), govalues.MustParse("7")
		var result govalues.Decimal
		var err error
		for b.Loop() {
			result, err = x.Quo(y)
			result = result.Round(scale)
		}
		checkText(b, result.String(), want, err)
	})
	b.Run("udecimal", func(b *testing.B) {
		x, y := udecimal.MustParse("4"), udecimal.MustParse("7")
		var result udecimal.Decimal
		var err error
		for b.Loop() {
			result, err = x.Div(y)
			result = result.RoundBank(scale)
		}
		checkText(b, result.String(), want, err)
	})
}
