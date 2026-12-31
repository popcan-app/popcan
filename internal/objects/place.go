package objects

// SamePlace says that a bucket name means the same bucket in both: it is one storage, or two outside at one address, whatever
// their keys are.
func SamePlace(a, b Storage) bool {
	return a.ID != "" && a.ID == b.ID || a.Kind == Outside && b.Kind == Outside && a.Address != "" && a.Address == b.Address
}
