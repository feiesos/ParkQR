package qrcode

import (
	"strings"
	"testing"
)

func TestGenerateUsesSafeAlphabet(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, err := Generate()
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != Length {
			t.Fatalf("length = %d, want %d", len(code), Length)
		}
		for _, r := range code {
			if !strings.ContainsRune(Alphabet, r) {
				t.Fatalf("code %q contains unsafe rune %q", code, r)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code generated: %s", code)
		}
		seen[code] = true
	}
}

func TestNormalize(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"k7m4q9xwt2", "K7M4Q9XWT2", true},
		{"  K7M4Q9XWT2 ", "K7M4Q9XWT2", true},
		{"https://p.example.cn/p/K7M4Q9XWT2", "K7M4Q9XWT2", true},
		{"/p/K7M4Q9XWT2?x=1", "K7M4Q9XWT2", true},
		{"K7M4Q9XWT", "", false},
		{"K7M4Q9XWTI", "", false}, // I is excluded
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := Normalize(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Normalize(%q) = %q,%v want %q,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
