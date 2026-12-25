// The public page a client uses to answer an approval link. It is rendered by
// the server without JavaScript. Opening it decides nothing (link previewers
// fetch URLs); only the form submission does.
package ext

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata" // the runtime image may not ship zone files
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

const maxFeedbackRunes = 2000

// ClientDecision is what the client answered, for the issue timeline.
type ClientDecision struct {
	WorkspaceID, IssueID, RequestedBy pgtype.UUID
	ContactName, Feedback             string
	Approved                          bool
}

// ApprovalPage serves /api/ext-approval/{token}. The token is the only
// credential.
type ApprovalPage struct {
	DB    db.DBTX
	Flags *featureflag.Service
	// MediaPath returns a signed, same-origin URL for an attachment.
	MediaPath func(attachmentID string) string
	// OnDecision records the answer on the issue. Optional.
	OnDecision func(context.Context, ClientDecision) error
}

// Mount registers the public routes.
func (p *ApprovalPage) Mount(r chi.Router) {
	r.Get("/api/ext-approval/{token}", p.show)
	r.Post("/api/ext-approval/{token}", p.decide)
}

type approvalRecord struct {
	id, ws, issue, createdBy         pgtype.UUID
	contactName, status, contentHash string
	expiresAt                        time.Time
	title, issueStatus, description  string
}

type approvalView struct {
	Message, Error       string
	Form                 bool
	Name, Title, Caption string
	When, Networks, Hash string
	Images               []string
}

var approvalTemplate = template.Must(template.New("approval").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Aprovação de post</title>
<style>
body{font-family:system-ui,sans-serif;margin:0;background:#f4f4f5;color:#18181b}
main{max-width:520px;margin:0 auto;padding:16px}
img{display:block;width:100%;border-radius:8px;margin-bottom:8px}
.caption{white-space:pre-wrap;overflow-wrap:anywhere;background:#fff;padding:12px;border-radius:8px}
button{width:100%;padding:14px;border:0;border-radius:8px;font-size:16px;margin-top:8px}
.ok{background:#15803d;color:#fff}.no{background:#e4e4e7}
textarea{width:100%;box-sizing:border-box;min-height:90px;font:inherit;padding:8px;margin-top:24px}
.error{background:#fee2e2;padding:12px;border-radius:8px}
</style></head><body><main>
{{if .Message}}<h1>{{.Message}}</h1>{{end}}
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
{{if .Form}}
<h1>{{.Title}}</h1>
<p>{{if .Name}}Olá, {{.Name}}. {{end}}Publicação prevista para {{.When}} no {{.Networks}}.</p>
{{range .Images}}<img src="{{.}}" alt="Arte do post">{{end}}
<p class="caption">{{.Caption}}</p>
<form method="post">
<input type="hidden" name="content" value="{{.Hash}}">
<button class="ok" name="decision" value="approve">Aprovar</button>
<textarea name="feedback" maxlength="2000" aria-label="O que precisa mudar" placeholder="Se precisar de ajuste, escreva aqui o que mudar"></textarea>
<button class="no" name="decision" value="changes">Pedir ajuste</button>
</form>
{{end}}
</main></body></html>`))

func (p *ApprovalPage) render(w http.ResponseWriter, status int, v approvalView) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' https: http:; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if err := approvalTemplate.Execute(w, v); err != nil {
		slog.Warn("client approval: render failed", "error", err)
	}
}

// load finds the link and checks it can still be answered. When it cannot, the
// response has already been written and ok is false.
func (p *ApprovalPage) load(w http.ResponseWriter, r *http.Request) (rec approvalRecord, content postContent, ok bool) {
	gone := func(status int, msg string) {
		p.render(w, status, approvalView{Message: msg})
	}
	if !enabled(r.Context(), p.Flags, FlagClientApproval) {
		gone(http.StatusNotFound, "Link não encontrado")
		return
	}
	err := p.DB.QueryRow(r.Context(), `
		SELECT a.id, a.workspace_id, a.issue_id, a.created_by, a.contact_name, a.status, a.content_hash, a.expires_at,
		       i.title, i.status, COALESCE(i.description, '')
		FROM ext_client_approval a JOIN issue i ON i.id = a.issue_id AND i.workspace_id = a.workspace_id
		WHERE a.token_hash = $1`, tokenHash(chi.URLParam(r, "token"))).
		Scan(&rec.id, &rec.ws, &rec.issue, &rec.createdBy, &rec.contactName, &rec.status, &rec.contentHash, &rec.expiresAt,
			&rec.title, &rec.issueStatus, &rec.description)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		gone(http.StatusNotFound, "Link não encontrado")
	case err != nil:
		slog.Error("client approval: load failed", "error", err)
		gone(http.StatusInternalServerError, "Não foi possível abrir agora. Tente de novo em instantes.")
	case rec.status == approvalApproved:
		gone(http.StatusOK, "Este post já foi aprovado. Obrigado!")
	case rec.status == approvalChanges:
		gone(http.StatusOK, "Seu pedido de ajuste já foi recebido.")
	case rec.status != approvalPending || rec.issueStatus == "cancelled" || time.Now().After(rec.expiresAt):
		gone(http.StatusGone, "Este link não vale mais. Peça um novo à agência.")
	default:
		block, perr := ParsePostBlock(rec.description)
		if perr == nil {
			content, err = buildContent(r.Context(), p.DB, rec.ws, rec.issue, block)
		}
		switch {
		case err != nil:
			slog.Error("client approval: media failed", "error", err)
			gone(http.StatusInternalServerError, "Não foi possível abrir agora. Tente de novo em instantes.")
		case perr != nil || content.hash() != rec.contentHash:
			gone(http.StatusGone, "O post foi alterado depois do envio. Peça um novo link à agência.")
		default:
			return rec, content, true
		}
	}
	return
}

func (p *ApprovalPage) view(rec approvalRecord, c postContent) approvalView {
	when := c.Post.PublishAt
	if loc, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		when = when.In(loc)
	}
	names := map[string]string{PlatformFacebook: "Facebook", PlatformInstagram: "Instagram"}
	networks := []string{}
	for _, pl := range c.Post.Platforms {
		networks = append(networks, names[pl])
	}
	if len(networks) == 0 {
		networks = []string{"Instagram", "Facebook"}
	}
	v := approvalView{
		Form: true, Name: rec.contactName, Title: rec.title, Caption: c.Post.Caption,
		When: when.Format("02/01/2006 às 15:04"), Networks: strings.Join(networks, " e "), Hash: rec.contentHash,
	}
	for _, m := range c.Media {
		src := m.URL
		if src == "" && p.MediaPath != nil {
			src = p.MediaPath(m.AttachmentID)
		}
		v.Images = append(v.Images, src)
	}
	return v
}

func (p *ApprovalPage) show(w http.ResponseWriter, r *http.Request) {
	rec, content, ok := p.load(w, r)
	if !ok {
		return
	}
	p.render(w, http.StatusOK, p.view(rec, content))
}

func (p *ApprovalPage) decide(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<15)
	if err := r.ParseForm(); err != nil {
		p.render(w, http.StatusBadRequest, approvalView{Message: "Não entendemos o envio. Abra o link de novo."})
		return
	}
	rec, content, ok := p.load(w, r)
	if !ok {
		return
	}
	fail := func(msg string) {
		v := p.view(rec, content)
		v.Error = msg
		p.render(w, http.StatusUnprocessableEntity, v)
	}
	// The form carries the hash of what was on screen.
	if r.PostFormValue("content") != rec.contentHash {
		fail("Confira o post abaixo e responda de novo.")
		return
	}
	status, feedback := approvalApproved, ""
	switch r.PostFormValue("decision") {
	case "approve":
	case "changes":
		status, feedback = approvalChanges, strings.TrimSpace(r.PostFormValue("feedback"))
		if feedback == "" {
			fail("Escreva o que precisa mudar.")
			return
		}
		if utf8.RuneCountInString(feedback) > maxFeedbackRunes {
			fail("O texto está muito longo.")
			return
		}
	default:
		fail("Escolha aprovar ou pedir ajuste.")
		return
	}
	tag, err := p.DB.Exec(r.Context(), `UPDATE ext_client_approval SET status = $2, feedback = $3, decided_at = now()
		WHERE id = $1 AND status = 'pending' AND expires_at > now()`, rec.id, status, feedback)
	if err != nil {
		slog.Error("client approval: decision failed", "error", err)
		fail("Não foi possível registrar. Tente de novo.")
		return
	}
	if tag.RowsAffected() == 0 {
		p.render(w, http.StatusGone, approvalView{Message: "Este link já foi respondido ou não vale mais."})
		return
	}
	if p.OnDecision != nil {
		// The answer is already saved; a failed comment must not ask the client again.
		if err := p.OnDecision(r.Context(), ClientDecision{
			WorkspaceID: rec.ws, IssueID: rec.issue, RequestedBy: rec.createdBy,
			ContactName: rec.contactName, Feedback: feedback, Approved: status == approvalApproved,
		}); err != nil {
			slog.Error("client approval: could not comment on the issue", "error", err)
		}
	}
	msg := "Post aprovado. Obrigado!"
	if status == approvalChanges {
		msg = "Pedido de ajuste enviado. Obrigado!"
	}
	p.render(w, http.StatusOK, approvalView{Message: msg})
}
