package vehicle

import "testing"

func TestMaskPlate(t *testing.T) {
	cases := map[string]string{
		"粤B12345": "粤B***45",
		"京A88888": "京A***88",
		"12345":   "12***45",
		"AB":      "A*",
		"A":       "*",
		"":        "",
	}
	for in, want := range cases {
		if got := MaskPlate(in); got != want {
			t.Errorf("MaskPlate(%q) = %q, want %q", in, got, want)
		}
	}
}
