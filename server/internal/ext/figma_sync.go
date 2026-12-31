// Keeps the art of a post equal to its Figma frames. The post block lists one
// frame link per slide in "figma"; before a link goes to the client the frames
// are exported and, when they differ from the current art, delivered on the
// issue as a new version. See issueMedia for how a delivery becomes the art.
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/errgroup"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	// figmaSyncTimeout bounds one sync: the flow executor waits for it.
	figmaSyncTimeout = 4 * time.Minute
	// framesPerRender and parallelRenders split a large export. Figma renders
	// every requested frame before answering, and some forty in one call took
	// more than a minute. The endpoint only allows 10 to 20 calls a minute, so
	// the chunks cannot be small either.
	framesPerRender = 8
	parallelRenders = 4
)

// ArtFile is one exported slide.
type ArtFile struct {
	Name string
	Data []byte
}

// ArtSync brings the art of posts up to date with their Figma frames.
type ArtSync struct {
	DB    db.DBTX
	Figma *Figma
	// Media reads the bytes and name of an attachment.
	Media func(ctx context.Context, attachmentID string) ([]byte, string, error)
	// Deliver puts the files on the issue, in order, as a comment of author and
	// records it with RecordArtExport. Injected: this package has no storage.
	Deliver func(ctx context.Context, ws, issue, author pgtype.UUID, files []ArtFile) error
}

// ArtResult is what the sync found for one post.
type ArtResult struct {
	Issue pgtype.UUID
	// Frames is the number of Figma links used; 0 when the post was left alone.
	Frames int
	// Skipped says why the post was left alone, in pt-BR.
	Skipped string
	Changed bool
}

// RecordArtExport makes the images of a comment count as a delivery of the post.
func RecordArtExport(ctx context.Context, q db.DBTX, ws, issue, comment pgtype.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO ext_figma_export (comment_id, workspace_id, issue_id) VALUES ($1, $2, $3)`, comment, ws, issue)
	return err
}

// frames parses the "figma" field of the post block: one link per slide.
func (p SocialPost) frames() ([]figmaFrame, error) {
	if len(p.figma) == 0 || string(p.figma) == "null" {
		return nil, nil
	}
	var links []string
	if err := json.Unmarshal(p.figma, &links); err != nil {
		return nil, userErrorf(`"figma" precisa ser uma lista de links, um por slide`)
	}
	if len(links) > maxCarouselItems {
		return nil, userErrorf(`"figma" tem %d links e o máximo é %d`, len(links), maxCarouselItems)
	}
	out := make([]figmaFrame, len(links))
	for i, link := range links {
		frame, err := parseFigmaFrame(link)
		if err != nil {
			return nil, err
		}
		out[i] = frame
	}
	return out, nil
}

// artPlan is a post with frames to compare against its current art.
type artPlan struct {
	result  int // index in the results
	issue   pgtype.UUID
	frames  []figmaFrame
	current []socialMedia
}

// Sync exports the frames of the posts and delivers the ones whose art differs.
// author signs the delivery comment. Nothing is delivered unless every file
// renders, so the client never gets a half-updated batch. A userError explains
// what to fix; any other error is infrastructure.
func (s *ArtSync) Sync(ctx context.Context, ws, author pgtype.UUID, issues []pgtype.UUID) ([]ArtResult, error) {
	ctx, cancel := context.WithTimeout(ctx, figmaSyncTimeout)
	defer cancel()

	results := make([]ArtResult, len(issues))
	var plans []artPlan
	nodes := map[string][]string{} // file -> node ids, so each file is one API call
	var files []string
	for i, issue := range issues {
		results[i].Issue = issue
		var title, description string
		err := s.DB.QueryRow(ctx, `SELECT title, COALESCE(description, '') FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).Scan(&title, &description)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, userErrorf("issue não encontrada")
		}
		if err != nil {
			return nil, fmt.Errorf("read post: %w", err)
		}
		block, err := ParsePostBlock(description)
		if err != nil {
			results[i].Skipped = err.Error()
			continue
		}
		frames, err := block.frames()
		if err != nil {
			return nil, userErrorf("%q: %s", title, err.Error())
		}
		if len(frames) == 0 {
			results[i].Skipped = `o bloco do post não tem os links do Figma ("figma")`
			continue
		}
		current, err := issueMedia(ctx, s.DB, ws, issue)
		if err != nil {
			return nil, fmt.Errorf("read art: %w", err)
		}
		if _, reel := reelVideo(current); reel {
			results[i].Skipped = "este post é um reel: o vídeo não vem do Figma"
			continue
		}
		for _, f := range frames {
			if nodes[f.file] == nil {
				files = append(files, f.file)
			}
			nodes[f.file] = append(nodes[f.file], f.node)
		}
		plans = append(plans, artPlan{result: i, issue: issue, frames: frames, current: current})
	}
	if len(plans) == 0 {
		return results, nil
	}

	token, err := s.token(ctx, ws)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	rendered, err := s.renderAll(ctx, token, files, nodes)
	if err != nil {
		return nil, err
	}
	slog.Info("figma: exported", "frames", len(rendered), "took", time.Since(started).Round(time.Second))

	for _, p := range plans {
		art := make([]ArtFile, len(p.frames))
		for i, f := range p.frames {
			art[i] = ArtFile{Name: fmt.Sprintf("figma-%02d.png", i+1), Data: rendered[f]}
		}
		results[p.result].Frames = len(art)
		if s.sameArt(ctx, p.current, art) {
			continue
		}
		if err := s.Deliver(ctx, ws, p.issue, author, art); err != nil {
			return nil, fmt.Errorf("deliver art: %w", err)
		}
		results[p.result].Changed = true
	}
	return results, nil
}

// renderAll exports the frames of every file, a few calls at a time. The first
// failure cancels the others.
func (s *ArtSync) renderAll(ctx context.Context, token string, files []string, nodes map[string][]string) (map[figmaFrame][]byte, error) {
	var mu sync.Mutex
	rendered := map[figmaFrame][]byte{}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(parallelRenders)
	for _, file := range files {
		for chunk := range slices.Chunk(nodes[file], framesPerRender) {
			group.Go(func() error {
				images, err := s.Figma.render(ctx, token, file, chunk)
				if err != nil {
					return err
				}
				mu.Lock()
				defer mu.Unlock()
				for node, data := range images {
					rendered[figmaFrame{file, node}] = data
				}
				return nil
			})
		}
	}
	return rendered, group.Wait()
}

// sameArt reports whether the current art already shows these images. It
// compares pixels, so the same frame exported by another tool is not a new
// version, which would void the client's approval.
func (s *ArtSync) sameArt(ctx context.Context, current []socialMedia, art []ArtFile) bool {
	if len(current) != len(art) {
		return false
	}
	for i, m := range current {
		data, _, err := s.Media(ctx, m.AttachmentID)
		if err != nil || !samePixels(data, art[i].Data) {
			return false
		}
	}
	return true
}

func samePixels(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	pa, oka := pixels(a)
	pb, okb := pixels(b)
	return oka && okb && pa.Rect == pb.Rect && bytes.Equal(pa.Pix, pb.Pix)
}

func pixels(data []byte) (*image.NRGBA, bool) {
	// The size is checked before decoding, which allocates the whole picture.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	out := image.NewNRGBA(img.Bounds())
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out, true
}

// token opens the workspace's Figma token.
func (s *ArtSync) token(ctx context.Context, ws pgtype.UUID) (string, error) {
	var sealed []byte
	err := s.DB.QueryRow(ctx, `SELECT token_enc FROM ext_figma_account WHERE workspace_id = $1`, ws).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", userErrorf("cadastre o token do Figma em Configurações > Redes sociais")
	}
	if err != nil {
		return "", fmt.Errorf("read figma token: %w", err)
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		return "", userError{err.Error()}
	}
	token, err := box.Open(sealed)
	if err != nil {
		return "", userError{err.Error()}
	}
	return token, nil
}
