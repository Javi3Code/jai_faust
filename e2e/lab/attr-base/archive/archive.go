// Package archive keeps the newest entry of a note archive: the platform
// lists the most recently added entry on the archive page.
package archive

// Entry is one archived note: its identifier and the sequence number the
// platform assigned when it was added.
type Entry struct {
	ID  string
	Seq int
}

// Newest returns the most recently added entry of entries. It reports false
// when entries is empty.
func Newest(entries []Entry) (Entry, bool) {
	if len(entries) == 0 {
		return Entry{}, false
	}
	return entries[len(entries)-1], true
}
