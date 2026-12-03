package task

import (
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{
		CreatedAt: time.Date(2026, 12, 3, 10, 30, 0, 123000000, time.UTC),
		ID:        "c8f3998e-b7f2-4c20-a522-1f93dcc16c8f",
	}
	encoded, err := EncodeCursor(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCursor(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || got.ID != want.ID {
		t.Fatalf("decoded cursor = %+v, want %+v", got, want)
	}
}

func TestDecodeCursorRejectsMalformedValues(t *testing.T) {
	for _, value := range []string{"invalid", "eyJpZCI6ImJhZCJ9"} {
		if _, err := DecodeCursor(value); err == nil {
			t.Errorf("DecodeCursor(%q) succeeded", value)
		}
	}
}
