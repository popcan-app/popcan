package objects

// SamePlace says that a bucket of one name is the same bucket in both: they are one storage, or have one address outside.
func SamePlace(a, b Storage) bool {
	return a.ID != "" && a.ID == b.ID || a.Kind == Outside && b.Kind == Outside && a.Address == b.Address
}
