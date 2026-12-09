package decimal

import (
	"bytes"
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
)

// decimalFromFloat64 is the non-panicking counterpart of NewFromFloat64.
// It is used by unmarshal paths that must reject NaN/±Inf with a wrapped
// ErrUnmarshal instead of the panic MustFromString would produce.
func decimalFromFloat64(f float64) (Decimal, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return Decimal{}, fmt.Errorf("decimal: non-finite float %v: %w", f, ErrUnmarshal)
	}
	return NewFromFloat64(f), nil
}

// decimalFromFloat32 is the non-panicking counterpart of NewFromFloat32.
func decimalFromFloat32(f float32) (Decimal, error) {
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		return Decimal{}, fmt.Errorf("decimal: non-finite float %v: %w", f, ErrUnmarshal)
	}
	return NewFromFloat32(f), nil
}

const (
	PrecisionFixedSize = 4
)

// StringWithTrailingZeros returns the string with trailing zeros in the decimal representation.
func (d Decimal) StringWithTrailingZeros() string {
	var buf [48]byte
	return string(d.appendString(buf[:0], false))
}

// String removes trailing zeros from the decimal representation.
func (d Decimal) String() string {
	var buf [48]byte
	return string(d.appendString(buf[:0], true))
}

// AppendText implements encoding.TextAppender. It appends the canonical
// decimal text to b, strips fractional trailing zeros, and always returns
// a nil error. Sufficient capacity in b avoids growing the output slice.
// Formatting the coefficient and removing trailing zeros may still allocate.
//
// For "preserve trailing zeros" semantics use AppendTextWithTrailingZeros.
func (d Decimal) AppendText(b []byte) ([]byte, error) {
	return d.appendString(b, true), nil
}

// AppendTextWithTrailingZeros is the trailing-zero-preserving counterpart
// of AppendText. Like AppendText, the returned error is always nil.
func (d Decimal) AppendTextWithTrailingZeros(b []byte) ([]byte, error) {
	return d.appendString(b, false), nil
}

// appendString writes the sign, integer digits and any fractional digits to dst.
func (d Decimal) appendString(dst []byte, stripTrailingZeros bool) []byte {
	// Fast path for zero preserves explicit scale only when requested.
	if d.IsZero() {
		prec := d.Precision()
		if !stripTrailingZeros && prec > 0 {
			dst = append(dst, '0', '.')
			for i := 0; i < prec; i++ {
				dst = append(dst, '0')
			}
			return dst
		}
		return append(dst, '0')
	}

	// Fast path for inline 128-bit values: format on the stack without big.Int.
	if d.big == nil {
		neg := d.meta&flagBit != 0
		prec := d.Precision()
		var digitsBuf [40]byte
		digits := appendU128Decimal(digitsBuf[:0], u128{lo: d.lo, hi: d.hi})
		if stripTrailingZeros && prec > 0 {
			trim := 0
			for trim < prec && digits[len(digits)-1-trim] == '0' {
				trim++
			}
			if trim > 0 {
				digits = digits[:len(digits)-trim]
				prec -= trim
			}
		}
		if neg {
			dst = append(dst, '-')
		}
		if prec == 0 {
			return append(dst, digits...)
		}
		inputSize := len(digits)
		if inputSize <= prec {
			dst = append(dst, '0', '.')
			for i := 0; i < prec-inputSize; i++ {
				dst = append(dst, '0')
			}
			return append(dst, digits...)
		}
		decPointPlace := inputSize - prec
		dst = append(dst, digits[:decPointPlace]...)
		dst = append(dst, '.')
		return append(dst, digits[decPointPlace:]...)
	}

	if stripTrailingZeros {
		d = d.StripTrailingZeros()
		if d.big == nil {
			return d.appendString(dst, false)
		}
	}
	prec := d.Precision()
	if prec == 0 {
		return d.big.Append(dst, 10)
	}

	// Format the signed coefficient once. Wide values can outgrow the scratch slice.
	var intBuf [64]byte
	intStr := d.big.Append(intBuf[:0], 10)
	isNeg := false
	if len(intStr) > 0 && intStr[0] == '-' {
		isNeg = true
		intStr = intStr[1:]
	}
	inputSize := len(intStr)

	if isNeg {
		dst = append(dst, '-')
	}

	if inputSize <= prec {
		// pure fraction: "0." + leading zeros + magnitude
		dst = append(dst, '0', '.')
		for i := 0; i < prec-inputSize; i++ {
			dst = append(dst, '0')
		}
		dst = append(dst, intStr...)
	} else {
		// has integer part: split at decPointPlace
		decPointPlace := inputSize - prec
		dst = append(dst, intStr[:decPointPlace]...)
		dst = append(dst, '.')
		dst = append(dst, intStr[decPointPlace:]...)
	}
	return dst
}

// MarshalJSON implements json.Marshaler.
// It encodes a decimal as a JSON string and encodes an uninitialized value as null.
func (d Decimal) MarshalJSON() ([]byte, error) {
	if d.IsNil() {
		return []byte(`null`), nil
	}
	// 64 covers max ~62 digits + opening/closing quote; short enough to
	// keep the allocator's small-bucket fast path, large enough to avoid
	// grow on any realistic financial decimal.
	dst := make([]byte, 0, 64)
	dst = append(dst, '"')
	dst = d.appendString(dst, true)
	dst = append(dst, '"')
	return dst, nil
}

// UnmarshalJSON implements json.Unmarshaler.
// It accepts JSON strings and JSON numbers and treats null as a no-op.
// On error it preserves d and wraps ErrUnmarshal together with the cause.
func (d *Decimal) UnmarshalJSON(bz []byte) error {
	bz = bytes.Trim(bz, " \t\r\n")
	if bytes.Equal(bz, []byte("null")) {
		return nil
	}
	var text string
	if err := json.Unmarshal(bz, &text); err != nil {
		var typeError *json.UnmarshalTypeError
		// A syntactically valid JSON number is accepted alongside strings.
		// Keep JSON syntax/type errors for every other input shape.
		if errors.As(err, &typeError) && len(bz) > 0 && (bz[0] == '-' || bz[0] >= '0' && bz[0] <= '9') {
			text = string(bz)
		} else {
			return wrapUnmarshalError(err)
		}
	}

	newDec, err := NewFromString(text)
	if err != nil {
		return wrapUnmarshalError(err)
	}

	*d = newDec
	return nil
}

// MarshalYAML implements yaml.Marshaler by returning the decimal string form.
func (d Decimal) MarshalYAML() (any, error) {
	return d.String(), nil
}

// UnmarshalYAML decodes scalar text without a binary floating-point
// intermediate. YAML null leaves the receiver unchanged.
func (d *Decimal) UnmarshalYAML(unmarshal func(any) error) error {
	scalar, err := decodeYAMLScalar(unmarshal)
	if err != nil {
		return err
	}
	if scalar.valid {
		*d = scalar.value
	}
	return nil
}

// MarshalText implements encoding.TextMarshaler by returning the decimal
// string form.
//
// Implementation delegates to AppendText with a freshly-allocated buffer,
// avoiding the prior `[]byte(d.String())` double-copy (build the string
// inside d.String, then copy it to a []byte for the return).
func (d Decimal) MarshalText() ([]byte, error) {
	return d.AppendText(nil)
}

// UnmarshalText implements encoding.TextUnmarshaler by parsing decimal text.
func (d *Decimal) UnmarshalText(text []byte) error {
	parsed, err := NewFromString(string(text))
	if err != nil {
		return wrapUnmarshalError(err)
	}
	*d = parsed
	return nil
}

// UnmarshalParam implements gin's BindUnmarshaler by parsing decimal text.
func (d *Decimal) UnmarshalParam(param string) error {
	return d.UnmarshalText([]byte(param))
}

// MarshalBinary implements encoding.BinaryMarshaler.
// The binary layout is 4 bytes of big-endian precision followed by big.Int Gob bytes.
// It strips trailing zeros before encoding and returns nil for an uninitialized value.
func (d Decimal) MarshalBinary() (data []byte, err error) {
	if d.IsNil() {
		return nil, nil
	}
	d = d.StripTrailingZeros()
	prec := d.Precision()
	if prec > maxParsedPrecision {
		return nil, fmt.Errorf("binary precision %d exceeds maximum %d: %w", prec, maxParsedPrecision, ErrInvalidPrecision)
	}

	if d.big == nil {
		// Emit exact math/big.Int GobEncode format:
		// byte 0 = (gobVersion << 1) | signBit (gobVersion == 1),
		// followed by minimal big-endian magnitude bytes (0 bytes for zero).
		header := byte(1 << 1)
		if (d.lo | d.hi) == 0 {
			data = make([]byte, PrecisionFixedSize+1)
			binary.BigEndian.PutUint32(data, uint32(prec))
			data[PrecisionFixedSize] = header
			return data, nil
		}
		if d.meta&flagBit != 0 {
			header |= 1
		}
		var raw [16]byte
		binary.BigEndian.PutUint64(raw[0:8], d.hi)
		binary.BigEndian.PutUint64(raw[8:16], d.lo)
		start := 0
		for start < 16 && raw[start] == 0 {
			start++
		}
		data = make([]byte, PrecisionFixedSize+1+(16-start))
		binary.BigEndian.PutUint32(data, uint32(prec))
		data[PrecisionFixedSize] = header
		copy(data[PrecisionFixedSize+1:], raw[start:])
		return data, nil
	}

	precBytes := make([]byte, PrecisionFixedSize)
	binary.BigEndian.PutUint32(precBytes, uint32(prec))

	var intBytes []byte
	if intBytes, err = d.big.GobEncode(); err != nil {
		return nil, err
	}

	data = append(precBytes, intBytes...)
	return data, nil
}

// UnmarshalBinary implements encoding.BinaryUnmarshaler.
// It expects the MarshalBinary layout, resets d to zero for empty input,
// and returns an error when data is shorter than the fixed precision prefix
// or carries a precision that exceeds maxParsedPrecision.
func (d *Decimal) UnmarshalBinary(data []byte) error {
	if len(data) == 0 {
		*d = Zero
		return nil
	}

	if len(data) < PrecisionFixedSize {
		return fmt.Errorf("error decoding binary %v: expected at least %d bytes, got %v: %w",
			data, PrecisionFixedSize, len(data), ErrUnmarshal)
	}

	// Read the precision as fixed-width bytes. Reject values that would lazily
	// blow up later when 10^prec is materialized for arithmetic.
	encodedPrecision := binary.BigEndian.Uint32(data[:PrecisionFixedSize])
	if encodedPrecision > maxParsedPrecision {
		return fmt.Errorf("error decoding binary: precision %d exceeds maximum %d: %w",
			encodedPrecision, maxParsedPrecision, ErrUnmarshal)
	}
	prec := int(encodedPrecision)
	gobBytes := data[PrecisionFixedSize:]
	if len(gobBytes) >= 1 && len(gobBytes) <= 17 && (gobBytes[0]>>1) == 1 {
		neg := (gobBytes[0] & 1) != 0
		magBytes := gobBytes[1:]
		var raw [16]byte
		copy(raw[16-len(magBytes):], magBytes)
		hi := binary.BigEndian.Uint64(raw[0:8])
		lo := binary.BigEndian.Uint64(raw[8:16])
		*d = makeInline(lo, hi, neg, prec)
		return nil
	}

	// Decode into a temporary so malformed input leaves the old value intact.
	coeff := new(big.Int)
	if err := coeff.GobDecode(gobBytes); err != nil {
		return fmt.Errorf("error decoding binary coefficient: %w: %w", err, ErrUnmarshal)
	}
	*d = makeFromOwnedBigInt(coeff, prec)
	return nil
}

// Value implements driver.Valuer by returning the canonical decimal string form.
func (d Decimal) Value() (driver.Value, error) {
	d = initializeIfNeeded(d)
	return d.String(), nil
}

// Scan implements sql.Scanner.
// It accepts nil, float32, float64, int64, string, and []byte inputs, and updates d in place.
// Nil input resets d to its uninitialized state.
func (d *Decimal) Scan(value any) error {
	if value == nil {
		*d = Decimal{}
		return nil
	}
	// first try to see if the data is stored in database as a Numeric datatype
	switch v := value.(type) {

	case float32:
		parsed, err := decimalFromFloat32(v)
		if err != nil {
			return err
		}
		*d = parsed
		return nil

	case float64:
		// numeric in sqlite3 sends us float64
		parsed, err := decimalFromFloat64(v)
		if err != nil {
			return err
		}
		*d = parsed
		return nil

	case int64:
		// at least in sqlite3 when the value is 0 in db, the data is sent
		// to us as an int64 instead of a float64 ...
		*d = New(v)
		return nil

	default:
		// default is trying to interpret value stored as string
		text, err := unquoteIfQuoted(v)
		if err != nil {
			return wrapUnmarshalError(err)
		}
		bTemp, err := NewFromString(text)
		if err != nil {
			return wrapUnmarshalError(err)
		}
		*d = bTemp
		return nil
	}
}
