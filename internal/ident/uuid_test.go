package ident

import "testing"

func TestNewUUID(t *testing.T) {
	value, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if !IsUUID(value) {
		t.Fatalf("generated invalid UUID %q", value)
	}
}

func TestIsUUIDRejectsMalformedValues(t *testing.T) {
	for _, value := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-00000000000g"} {
		if IsUUID(value) {
			t.Errorf("IsUUID(%q) = true; want false", value)
		}
	}
}
