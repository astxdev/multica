package client

import (
	"errors"
	"testing"
)

func TestProfileNormalize(t *testing.T) {
	p := Profile{Name: "  ACME ", Services: []string{"seo", "social_media", "seo"}, Brand: Brand{
		Palette: []Color{{Hex: "#a1b2c3"}}, Rules: []string{" sem emoji ", ""},
	}}
	if err := p.Normalize(); err != nil {
		t.Fatal(err)
	}
	if p.Name != "ACME" || len(p.Services) != 2 || p.Brand.Palette[0].Hex != "#A1B2C3" || len(p.Brand.Rules) != 1 {
		t.Fatalf("not normalized: %+v", p)
	}
	for name, bad := range map[string]Profile{
		"no name": {},
		"service": {Name: "a", Services: []string{"tv"}},
		"link":    {Name: "a", Brand: Brand{FigmaURL: "javascript:alert(1)"}},
		"color":   {Name: "a", Brand: Brand{Palette: []Color{{Hex: "red"}}}},
	} {
		if err := bad.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func TestMediaFolderNormalize(t *testing.T) {
	f := MediaFolder{Kind: "photo", Label: "Fotos", DriveFolderID: "https://drive.google.com/drive/folders/1AbcdefGhij_k?usp=sharing"}
	if err := f.Normalize(); err != nil || f.DriveFolderID != "1AbcdefGhij_k" {
		t.Fatalf("got %q %v", f.DriveFolderID, err)
	}
	evil := MediaFolder{Kind: "photo", Label: "x", DriveFolderID: "https://evil.example/drive/folders/1AbcdefGhij_k"}
	if err := evil.Normalize(); err == nil {
		t.Fatal("only Drive links are accepted")
	}
}

func TestCatalogItemAndFile(t *testing.T) {
	item := CatalogItem{Code: "S03", Name: "Frase", Format: "story", FigmaNodeID: "3:2"}
	if err := item.Normalize(); err != nil {
		t.Fatal(err)
	}
	item.FigmaNodeID = "3-2"
	if err := item.Normalize(); err == nil {
		t.Fatal("node id must use a colon")
	}
	logo := File{Category: "logo", Variant: "white", Name: "logo.svg", FontWeight: 400}
	if err := logo.Normalize(); err != nil || logo.FontWeight != 0 {
		t.Fatalf("%+v %v", logo, err)
	}
	if err := (&File{Category: "font", Name: "../x.ttf"}).Normalize(); err == nil {
		t.Fatal("path separators must be refused")
	}
}
