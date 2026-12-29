// The post block: the machine-readable part of a social post that an agent
// writes in the description of a sub-issue, plus the rules that decide where
// it is published.
//
// Agents write the post as a fenced ```json block so the flow does not have to
// understand free text:
//
//	{"legenda": "...", "publicar_em": "2026-12-22T09:00:00-03:00",
//	 "plataformas": ["facebook", "instagram"], "imagens": ["https://..."],
//	 "figma": ["https://www.figma.com/design/...?node-id=1-2"]}
//
// Images normally come from the attachments of the sub-issue (the art pasted by
// the designer); "imagens" only adds public URLs. "figma" lists the frame of
// each slide, from which the art is refreshed (see figma_sync.go).
package ext

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Social platforms.
const (
	PlatformFacebook  = "facebook"
	PlatformInstagram = "instagram"
)

// SocialPost is a parsed post block.
type SocialPost struct {
	Caption     string
	PublishAt   time.Time
	Platforms   []string
	ImageURLs   []string
	hasPlatform bool
	// figma is kept raw: a wrong value must not hide the post from the client,
	// only fail the sync that reads it.
	figma json.RawMessage
}

var jsonFence = regexp.MustCompile("(?s)```(?:json|JSON)?[ \t]*\r?\n(.*?)```")

// ParsePostBlock finds the first fenced JSON block in text that describes a post.
//
// Errors are written for the person who has to fix the issue (pt-BR). A block
// with neither "legenda" nor "publicar_em" is skipped, so the description may
// carry other JSON (for example the art brief).
func ParsePostBlock(text string) (SocialPost, error) {
	for _, m := range jsonFence.FindAllStringSubmatch(text, -1) {
		var raw struct {
			Caption   *string         `json:"legenda"`
			PublishAt *string         `json:"publicar_em"`
			Platforms []string        `json:"plataformas"`
			ImageURLs []string        `json:"imagens"`
			Figma     json.RawMessage `json:"figma"`
		}
		if json.Unmarshal([]byte(m[1]), &raw) != nil {
			continue
		}
		if raw.Caption == nil && raw.PublishAt == nil {
			continue
		}
		post := SocialPost{ImageURLs: raw.ImageURLs, figma: raw.Figma}
		if raw.Caption == nil || strings.TrimSpace(*raw.Caption) == "" {
			return post, errors.New(`o bloco do post não tem "legenda"`)
		}
		post.Caption = strings.TrimSpace(*raw.Caption)
		if raw.PublishAt == nil {
			return post, errors.New(`o bloco do post não tem "publicar_em"`)
		}
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(*raw.PublishAt))
		if err != nil {
			return post, fmt.Errorf(`"publicar_em" precisa estar no formato 2026-12-22T09:00:00-03:00 (recebi %q)`, *raw.PublishAt)
		}
		post.PublishAt = at.UTC()
		for _, p := range raw.Platforms {
			p = strings.ToLower(strings.TrimSpace(p))
			if p != PlatformFacebook && p != PlatformInstagram {
				return post, fmt.Errorf(`plataforma desconhecida %q: use "facebook" ou "instagram"`, p)
			}
			post.Platforms = append(post.Platforms, p)
			post.hasPlatform = true
		}
		for _, u := range raw.ImageURLs {
			if !strings.HasPrefix(u, "https://") {
				return post, fmt.Errorf(`a imagem %q precisa ser uma URL https pública`, u)
			}
		}
		return post, nil
	}
	return SocialPost{}, errors.New("a descrição não tem o bloco ```json do post (legenda e publicar_em)")
}

// PlatformsFor returns where the post goes: the platforms the block lists, or
// every platform the connection supports when it lists none. A listed platform
// the connection does not support is an error.
func (p SocialPost) PlatformsFor(hasInstagram bool) ([]string, error) {
	if !p.hasPlatform {
		if hasInstagram {
			return []string{PlatformFacebook, PlatformInstagram}, nil
		}
		return []string{PlatformFacebook}, nil
	}
	seen := map[string]bool{}
	var out []string
	for _, pl := range p.Platforms {
		if pl == PlatformInstagram && !hasInstagram {
			return nil, errors.New("a conexão escolhida não tem conta do Instagram")
		}
		if !seen[pl] {
			seen[pl] = true
			out = append(out, pl)
		}
	}
	return out, nil
}
