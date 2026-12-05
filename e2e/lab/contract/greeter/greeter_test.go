package greeter

import "testing"

func TestGreet(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty name greets a stranger", in: "", want: "Hello, stranger!"},
		{name: "uppercase input is normalised to title case", in: "ADA", want: "Hello, Ada!"},
		{name: "passthrough greeting", in: "grace", want: "Hello, grace!"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Greet(tc.in); got != tc.want {
				t.Errorf("Greet(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestShout(t *testing.T) {
	if got, want := Shout("Grace"), "HELLO, GRACE!"; got != want {
		t.Errorf("Shout(%q) = %q, want %q", "Grace", got, want)
	}
}
