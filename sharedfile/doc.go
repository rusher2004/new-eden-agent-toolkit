// Package sharedfile replaces and reads files that several neat processes use
// at once without a lock. Everywhere but Windows that is os.Rename and
// os.ReadFile; Windows refuses either for a moment while another process is at
// the same file, so there both retry briefly.
package sharedfile
