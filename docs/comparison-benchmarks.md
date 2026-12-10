# Go decimal library benchmarks

Measured on Apple M6, macOS 27.2.1 (darwin/arm64), Go 1.27.4, with
`GOMAXPROCS=1`. Results are medians from five 150 ms samples. The combined
table cells give `ns/op / B/op / allocs/op`. Bold marks the lowest median
time for each operation and workload.

`exc-works/decimal` takes 2.2–3.1 ns/op with zero allocations for exact
addition, subtraction, and multiplication in the money and inline 128-bit
cases. udecimal leads parsing in both cases. For the 64-digit coefficient mixed
with a small value, exc-works and shopspring each allocate twice per exact
addition, subtraction, and multiplication. apd reuses its destination and
allocates zero times in the multiplication case. exc-works has the lowest
measured time for the 12-place division case at 6.65 ns/op.

| Library | Version |
| --- | --- |
| exc-works/decimal | [`fb93b54`](https://github.com/exc-works/decimal/commit/fb93b5449afc836f976b1246ec8e8c21f56a8fbb), with parser and large-coefficient arithmetic optimizations |
| shopspring/decimal | [v1.6.0](https://pkg.go.dev/github.com/shopspring/decimal@v1.6.0) |
| cockroachdb/apd | [v3.2.3](https://pkg.go.dev/github.com/cockroachdb/apd/v3@v3.2.3) |
| govalues/decimal | [v0.1.36](https://pkg.go.dev/github.com/govalues/decimal@v0.1.36) |
| quagmt/udecimal | [v1.13.0](https://pkg.go.dev/github.com/quagmt/udecimal@v1.13.0) |

## Reproduce

The benchmark module pins the peer libraries and uses the local checkout of
`exc-works/decimal`. From the repository root, run these commands.

```sh
cd benchmarks
GOWORK=off go test -mod=readonly -run '^$' -bench '^BenchmarkCompare(Division)?$' -benchmem -benchtime=150ms -count=5 -cpu=1
```

## Workloads

| Case | Left operand | Right operand |
| --- | --- | --- |
| Money | `1234.565` | `-3.1275` |
| Inline 128-bit | `12345678901234567.1234567890123456` | `-3.125` |
| Big coefficient | `1234567890123456789012345678901234567890.123456789012345678901234` | `-3.125` |
| Repeating division | `4` | `7` |

- Parsing, formatting, and rounding use the left operand. Operands for all
  operations except parsing are prepared outside the timer. Formatting produces
  the same fixed-point text across libraries and uses apd's `Text('f')`.
- Addition, subtraction, and multiplication return the exact numerical result
  for these inputs. `exc-works/decimal` uses `MulExact`. Half-even rounding
  targets two decimal places and includes a midpoint in the money case. After
  timing, the benchmark compares the result to a fixed expected value. Trailing
  zeros may differ for arithmetic.
- apd uses its unlimited-precision `BaseContext` for exact arithmetic and
  reuses one destination per arithmetic benchmark. The other libraries use
  their value-returning APIs.
- The two larger workloads exceed govalues' 19 significant digits. The big
  coefficient has 24 fractional digits and exceeds udecimal's 19-place scale
  limit. The relevant tables include the libraries that support those inputs.
- The big-coefficient workload pairs a 64-digit coefficient with an inline
  coefficient of magnitude 3125. An inline magnitude above `MaxInt64` uses a
  temporary `big.Int` when it enters the big arithmetic path. For mixed-scale
  addition and subtraction, the aligned buffer can grow if the result needs
  more words. Operand widths and scale differences affect allocation counts.
- Repeating division returns `0.571428571429` at 12 decimal places. The quotient
  is between 0.1 and 1, so apd's 12 significant digits give the requested scale.
  shopspring uses `DivRound`, which rounds ties away from zero. This quotient
  has no tie at the requested scale. govalues and udecimal divide at their own
  precision and round to 12 places within the timed loop.

## Results

### Money

| Operation | exc-works | shopspring | apd | govalues | udecimal |
| --- | ---: | ---: | ---: | ---: | ---: |
| Parse | 10.47 / 0 / 0 | 27.58 / 40 / 2 | 48.14 / 40 / 2 | 12.49 / 0 / 0 | **7.842** / 0 / 0 |
| String | 14.52 / 8 / 1 | 43.84 / 16 / 2 | 15.65 / 8 / 1 | **10.82** / 8 / 1 | 15.3 / 8 / 1 |
| Add | 3.042 / 0 / 0 | 30.35 / 80 / 2 | 14.79 / 0 / 0 | **2.895** / 0 / 0 | 5.713 / 0 / 0 |
| Sub | **2.832** / 0 / 0 | 29.23 / 80 / 2 | 15.56 / 0 / 0 | 3.94 / 0 / 0 | 4.199 / 0 / 0 |
| MulExact | **2.225** / 0 / 0 | 22.96 / 80 / 2 | 10.97 / 0 / 0 | 2.657 / 0 / 0 | 4.093 / 0 / 0 |
| RoundHalfEven | 5.498 / 0 / 0 | 83.6 / 192 / 8 | 45.44 / 0 / 0 | **1.52** / 0 / 0 | 3.06 / 0 / 0 |

### Inline 128-bit

| Operation | exc-works | shopspring | apd | udecimal |
| --- | ---: | ---: | ---: | ---: |
| Parse | 26.17 / 0 / 0 | 193.4 / 168 / 5 | 248.4 / 208 / 5 | **18.07** / 0 / 0 |
| String | **26.14** / 48 / 1 | 86.92 / 192 / 4 | 103.2 / 288 / 6 | 29.73 / 48 / 1 |
| Add | **3.063** / 0 / 0 | 30.81 / 80 / 2 | 28.7 / 0 / 0 | 5.788 / 0 / 0 |
| Sub | **3.046** / 0 / 0 | 29.98 / 80 / 2 | 29.3 / 0 / 0 | 4.444 / 0 / 0 |
| MulExact | **2.393** / 0 / 0 | 23.58 / 96 / 2 | 17.96 / 0 / 0 | 4.149 / 0 / 0 |
| RoundHalfEven | 5.622 / 0 / 0 | 51.15 / 96 / 4 | 65.78 / 0 / 0 | **3.997** / 0 / 0 |

### Big coefficient

| Operation | exc-works | shopspring | apd |
| --- | ---: | ---: | ---: |
| Parse | **319.7** / 184 / 5 | 321.6 / 184 / 5 | 394.2 / 336 / 7 |
| String | 167.7 / 376 / 6 | **135.1** / 272 / 4 | 153.6 / 416 / 6 |
| Add | 36.56 / 96 / 2 | **32.9** / 96 / 2 | 51.77 / 96 / 2 |
| Sub | 34.88 / 96 / 2 | **32.4** / 96 / 2 | 50.55 / 96 / 2 |
| MulExact | 27.42 / 112 / 2 | **25.23** / 112 / 2 | 28.77 / 0 / 0 |
| RoundHalfEven | **116.8** / 216 / 5 | 132.1 / 224 / 6 | 232.8 / 344 / 8 |

### Repeating division

| Library | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| exc-works | **6.654** | 0 | 0 |
| shopspring | 81.75 | 232 | 8 |
| apd | 41.9 | 0 | 0 |
| govalues | 186 | 40 | 2 |
| udecimal | 12.73 | 0 | 0 |
