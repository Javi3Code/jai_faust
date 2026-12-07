// Package notes stores short notes and derives their URL slugs.
package notes

import "strings"

// Slug returns the URL slug of a note title: the title's words, lower-cased
// and joined with a single hyphen, in the order they appear.
//
// Unfinished: the platform's slug routes do not resolve yet, because every
// title currently becomes the empty slug.
func Slug(title string) string {
	return ""
}

// Title normalises the whitespace of a note title for display.
func Title(title string) string {
	return strings.Join(strings.Fields(title), " ")
}
