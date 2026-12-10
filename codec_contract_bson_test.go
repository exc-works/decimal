//go:build bson

package decimal

import (
	"bytes"
	"errors"
	"math/big"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestContractBSONValidZeroAndFailureState(t *testing.T) {
	n := NewNullDecimal(Decimal{})
	typ, data, err := n.MarshalBSONValue()
	text, ok := (bson.RawValue{Type: bson.Type(typ), Value: data}).StringValueOK()
	if err != nil || !ok || text != "0" || !n.Valid || !n.Decimal.IsNil() {
		t.Fatalf("valid BSON zero: type=%v text=%q valid=%v error=%v", typ, text, n.Valid, err)
	}
	for _, initial := range []Decimal{Decimal{}, MustFromString("1.20")} {
		for _, valid := range []bool{false, true} {
			n = NullDecimal{Decimal: initial.Clone(), Valid: valid}
			before := captureDecimalState(n.Decimal)
			typ, data, err := bson.MarshalValue("bad")
			if err != nil {
				t.Fatal(err)
			}
			err = n.UnmarshalBSONValue(byte(typ), data)
			if !errors.Is(err, ErrUnmarshal) || !errors.Is(err, ErrInvalidFormat) || n.Valid != valid || captureDecimalState(n.Decimal) != before {
				t.Fatalf("BSON failure changed state or lost cause: %v", err)
			}
		}
	}
}

func TestContractBSONDecimal128(t *testing.T) {
	for _, tc := range []struct {
		literal, coefficient string
		scale                int
	}{
		{"42", "42", 0},
		{"-42", "-42", 0},
		{"-0.000", "0", 0},
		{"-1.2300", "-12300", 4},
		{"5.62E-19", "562", 21},
		{"1.25E+40", "125" + strings.Repeat("0", 38), 0},
		{"123456789012345678901234567890.1234", "1234567890123456789012345678901234", 4},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			encoded, err := bson.ParseDecimal128(tc.literal)
			if err != nil {
				t.Fatal(err)
			}
			typ, data, err := bson.MarshalValue(encoded)
			if err != nil || typ != bson.TypeDecimal128 {
				t.Fatalf("Decimal128 fixture: type=%v, err=%v", typ, err)
			}
			before := bytes.Clone(data)
			coefficient, ok := new(big.Int).SetString(tc.coefficient, 10)
			if !ok {
				t.Fatalf("invalid reference coefficient %q", tc.coefficient)
			}
			want := refFromBigInt(coefficient, tc.scale)
			d := MustFromString("9.990")
			if err := d.UnmarshalBSONValue(byte(typ), data); err != nil {
				t.Fatal(err)
			}
			assertReferenceState(t, "BSON Decimal128", d, want)
			n := NullDecimal{Decimal: MustFromString("9.990")}
			if err := n.UnmarshalBSONValue(byte(typ), data); err != nil || !n.Valid {
				t.Fatalf("nullable BSON Decimal128: valid=%v, err=%v", n.Valid, err)
			}
			assertReferenceState(t, "nullable BSON Decimal128", n.Decimal, want)
			if !bytes.Equal(data, before) {
				t.Fatal("BSON decoder mutated payload")
			}
		})
	}
}

func TestContractBSONMalformedRawValues(t *testing.T) {
	const initial = "1234567890123456789012345678901234567890.1200"
	for _, tc := range []struct {
		name string
		typ  bson.Type
		data []byte
	}{
		{"string overstates length", bson.TypeString, []byte{4, 0, 0, 0, '1', 0}},
		{"short double", bson.TypeDouble, make([]byte, 7)},
		{"short int32", bson.TypeInt32, make([]byte, 3)},
		{"short int64", bson.TypeInt64, make([]byte, 7)},
		{"short decimal128", bson.TypeDecimal128, make([]byte, 15)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := bytes.Clone(tc.data)
			d := MustFromString(initial)
			want := mustReferenceDecimal(t, initial)
			if err := d.UnmarshalBSONValue(byte(tc.typ), tc.data); !errors.Is(err, ErrUnmarshal) {
				t.Fatalf("Decimal decode error=%v, want ErrUnmarshal", err)
			}
			assertReferenceState(t, "failed BSON decode", d, want)
			for _, valid := range []bool{false, true} {
				n := NullDecimal{Decimal: MustFromString(initial), Valid: valid}
				if err := n.UnmarshalBSONValue(byte(tc.typ), tc.data); !errors.Is(err, ErrUnmarshal) || n.Valid != valid {
					t.Fatalf("nullable failure: valid=%v, err=%v", n.Valid, err)
				}
				assertReferenceState(t, "failed nullable BSON decode", n.Decimal, want)
			}
			if !bytes.Equal(tc.data, before) {
				t.Fatal("BSON decoder mutated invalid payload")
			}
		})
	}
}
