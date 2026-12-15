package greeting

import "testing"

func TestLine(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"ana", "hello, ana"},
		{"", "hello, stranger"},
	}
	for _, tc := range cases {
		if got := Line(tc.name); got != tc.want {
			t.Errorf("Line(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
