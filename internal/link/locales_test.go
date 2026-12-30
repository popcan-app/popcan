package link

import (
	"testing"

	"github.com/popcan-app/contracts/bundle"
)

func TestTextsFallBackLocaleByLocale(t *testing.T) {
	r := setup(t, true)
	b := sampleBundle(4)
	b.News = b.News[:1]
	b.News[0].Texts = map[string]bundle.NewsText{
		"en": {Title: "English", Body: "x"}, "pt": {Title: "Português", Body: "x"}, "pt-BR": {Title: "Brasil", Body: "x"},
		"zh": {Title: "简体", Body: "x"}, "zh-Hant": {Title: "繁體", Body: "x"}, "de_DE": {Title: "Deutsch", Body: "x"},
	}
	r.fetch.bundle = sealUnchecked(t, b)
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	for asked, want := range map[string]string{
		"pt-BR": "Brasil", "pt-br": "Brasil", "pt-PT": "Português", "zh-Hant-HK": "繁體", "zh-TW": "繁體", "zh-CN": "简体",
		"de-DE": "English", "de_DE": "English", "fr": "English", "": "English",
	} {
		if n := r.svc.News(t.Context(), asked, FilterAll); len(n.Items) != 1 || n.Items[0].Title != want {
			t.Errorf("%q: %+v", asked, n.Items)
		}
	}
	b.Version = 5
	delete(b.News[0].Texts, "en")
	r.fetch.bundle = sealUnchecked(t, b)
	if err := r.svc.Refresh(t.Context()); err == nil || r.svc.Status(t.Context()).BundleVersion != 4 {
		t.Fatalf("a bundle without English was taken: %v", err)
	}
}

func TestFieldsOfAProviderFallBackOneByOne(t *testing.T) {
	p := bundle.Provider{Slug: "zeta", Texts: map[string]bundle.ProviderText{
		"en": {Name: "Zeta", Description: "English", PromoTitle: "Free"}, "pt": {Description: "Português", PromoTitle: "Grátis"}, "pt-BR": {Name: "Zeta Nuvem"},
	}}
	got := rankProvider(p, "pt-BR", "", "").p
	if got.Name != "Zeta Nuvem" || got.Description != "Português" || got.PromoTitle != "Grátis" {
		t.Fatalf("%+v", got)
	}
}
