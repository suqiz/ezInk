//go:build !linux

package publish

// Other platforms use the existing durable copy path.
func cloneSnapshotFile(root, name, dest, digest string) bool { return false }
