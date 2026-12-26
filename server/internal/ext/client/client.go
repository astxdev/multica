// Package client holds the rules of the agency's client record: brand, media
// folders, brand files and the editorial catalog. It has no database, HTTP or
// storage code; the ext package adapts those around it.
package client

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrInvalid wraps every validation failure; its message is shown to the user.
var ErrInvalid = errors.New("dados inválidos")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Services an agency client can buy.
var Services = []string{"social_media", "seo", "branding", "website"}

// Limits mirrored from the ASTX platform, so imported records stay valid.
const (
	maxNameLength     = 120
	maxStyleLength    = 8000
	MaxFoldersPerKind = 10
	MaxFileBytes      = 25 << 20
	MaxPreviewBytes   = 4 << 20
	maxCatalogNameLen = 80
	maxRules          = 30
	maxRuleLength     = 200
	maxPaletteColors  = 12
)

var (
	catalogCode  = regexp.MustCompile(`^[A-Z][A-Z0-9-]{1,15}$`)
	figmaNodeID  = regexp.MustCompile(`^[0-9]{1,10}:[0-9]{1,10}$`)
	driveID      = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)
	drivePathID  = regexp.MustCompile(`/folders/([A-Za-z0-9_-]{10,100})`)
	hexColor     = regexp.MustCompile(`^#[0-9A-F]{6}$`)
	catalogKinds = []string{"story", "feed", "carousel", "reels", "photo"}
)

// Color is one entry of the brand palette.
type Color struct {
	Hex  string `json:"hex"`
	Role string `json:"role"`
	Name string `json:"name"`
}

// Brand is the durable identity the agents must follow.
type Brand struct {
	Segment  string   `json:"segment"`
	Site     string   `json:"site"`
	Tagline  string   `json:"tagline"`
	Palette  []Color  `json:"palette"`
	Fonts    string   `json:"fonts"`
	Voice    string   `json:"voice"`
	Rules    []string `json:"rules"`
	FigmaURL string   `json:"figma_url"`
	// FigmaPage is the page of the Figma file that holds the catalog.
	FigmaPage string `json:"figma_page"`
}

// Profile is the client record itself.
type Profile struct {
	Name     string   `json:"name"`
	Document string   `json:"document"`
	Services []string `json:"services"`
	Brand    Brand    `json:"brand"`
	// CatalogStyle is the agency's description of the visual style.
	CatalogStyle string `json:"catalog_style"`
}

// Normalize trims the profile and validates it.
func (p *Profile) Normalize() error {
	p.Name, p.Document, p.CatalogStyle = strings.TrimSpace(p.Name), strings.TrimSpace(p.Document), strings.TrimSpace(p.CatalogStyle)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxNameLength {
		return invalid("o nome é obrigatório e tem até %d caracteres", maxNameLength)
	}
	if utf8.RuneCountInString(p.CatalogStyle) > maxStyleLength {
		return invalid("o estilo tem até %d caracteres", maxStyleLength)
	}
	if p.Services == nil {
		p.Services = []string{}
	}
	for _, s := range p.Services {
		if !slices.Contains(Services, s) {
			return invalid("serviço desconhecido: %s", s)
		}
	}
	slices.Sort(p.Services)
	p.Services = slices.Compact(p.Services)
	return p.Brand.normalize()
}

func (b *Brand) normalize() error {
	for _, f := range []*string{&b.Segment, &b.Site, &b.Tagline, &b.Fonts, &b.Voice, &b.FigmaURL, &b.FigmaPage} {
		*f = strings.TrimSpace(*f)
		if utf8.RuneCountInString(*f) > maxStyleLength {
			return invalid("texto da marca longo demais")
		}
	}
	for _, link := range []string{b.Site, b.FigmaURL} {
		if link == "" {
			continue
		}
		if u, err := url.Parse(link); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return invalid("link inválido: %s", link)
		}
	}
	if len(b.Palette) > maxPaletteColors {
		return invalid("a paleta tem até %d cores", maxPaletteColors)
	}
	for i := range b.Palette {
		b.Palette[i].Hex = strings.ToUpper(strings.TrimSpace(b.Palette[i].Hex))
		if !hexColor.MatchString(b.Palette[i].Hex) {
			return invalid("cor no formato #RRGGBB")
		}
	}
	rules := []string{}
	for _, r := range b.Rules {
		if r = strings.TrimSpace(r); r == "" {
			continue
		} else if utf8.RuneCountInString(r) > maxRuleLength {
			return invalid("cada regra tem até %d caracteres", maxRuleLength)
		}
		rules = append(rules, r)
	}
	if len(rules) > maxRules {
		return invalid("no máximo %d regras", maxRules)
	}
	b.Rules = rules
	if b.Palette == nil {
		b.Palette = []Color{}
	}
	return nil
}

// MediaFolder is a Drive folder with the client's own photos or videos.
type MediaFolder struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	DriveFolderID string `json:"drive_folder_id"`
	Label         string `json:"label"`
}

// Normalize accepts a Drive folder link or its ID.
func (f *MediaFolder) Normalize() error {
	f.Label = strings.TrimSpace(f.Label)
	raw := strings.TrimSpace(f.DriveFolderID)
	if u, err := url.Parse(raw); err == nil && u.Scheme == "https" && u.Host == "drive.google.com" {
		if m := drivePathID.FindStringSubmatch(u.Path); m != nil {
			raw = m[1]
		}
	}
	f.DriveFolderID = raw
	switch {
	case f.Kind != "photo" && f.Kind != "video":
		return invalid("o tipo da pasta é photo ou video")
	case !driveID.MatchString(raw):
		return invalid("cole o link de uma pasta do Google Drive")
	case f.Label == "" || utf8.RuneCountInString(f.Label) > maxCatalogNameLen:
		return invalid("dê um nome à pasta (até %d caracteres)", maxCatalogNameLen)
	}
	return nil
}

// CatalogItem is one approved model of the editorial catalog.
type CatalogItem struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Format      string `json:"format"`
	FigmaNodeID string `json:"figma_node_id"`
}

// Normalize validates a model as the agents register it.
func (c *CatalogItem) Normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	switch {
	case !ValidCatalogCode(c.Code):
		return invalid("código inválido (ex.: S03)")
	case c.Name == "" || utf8.RuneCountInString(c.Name) > maxCatalogNameLen:
		return invalid("nome do modelo de 1 a %d caracteres", maxCatalogNameLen)
	case !slices.Contains(catalogKinds, c.Format):
		return invalid("formato desconhecido: %s", c.Format)
	case !figmaNodeID.MatchString(c.FigmaNodeID):
		return invalid("id do frame inválido (ex.: 3:2)")
	}
	return nil
}

// ValidCatalogCode reports whether code can name a catalog model.
func ValidCatalogCode(code string) bool { return catalogCode.MatchString(code) }

// File is a logo, font, graphic element, manual or visual reference of the brand.
type File struct {
	Category string `json:"category"`
	// Variant applies to logos only: color, black or white.
	Variant    string `json:"variant"`
	Name       string `json:"name"`
	FontFamily string `json:"font_family"`
	FontWeight int    `json:"font_weight"`
	FontItalic bool   `json:"font_italic"`
}

// Normalize validates the metadata of an uploaded brand file.
func (f *File) Normalize() error {
	f.Name, f.FontFamily = strings.TrimSpace(f.Name), strings.TrimSpace(f.FontFamily)
	if !slices.Contains([]string{"logo", "font", "graphic", "manual", "reference"}, f.Category) {
		return invalid("categoria desconhecida")
	}
	if f.Category != "logo" {
		f.Variant = ""
	} else if !slices.Contains([]string{"color", "black", "white"}, f.Variant) {
		return invalid("o logotipo é color, black ou white")
	}
	if f.Category != "font" {
		f.FontFamily, f.FontWeight, f.FontItalic = "", 0, false
	} else if f.FontWeight != 0 && (f.FontWeight < 100 || f.FontWeight > 900) {
		return invalid("peso da fonte de 100 a 900")
	}
	if f.Name == "" || utf8.RuneCountInString(f.Name) > maxNameLength || strings.ContainsAny(f.Name, `/\`) {
		return invalid("nome de arquivo inválido")
	}
	return nil
}
