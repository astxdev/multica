// Figma REST client: turns the frame links of a post into PNG files. It only
// reads, with a personal access token that needs the file_content:read scope.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	figmaAPI = "https://api.figma.com"
	// maxFigmaImage matches what SocialMediaData is willing to read back.
	maxFigmaImage = 20 << 20
)

// Figma renders frames through the REST API.
type Figma struct {
	BaseURL string
	Client  *http.Client
}

// NewFigma is the production client. One export call may wait for Figma to
// render several frames while other calls run.
func NewFigma() *Figma {
	return &Figma{BaseURL: figmaAPI, Client: &http.Client{Timeout: 2 * time.Minute}}
}

// userError is a problem the person can fix; its text is shown to them (pt-BR).
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

func userErrorf(format string, args ...any) error {
	return userError{fmt.Sprintf(format, args...)}
}

// userMessage returns the text of a userError, or "" for any other error.
func userMessage(err error) string {
	var ue userError
	if errors.As(err, &ue) {
		return ue.msg
	}
	return ""
}

// figmaFrame is one frame of a file.
type figmaFrame struct{ file, node string }

var (
	figmaKey  = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	figmaNode = regexp.MustCompile(`^I?[0-9]+:[0-9]+(;[0-9]+:[0-9]+)*$`)
)

// parseFigmaFrame reads the "copy link to selection" address of a frame:
// https://www.figma.com/design/<file>/<name>?node-id=<a>-<b>. A link to a
// branch renders the branch.
func parseFigmaFrame(link string) (figmaFrame, error) {
	invalid := userErrorf("link do Figma inválido: %q (use \"Copiar link da seleção\" no frame)", link)
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || (u.Host != "figma.com" && u.Host != "www.figma.com") {
		return figmaFrame{}, invalid
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || (parts[0] != "design" && parts[0] != "file") {
		return figmaFrame{}, invalid
	}
	key := parts[1]
	if len(parts) >= 4 && parts[2] == "branch" {
		key = parts[3]
	}
	node := strings.ReplaceAll(u.Query().Get("node-id"), "-", ":")
	if !figmaKey.MatchString(key) || !figmaNode.MatchString(node) {
		return figmaFrame{}, invalid
	}
	return figmaFrame{file: key, node: node}, nil
}

// render exports the nodes of one file as 1x PNG, keyed by node id. Every
// failure is a userError: retrying on its own would only hit the rate limit.
func (f *Figma) render(ctx context.Context, token, file string, nodes []string) (map[string][]byte, error) {
	query := url.Values{"ids": {strings.Join(nodes, ",")}, "format": {"png"}, "scale": {"1"}}
	body, err := f.get(ctx, f.BaseURL+"/v1/images/"+url.PathEscape(file)+"?"+query.Encode(), token)
	if err != nil {
		return nil, err
	}
	var out struct {
		Images map[string]string `json:"images"` // null becomes ""
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, userErrorf("o Figma respondeu algo inesperado; tente de novo")
	}
	images := make(map[string][]byte, len(nodes))
	for _, node := range nodes {
		address := out.Images[node]
		if address == "" {
			return nil, userErrorf("o frame %s não foi encontrado no arquivo do Figma: atualize o link no post", node)
		}
		// The address is a signed link to Figma's storage: no token goes there.
		if images[node], err = f.get(ctx, address, ""); err != nil {
			return nil, err
		}
	}
	return images, nil
}

func (f *Figma) get(ctx context.Context, address, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, userErrorf("o Figma devolveu um endereço inválido")
	}
	if token != "" {
		req.Header.Set("X-Figma-Token", token)
	}
	res, err := f.Client.Do(req)
	if err != nil {
		return nil, userErrorf("não foi possível falar com o Figma; tente de novo")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, userErrorf("o Figma recusou o acesso: confira se o token é válido, tem o escopo file_content:read e enxerga o arquivo")
	case res.StatusCode == http.StatusNotFound:
		return nil, userErrorf("arquivo do Figma não encontrado: confira o link no post")
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, userErrorf("o Figma limitou as chamadas; espere alguns minutos e tente de novo")
	case res.StatusCode != http.StatusOK:
		return nil, userErrorf("o Figma respondeu com erro %d; tente de novo", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFigmaImage+1))
	if err != nil {
		return nil, userErrorf("a resposta do Figma foi interrompida; tente de novo")
	}
	if len(data) > maxFigmaImage {
		return nil, userErrorf("a imagem exportada pelo Figma passa de 20 MB")
	}
	return data, nil
}
