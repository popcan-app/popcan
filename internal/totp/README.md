# totp

Time-based one-time codes (RFC 6238: HMAC-SHA1, 30-second steps, 6 digits) for Stash entries of kind `otp`. `ParseSecret` accepts a base32 seed (spaces, dashes, lower case and missing padding allowed) or an `otpauth://` URI and rejects seeds shorter than 80 bits or longer than 256 characters. `Code` takes the time from the caller (no clock inside) and returns the code and the start of its step. Pure; fuzzed; tested against the RFC vectors.
