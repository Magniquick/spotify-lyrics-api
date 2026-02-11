package spotifylyrics

import "testing"

func TestGenerateTOTP_RFC6238Vector_6Digits(t *testing.T) {
	// RFC 6238 test secret (ASCII) but with 6 digits instead of 8.
	// For time=59, TOTP(8 digits) is 94287082; with 6 digits it becomes 287082.
	code, err := generateTOTP(59, "12345678901234567890")
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" {
		t.Fatalf("got %q want %q", code, "287082")
	}
}

