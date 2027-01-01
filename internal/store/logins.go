package store

// What good_at of people_logins says of a login Popcan gave somebody whose account in the app is not there.
const (
	LoginToMake = -1
	// LoginTaken: the app did not make it, and lets nobody in with its password. Somebody made one of this name by hand.
	LoginTaken = -2
)
