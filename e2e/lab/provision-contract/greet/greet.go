// Package greet formats the demo platform's greeting lines.
package greet

// Line returns the greeting line for name.
func Line(name string) string {
	if name == "" {
		return "hello, stranger"
	}
	return "hello, " + name
}
