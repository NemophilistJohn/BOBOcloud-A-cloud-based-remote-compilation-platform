package resourceunit

import "testing"

func TestParseBytes(t *testing.T) {
	tests := map[string]int64{
		"512m":   512 << 20,
		"512MiB": 512 << 20,
		"1.5g":   3 << 29,
		"1024":   1024,
	}
	for input, want := range tests {
		got, err := ParseBytes(input)
		if err != nil || got != want {
			t.Fatalf("ParseBytes(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"", "0", "-1m", "1tb", "NaN"} {
		if _, err := ParseBytes(input); err == nil {
			t.Fatalf("ParseBytes(%q) unexpectedly succeeded", input)
		}
	}
}
