package notes

import "testing"

func TestSlug(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "two words", in: "Hello World", want: "hello-world"},
		{name: "surrounding spaces are ignored", in: "  Release Notes  ", want: "release-notes"},
		{name: "repeated spaces collapse", in: "one   two", want: "one-two"},
		{name: "single word", in: "Changelog", want: "changelog"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Slug(tc.in); got != tc.want {
				t.Errorf("Slug(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTitle(t *testing.T) {
	if got, want := Title("  Release   Notes "), "Release Notes"; got != want {
		t.Errorf("Title(...) = %q, want %q", got, want)
	}
}
