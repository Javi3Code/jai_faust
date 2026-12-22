package greet

import "testing"

func TestLine(t *testing.T) {
	if got := Line("ana"); got != "hello, ana" {
		t.Errorf("Line(ana) = %q, want %q", got, "hello, ana")
	}
	if got := Line(""); got != "hello, stranger" {
		t.Errorf("Line() = %q, want %q", got, "hello, stranger")
	}
}
