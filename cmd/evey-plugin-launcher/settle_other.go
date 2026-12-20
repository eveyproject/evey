//go:build !linux

package main

// The launcher only runs inside the Linux server image; dropPrivileges refuses
// a drop elsewhere, so there is never a separated plugin to settle.
func settleSeparatedPlugin(int, string) (string, error) { return "", nil }
