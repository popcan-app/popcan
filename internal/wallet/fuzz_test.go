package wallet

import (
	"encoding/json"
	"testing"
)

func FuzzValidate(f *testing.F) {
	for _, seed := range []string{
		`{"key":"c","kind":"card","title":"Shop","number":"4006381333931","codeFormat":"ean13","data":{"logo":"asset:` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `"}}`,
		`{"key":"o","kind":"offer","title":"x","codeFormat":"code128","number":"é","data":{"image":"https://x"}}`,
		`{"kind":"promo","title":"10%","codeFormat":"upce","number":"0123456","data":{"details":"\u202e","stamps":[1,2]}}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var in Keyed
		if json.Unmarshal(raw, &in) != nil {
			return
		}
		c, err := normalize(in.WalletInput)
		if err != nil {
			return
		}
		if len(jsonOf(c.data)) > maxData {
			t.Fatal("data over its cap")
		}
		if c.format != "none" && c.number != "" && drawCode(c.format, c.number) == nil {
			t.Fatalf("a valid %s number does not draw", c.format)
		}
	})
}
