// Package meta holds descriptive metadata for the demo platform.
package meta

// Label returns the display label of an entry.
func Label(name string) string {
	if name == "" {
		return "unnamed"
	}
	return name
}
