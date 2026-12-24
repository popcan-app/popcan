package mcpclient

// offlineParams are what some providers want in the authorization request before they give a refresh token. OAuth has no
// general way to ask, and a provider may refuse a parameter it does not know, so only these issuers get one. Consent is
// asked for each time where a second sign-in would otherwise bring no refresh token.
//
//   - Google: https://developers.google.com/identity/protocols/oauth2/web-server
//   - Zoho: https://www.zoho.com/accounts/protocol/oauth/web-apps/authorization.html, one issuer for each data center
//   - Dropbox: https://dropbox.tech/developers/using-oauth-2-0-with-offline-access
var offlineParams = func() map[string][][2]string {
	consent := [][2]string{{"access_type", "offline"}, {"prompt", "consent"}}
	out := map[string][][2]string{
		"https://accounts.google.com": consent,
		"https://www.dropbox.com":     {{"token_access_type", "offline"}},
	}
	for _, at := range []string{"zoho.com", "zoho.eu", "zoho.in", "zoho.com.au", "zoho.jp", "zoho.sa", "zoho.uk", "zohocloud.ca"} {
		out["https://accounts."+at] = consent
	}
	return out
}()
