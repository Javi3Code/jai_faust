// Package greeter is a tiny greeting library used by a demo service.
package greeter

import "strings"

// Greet returns a greeting for the given name.
func Greet(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "stranger"
	}
	return "Hello, " + name + "!"
}

// Shout returns the greeting in upper-case letters with a bang.
func Shout(name string) string {
	return strings.ToUpper(Greet(name))
}
