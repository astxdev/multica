// The public page a client uses to answer an approval link, of one post or of
// several. It is rendered by the server without JavaScript, so it works inside
// any messaging app's browser. Opening it decides nothing (link previewers
// fetch URLs); only a form submission does.
package ext

import (
	"context"
	"embed"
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

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

const maxFeedbackRunes = 2000

// Brand files of the page. The fonts are under the SIL Open Font License, whose
// text sits next to them.
//
//go:embed approval_assets
var approvalAssets embed.FS

// ClientAnswer is one of the three things a client can say about a post.
type ClientAnswer string

const (
	// AnswerApproved publishes the post exactly as shown.
	AnswerApproved ClientAnswer = approvalApproved
	// AnswerChanges keeps the post but asks for adjustments.
	AnswerChanges ClientAnswer = approvalChanges
	// AnswerRejected drops the post: it is neither adjusted nor published.
	AnswerRejected ClientAnswer = approvalRejected
)

// ClientDecision is what the client answered, for the issue timeline.
type ClientDecision struct {
	WorkspaceID, IssueID, RequestedBy pgtype.UUID
	ContactName, Feedback             string
	Answer                            ClientAnswer
	// AlreadyOnNetwork marks a rejected post that Meta already holds or
	// published, which only a person can remove.
	AlreadyOnNetwork bool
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
	r.Get("/api/ext-approval-assets/{name}", serveApprovalFont)
}

func serveApprovalFont(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	data, err := approvalAssets.ReadFile("approval_assets/" + name)
	if err != nil || !strings.HasSuffix(name, ".woff2") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(data)
}

// States of a post on the page.
const (
	cardOpen     = "open"
	cardApproved = "approved"
	cardChanges  = "changes"
	cardRejected = "rejected"
	cardGone     = "gone"
)

// approvalCard is one post of a link.
type approvalCard struct {
	ID, Title, Caption, When, Networks, Hash string
	Images                                   []string
	Video                                    string
	State, Note, Feedback, Error             string
	Number, Total                            int
	// Next is the anchor the page scrolls to after answering this post.
	Next string

	ws, issue, createdBy pgtype.UUID
	row                  pgtype.UUID
	contactName          string
}

type approvalView struct {
	// Message replaces the posts, when there is nothing to show.
	Message, Flash        string
	Name                  string
	Cards                 []*approvalCard
	Total, Answered, Open int
	Percent               int
	Logo                  template.HTML
}

var approvalTemplate = template.Must(template.New("approval").Funcs(template.FuncMap{
	"inc": func(i int) int { return i + 1 },
}).Parse(`<!doctype html>
<html lang="pt-BR"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="theme-color" content="#192741">
<meta name="robots" content="noindex,nofollow">
<title>ASTX · Aprovação de conteúdo</title>
<style>
@font-face{font-family:Archivo;src:url(/api/ext-approval-assets/archivo.woff2) format("woff2");font-weight:100 900;font-display:swap}
@font-face{font-family:Plex;src:url(/api/ext-approval-assets/plexmono-400.woff2) format("woff2");font-weight:400;font-display:swap}
@font-face{font-family:Plex;src:url(/api/ext-approval-assets/plexmono-500.woff2) format("woff2");font-weight:500;font-display:swap}
:root{--navy:#192741;--paper:#F5F3F2;--line:rgba(25,39,65,.16);--soft:rgba(25,39,65,.66);--ok:#1F7A4D;--warn:#9A5B00;--bad:#A3231B}
*{box-sizing:border-box}
html{scroll-behavior:smooth;-webkit-text-size-adjust:100%}
body{margin:0;background:var(--paper);color:var(--navy);font:16px/1.55 Archivo,system-ui,sans-serif}
.mono{font-family:Plex,ui-monospace,monospace;text-transform:uppercase;letter-spacing:.07em;font-size:.72rem}
.wrap{max-width:34rem;margin:0 auto;padding:0 1rem}
header{background:var(--navy) linear-gradient(rgba(245,243,242,.07) 1px,transparent 1px) 0 0/100% 2.5rem;color:var(--paper);padding:max(1.1rem,env(safe-area-inset-top)) 0 1.75rem}
header .top{display:flex;justify-content:space-between;align-items:center;gap:1rem}
header svg{width:5.5rem;height:auto;display:block}
header h1{font-size:clamp(1.9rem,8.5vw,2.6rem);line-height:1.04;letter-spacing:-.025em;font-weight:600;margin:1.5rem 0 .6rem}
header p{margin:0;opacity:.82}
.progress{position:sticky;top:0;z-index:5;background:rgba(245,243,242,.96);border-bottom:1px solid var(--line);padding:.7rem 0}
.progress .row{display:flex;justify-content:space-between;gap:1rem}
.bar{height:4px;background:var(--line);margin-top:.5rem}
.bar i{display:block;height:100%;background:var(--navy)}
main{padding:1.25rem 0 calc(2.5rem + env(safe-area-inset-bottom))}
article{background:#fff;border:1px solid var(--line);margin:0 0 1.5rem;scroll-margin-top:4.5rem}
article .head{padding:1rem 1rem .85rem}
article h2{font-size:1.2rem;line-height:1.25;font-weight:600;letter-spacing:-.01em;margin:.35rem 0 0;overflow-wrap:anywhere}
.meta{color:var(--soft)}
.reel{display:block;width:100%;max-height:75vh;background:#0f182b}
.art{display:flex;overflow-x:auto;scroll-snap-type:x mandatory;background:#0f182b;-webkit-overflow-scrolling:touch}
.art figure{flex:0 0 100%;margin:0;scroll-snap-align:center;position:relative;display:flex;align-items:center}
.art img{display:block;width:100%;height:auto}
.art figcaption{position:absolute;right:.6rem;top:.6rem;background:rgba(25,39,65,.85);color:var(--paper);padding:.2rem .55rem}
.swipe{text-align:center;color:var(--soft);padding:.5rem;margin:0;border-bottom:1px solid var(--line)}
.body{padding:1rem}
.caption{white-space:pre-wrap;overflow-wrap:anywhere;margin:.5rem 0 1.25rem}
label{display:block;margin-bottom:.4rem;color:var(--soft)}
textarea{width:100%;min-height:5.5rem;padding:.8rem;font:16px/1.45 Archivo,system-ui,sans-serif;color:var(--navy);background:var(--paper);border:1px solid var(--line);border-radius:0;resize:vertical}
.actions{display:grid;gap:.6rem;margin-top:.8rem}
button{font:500 .82rem/1.3 Plex,ui-monospace,monospace;text-transform:uppercase;letter-spacing:.07em;width:100%;min-height:3.4rem;padding:.9rem 1rem;border:1px solid var(--navy);border-radius:0;cursor:pointer;touch-action:manipulation}
.ok{background:var(--navy);color:var(--paper)}
.no{background:transparent;color:var(--navy)}
button:active{opacity:.75}
:focus-visible{outline:3px solid #5B7BD5;outline-offset:2px}
.badge{display:inline-block;padding:.3rem .6rem;border:1px solid currentColor;font-weight:500}
.approved{color:var(--ok)}.changes,.gone{color:var(--warn)}.rejected{color:var(--bad)}
.said{margin:.8rem 0 0;padding-left:.8rem;border-left:3px solid var(--line);white-space:pre-wrap;overflow-wrap:anywhere}
.note{background:#fff;border:1px solid var(--line);border-left:4px solid var(--navy);padding:1rem;margin:0 0 1.25rem;font-weight:600}
.error{color:var(--bad);font-weight:600;margin:0 0 .8rem}
details{border:1px solid var(--navy);background:#fff}
summary{cursor:pointer;padding:1.1rem 1rem;text-align:center;list-style:none}
summary::-webkit-details-marker{display:none}
details div{padding:0 1rem 1rem}
footer{color:var(--soft);text-align:center;padding:1.5rem 0 0}
button small,summary small{display:block;margin-top:.3rem;font:400 .85rem/1.35 Archivo,system-ui,sans-serif;text-transform:none;letter-spacing:0}
.need{display:none}
textarea:placeholder-shown~.actions .fix{border-style:dashed;color:var(--soft);cursor:not-allowed}
textarea:placeholder-shown~.actions .need{display:block;font-weight:600;color:var(--navy)}
.reject{margin-top:.6rem;border-color:var(--bad);color:var(--bad)}
.reject p{color:var(--navy)}
.danger{background:var(--bad);border-color:var(--bad);color:#fff}
@media (prefers-reduced-motion:reduce){html{scroll-behavior:auto}}
</style></head><body id="topo">
<header><div class="wrap">
<div class="top">{{.Logo}}<span class="mono">Aprovação de conteúdo</span></div>
{{if .Message}}<h1>{{.Message}}</h1>
{{else if eq .Open 0}}<h1>Tudo respondido.<br>Obrigado!</h1><p>A equipe já recebeu as suas respostas.</p>
{{else}}<h1>{{if .Name}}Olá, {{.Name}}.{{else}}Olá!{{end}}</h1>
<p>{{if eq .Total 1}}Seu post está pronto. Confira o conteúdo e a legenda e responda no fim.{{else}}São {{.Total}} posts para você conferir. Responda um de cada vez, no seu ritmo.{{end}}</p>{{end}}
</div></header>
{{if and (not .Message) (gt .Total 1)}}<div class="progress"><div class="wrap">
<div class="row mono"><span>{{.Answered}} de {{.Total}} respondidos</span>{{if gt .Open 0}}<span>faltam {{.Open}}</span>{{else}}<span>concluído</span>{{end}}</div>
<div class="bar"><i style="width:{{.Percent}}%"></i></div></div></div>{{end}}
<main class="wrap">
{{if .Flash}}<p class="note" role="status">{{.Flash}}</p>{{end}}
{{range .Cards}}<article id="p-{{.ID}}">
<div class="head">
<span class="mono meta">{{if gt .Total 1}}Post {{.Number}} de {{.Total}}{{else}}Post{{end}}{{if .When}} · {{.When}}{{end}}{{if .Networks}} · {{.Networks}}{{end}}</span>
<h2>{{.Title}}</h2>
</div>
{{if eq .State "open"}}
{{if .Video}}<video class="reel" src="{{.Video}}#t=0.1" controls playsinline preload="metadata" aria-label="Vídeo do post"></video>{{else}}
{{$n := len .Images}}
<div class="art" tabindex="0" aria-label="Arte do post">{{range $i, $src := .Images}}<figure><img src="{{$src}}" alt="Arte {{inc $i}} de {{$n}}" loading="lazy">{{if gt $n 1}}<figcaption class="mono">{{inc $i}}/{{$n}}</figcaption>{{end}}</figure>{{end}}</div>
{{if gt $n 1}}<p class="swipe mono">← arraste para ver as {{$n}} imagens →</p>{{end}}{{end}}
<div class="body">
<span class="mono meta">Legenda</span>
<p class="caption">{{.Caption}}</p>
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
<form method="post" action="#{{.Next}}">
<input type="hidden" name="item" value="{{.ID}}">
<input type="hidden" name="content" value="{{.Hash}}">
<label class="mono" for="c-{{.ID}}">Comentário (obrigatório para pedir ajuste)</label>
<textarea id="c-{{.ID}}" name="feedback" maxlength="2000" required placeholder="Ex.: trocar a segunda foto, ajustar o horário…">{{.Feedback}}</textarea>
<div class="actions">
<button class="ok" name="decision" value="approve" formnovalidate>✓ Aprovar<small>Publica exatamente como está, sem nenhum ajuste.</small></button>
<button class="no fix" name="decision" value="changes">✎ Pedir ajuste<small>O post é bom, só precisa mudar algo.</small><small class="need">Escreva o comentário para liberar.</small></button>
</div>
<details class="reject">
<summary><span class="mono">✕ Reprovar</span><small>Este post não deve ser usado.</small></summary>
<div><p>Ele é cancelado: não será ajustado nem publicado. O comentário é opcional.</p>
<button class="danger" name="decision" value="reject" formnovalidate>Sim, reprovar este post</button></div>
</details>
</form>
</div>
{{else}}
<div class="body">
<span class="mono badge {{.State}}">{{.Note}}</span>
{{if .Feedback}}<p class="said">{{.Feedback}}</p>{{end}}
</div>
{{end}}
</article>{{end}}
{{if gt .Open 1}}<details>
<summary class="mono">Aprovar os {{.Open}} que faltam de uma vez</summary>
<div><p>Confira todos antes: eles serão publicados exatamente como estão. Essa resposta não pode ser desfeita por aqui.</p>
<form method="post" action="#topo">
{{range .Cards}}{{if eq .State "open"}}<input type="hidden" name="content_{{.ID}}" value="{{.Hash}}">{{end}}{{end}}
<button class="ok" name="decision" value="approve_all">✓ Sim, aprovar {{.Open}} posts</button>
</form></div>
</details>{{end}}
<footer class="mono">ASTX · este link é pessoal, não encaminhe</footer>
</main>
</body></html>`))

func (p *ApprovalPage) render(w http.ResponseWriter, status int, v approvalView) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' https: http:; media-src 'self' https: http:; style-src 'unsafe-inline'; font-src 'self'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if logo, err := approvalAssets.ReadFile("approval_assets/logo.svg"); err == nil {
		v.Logo = template.HTML(logo) // our own embedded file
	}
	if err := approvalTemplate.Execute(w, v); err != nil {
		slog.Warn("client approval: render failed", "error", err)
	}
}

// load finds the posts of a link and where each one stands. When there is no
// link to show, the response has already been written and ok is false.
func (p *ApprovalPage) load(w http.ResponseWriter, r *http.Request) (cards []*approvalCard, ok bool) {
	gone := func(status int, msg string) {
		p.render(w, status, approvalView{Message: msg})
	}
	if !enabled(r.Context(), p.Flags, FlagClientApproval) {
		gone(http.StatusNotFound, "Link não encontrado")
		return
	}
	ctx := r.Context()
	rows, err := p.DB.Query(ctx, `
		SELECT a.id, a.workspace_id, a.issue_id, a.created_by, a.contact_name, a.status, a.feedback, a.content_hash, a.expires_at,
		       i.title, i.status, COALESCE(i.description, '')
		FROM ext_client_approval a JOIN issue i ON i.id = a.issue_id AND i.workspace_id = a.workspace_id
		WHERE a.token_hash = $1 OR a.batch_hash = $1
		ORDER BY a.created_at, a.id LIMIT $2`, tokenHash(chi.URLParam(r, "token")), maxBatchPosts)
	if err != nil {
		slog.Error("client approval: load failed", "error", err)
		gone(http.StatusInternalServerError, "Não foi possível abrir agora. Tente de novo em instantes.")
		return
	}
	type record struct {
		ID, WS, Issue, CreatedBy           pgtype.UUID
		Contact, Status, Feedback, Hash    string
		ExpiresAt                          time.Time
		Title, IssueStatus, IssueDescribed string
	}
	records, err := pgx.CollectRows(rows, pgx.RowToStructByPos[record])
	if err != nil {
		slog.Error("client approval: load failed", "error", err)
		gone(http.StatusInternalServerError, "Não foi possível abrir agora. Tente de novo em instantes.")
		return
	}
	if len(records) == 0 {
		gone(http.StatusNotFound, "Link não encontrado")
		return
	}
	for i, rec := range records {
		card := &approvalCard{
			ID: util.UUIDToString(rec.ID), Title: rec.Title, Number: i + 1, Total: len(records),
			ws: rec.WS, issue: rec.Issue, createdBy: rec.CreatedBy, row: rec.ID, contactName: rec.Contact,
		}
		cards = append(cards, card)
		switch {
		case rec.Status == approvalApproved:
			card.State, card.Note, card.Feedback = cardApproved, "Aprovado", rec.Feedback
		case rec.Status == approvalChanges:
			card.State, card.Note, card.Feedback = cardChanges, "Ajuste pedido", rec.Feedback
		case rec.Status == approvalRejected:
			card.State, card.Note, card.Feedback = cardRejected, "Reprovado", rec.Feedback
		case rec.Status != approvalPending || rec.IssueStatus == "cancelled" || time.Now().After(rec.ExpiresAt):
			card.State, card.Note = cardGone, "Este link não vale mais. Peça um novo à agência."
		default:
			block, perr := ParsePostBlock(rec.IssueDescribed)
			var content postContent
			if perr == nil {
				if content, err = buildContent(ctx, p.DB, rec.WS, rec.Issue, block); err != nil {
					slog.Error("client approval: media failed", "error", err)
					gone(http.StatusInternalServerError, "Não foi possível abrir agora. Tente de novo em instantes.")
					return nil, false
				}
			}
			if perr != nil || content.hash() != rec.Hash {
				card.State, card.Note = cardGone, "O post foi alterado depois do envio. Peça um novo link à agência."
				continue
			}
			p.fill(card, content)
			card.State, card.Hash = cardOpen, rec.Hash
		}
	}
	return cards, true
}

var weekdays = [...]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

func (p *ApprovalPage) fill(card *approvalCard, c postContent) {
	when := c.Post.PublishAt.In(saoPaulo)
	card.When = weekdays[when.Weekday()] + ", " + when.Format("02/01 às 15:04")
	names := map[string]string{PlatformFacebook: "Facebook", PlatformInstagram: "Instagram"}
	networks := []string{}
	for _, pl := range c.Post.Platforms {
		networks = append(networks, names[pl])
	}
	if len(networks) == 0 {
		networks = []string{"Instagram", "Facebook"}
	}
	card.Networks, card.Caption = strings.Join(networks, " e "), c.Post.Caption
	for _, m := range c.Media {
		src := m.URL
		if src == "" && p.MediaPath != nil {
			src = p.MediaPath(m.AttachmentID)
		}
		if m.Type == mediaVideo {
			card.Video = src
			continue
		}
		card.Images = append(card.Images, src)
	}
}

// page renders the posts, with the status code of what the link is now.
func (p *ApprovalPage) page(w http.ResponseWriter, status int, cards []*approvalCard, flash string) {
	v := approvalView{Cards: cards, Total: len(cards), Flash: flash}
	for _, c := range cards {
		switch c.State {
		case cardOpen:
			v.Open++
		case cardApproved, cardChanges, cardRejected:
			v.Answered++
		}
		if v.Name == "" {
			if fields := strings.Fields(c.contactName); len(fields) > 0 {
				v.Name = fields[0]
			}
		}
	}
	v.Percent = v.Answered * 100 / max(v.Total, 1)
	// After answering a post, the page goes to the next one still waiting.
	for i, c := range cards {
		c.Next = "topo"
		for step := 1; step < len(cards); step++ {
			if next := cards[(i+step)%len(cards)]; next.State == cardOpen {
				c.Next = "p-" + next.ID
				break
			}
		}
	}
	if v.Open == 0 && v.Answered == 0 {
		// Nothing here can be answered, now or before.
		p.render(w, http.StatusGone, approvalView{Message: cards[0].Note})
		return
	}
	if len(cards) == 1 && v.Open == 0 && flash == "" {
		msg := "Este post já foi aprovado. Obrigado!"
		switch cards[0].State {
		case cardChanges:
			msg = "Seu pedido de ajuste já foi recebido."
		case cardRejected:
			msg = "Este post foi reprovado e não será publicado."
		}
		p.render(w, status, approvalView{Message: msg})
		return
	}
	p.render(w, status, v)
}

func (p *ApprovalPage) show(w http.ResponseWriter, r *http.Request) {
	if cards, ok := p.load(w, r); ok {
		p.page(w, http.StatusOK, cards, "")
	}
}

func (p *ApprovalPage) decide(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<15)
	if err := r.ParseForm(); err != nil {
		p.render(w, http.StatusBadRequest, approvalView{Message: "Não entendemos o envio. Abra o link de novo."})
		return
	}
	cards, ok := p.load(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("decision") == "approve_all" {
		p.approveAll(w, r, cards)
		return
	}
	var card *approvalCard
	item := r.PostFormValue("item")
	for _, c := range cards {
		if c.ID == item || (item == "" && len(cards) == 1) {
			card = c
		}
	}
	if card == nil {
		p.page(w, http.StatusBadRequest, cards, "Não entendemos o envio. Responda de novo.")
		return
	}
	switch card.State {
	case cardGone:
		if len(cards) == 1 {
			p.render(w, http.StatusGone, approvalView{Message: card.Note})
			return
		}
		p.page(w, http.StatusGone, cards, card.Note)
		return
	case cardApproved, cardChanges, cardRejected:
		p.page(w, http.StatusOK, cards, "")
		return
	}
	feedback := strings.TrimSpace(r.PostFormValue("feedback"))
	fail := func(msg string) {
		card.Error, card.Feedback = msg, feedback
		p.page(w, http.StatusUnprocessableEntity, cards, "")
	}
	// The form carries the hash of what was on screen.
	if r.PostFormValue("content") != card.Hash {
		fail("Confira o post e responda de novo.")
		return
	}
	var status string
	switch r.PostFormValue("decision") {
	case "approve":
		status = approvalApproved
	case "changes":
		status = approvalChanges
		if feedback == "" {
			fail("Escreva no comentário o que precisa mudar.")
			return
		}
	case "reject":
		status = approvalRejected
	default:
		fail("Escolha aprovar, pedir ajuste ou reprovar.")
		return
	}
	if utf8.RuneCountInString(feedback) > maxFeedbackRunes {
		fail("O texto está muito longo.")
		return
	}
	recorded, err := p.record(r.Context(), card, status, feedback)
	if err != nil {
		slog.Error("client approval: decision failed", "error", err)
		fail("Não foi possível registrar. Tente de novo.")
		return
	}
	if !recorded {
		p.render(w, http.StatusGone, approvalView{Message: "Este link já foi respondido ou não vale mais."})
		return
	}
	flash := "Post aprovado. Obrigado!"
	switch status {
	case approvalChanges:
		flash = "Pedido de ajuste enviado. Obrigado!"
	case approvalRejected:
		flash = "Post reprovado: ele não será publicado. Obrigado!"
	}
	p.page(w, http.StatusOK, cards, flash)
}

// approveAll approves every post still open whose content is the one that was
// on screen.
func (p *ApprovalPage) approveAll(w http.ResponseWriter, r *http.Request, cards []*approvalCard) {
	approved := 0
	for _, c := range cards {
		if c.State != cardOpen || r.PostFormValue("content_"+c.ID) != c.Hash {
			continue
		}
		recorded, err := p.record(r.Context(), c, approvalApproved, "")
		if err != nil {
			slog.Error("client approval: decision failed", "error", err)
			p.page(w, http.StatusInternalServerError, cards, "Não foi possível registrar tudo. Confira o que ficou faltando.")
			return
		}
		if recorded {
			approved++
		}
	}
	if approved == 0 {
		p.page(w, http.StatusUnprocessableEntity, cards, "Nada foi aprovado: confira os posts e responda de novo.")
		return
	}
	p.page(w, http.StatusOK, cards, "Posts aprovados. Obrigado!")
}

// record saves one answer and tells the issue. It reports false when the post
// was already answered or the link ran out in the meantime.
func (p *ApprovalPage) record(ctx context.Context, card *approvalCard, status, feedback string) (bool, error) {
	tag, err := p.DB.Exec(ctx, `UPDATE ext_client_approval SET status = $2, feedback = $3, decided_at = now()
		WHERE id = $1 AND status = 'pending' AND expires_at > now()`, card.row, status, feedback)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	card.State, card.Note, card.Feedback = cardApproved, "Aprovado", feedback
	onNetwork := false
	switch status {
	case approvalChanges:
		card.State, card.Note = cardChanges, "Ajuste pedido"
	case approvalRejected:
		card.State, card.Note = cardRejected, "Reprovado"
		var qerr error
		if onNetwork, qerr = p.unqueue(ctx, card.ws, card.issue); qerr != nil {
			// The answer is saved and the issue still has to be cancelled.
			slog.Error("client approval: could not take a rejected post out of the queue", "issue", util.UUIDToString(card.issue), "error", qerr)
		}
	}
	if p.OnDecision != nil {
		// The answer is already saved; a failed comment must not ask the client again.
		if err := p.OnDecision(ctx, ClientDecision{
			WorkspaceID: card.ws, IssueID: card.issue, RequestedBy: card.createdBy,
			ContactName: card.contactName, Feedback: feedback, Answer: ClientAnswer(status), AlreadyOnNetwork: onNetwork,
		}); err != nil {
			slog.Error("client approval: could not comment on the issue", "error", err)
		}
	}
	return true, nil
}

// unqueue drops what an earlier approval of a now rejected post had queued. It
// reports true when Meta already holds or published it.
func (p *ApprovalPage) unqueue(ctx context.Context, ws, issue pgtype.UUID) (onNetwork bool, err error) {
	err = p.DB.QueryRow(ctx, `
		WITH removed AS (
			DELETE FROM ext_social_post WHERE workspace_id = $1 AND issue_id = $2 AND status = 'queued'
		)
		SELECT EXISTS (SELECT 1 FROM ext_social_post WHERE workspace_id = $1 AND issue_id = $2 AND status IN ('scheduled', 'published'))`,
		ws, issue).Scan(&onNetwork)
	return onNetwork, err
}
