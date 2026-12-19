package orders

import (
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{
		CreatedAt: time.Date(2026, 12, 19, 10, 11, 12, 123456000, time.UTC),
		ID:        987654321,
	}
	got, err := DecodeCursor(want.Encode())
	if err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || got.ID != want.ID {
		t.Fatalf("round trip mismatch: got %+v, want %+v", got, want)
	}
}

func TestDecodeCursorInvalid(t *testing.T) {
	for _, raw := range []string{"", "!!!not-base64!!!", "bm9waXBl", "MjAyNi0xMi0xOXwxMjM"} {
		if _, err := DecodeCursor(raw); err == nil {
			t.Errorf("DecodeCursor(%q) expected error", raw)
		}
	}
}

func TestParseListQueryDefaults(t *testing.T) {
	q, err := ParseListQuery("", "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q.Status != DefaultStatus || q.Limit != DefaultLimit || q.Cursor != nil {
		t.Fatalf("unexpected defaults: %+v", q)
	}
}

func TestParseListQueryValid(t *testing.T) {
	cur := Cursor{CreatedAt: time.Now().UTC().Truncate(time.Microsecond), ID: 42}
	q, err := ParseListQuery("pending", "100", cur.Encode())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q.Status != StatusPending || q.Limit != 100 || q.Cursor == nil || q.Cursor.ID != 42 {
		t.Fatalf("unexpected query: %+v", q)
	}
}

func TestParseListQueryInvalid(t *testing.T) {
	cases := [][3]string{
		{"archived", "", ""},
		{"", "0", ""},
		{"", "101", ""},
		{"", "abc", ""},
		{"", "", "not-a-cursor"},
	}
	for _, c := range cases {
		if _, err := ParseListQuery(c[0], c[1], c[2]); err == nil {
			t.Errorf("ParseListQuery(%v) expected error", c)
		}
	}
}

func TestCreateInputValidation(t *testing.T) {
	valid := CreateInput{CustomerID: " cust-1 ", AmountCents: 1500}
	if err := valid.NormalizeAndValidate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if valid.CustomerID != "cust-1" || valid.Currency != "USD" || valid.Status != StatusPending {
		t.Fatalf("defaults not applied: %+v", valid)
	}

	bad := []CreateInput{
		{CustomerID: "", AmountCents: 100},
		{CustomerID: "x", AmountCents: 0},
		{CustomerID: "x", AmountCents: -5},
		{CustomerID: "x", AmountCents: 100, Currency: "US"},
		{CustomerID: "x", AmountCents: 100, Currency: "us1"},
		{CustomerID: "x", AmountCents: 100, Status: "unknown"},
	}
	for i, in := range bad {
		if err := in.NormalizeAndValidate(); err == nil {
			t.Errorf("case %d: expected validation error for %+v", i, in)
		}
	}
}
