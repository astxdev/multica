// Client for the parts of the Meta Graph API the social publisher needs: checking
// a token, and publishing or scheduling a post on a Facebook Page and on the
// Instagram account linked to it.
//
// Facebook schedules natively (scheduled_publish_time, 10 minutes to 30 days
// ahead). Instagram does not: its API only publishes immediately, so the worker
// calls PublishInstagram at the moment the post is due.
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultGraphBase    = "https://graph.facebook.com"
	defaultGraphVersion = "v27.0"
	// Facebook accepts scheduled_publish_time from 10 minutes to 30 days ahead.
	fbMinSchedule = 10 * time.Minute
	fbMaxSchedule = 30 * 24 * time.Hour
	// Instagram containers are polled for at most this long before giving up.
	igProcessingTimeout = 5 * time.Minute
	igPollInterval      = 5 * time.Second
	maxCarouselItems    = 10
)

// MetaMedia is one image of a post. URL is a public https address Meta can
// fetch; Data is used instead when no public URL exists (Facebook only).
type MetaMedia struct {
	URL         string
	Data        []byte
	Filename    string
	ContentType string
}

// MetaError is an error answered by the Graph API.
type MetaError struct {
	HTTPStatus int
	Code       int
	Subcode    int
	Message    string
	Transient  bool
}

func (e *MetaError) Error() string {
	return fmt.Sprintf("Meta respondeu com erro %d: %s", e.Code, e.Message)
}

// Retryable reports whether trying again later can succeed: temporary Meta
// failures and rate limits, never a bad token or invalid parameter.
func (e *MetaError) Retryable() bool {
	if e.Transient || e.HTTPStatus >= 500 {
		return true
	}
	switch e.Code {
	case 1, 2, 4, 17, 32, 341, 613:
		return true
	}
	return false
}

// Meta talks to the Graph API.
type Meta struct {
	HTTP    *http.Client
	Base    string
	Version string
	// Sleep waits between Instagram status polls; tests replace it.
	Sleep func(time.Duration)
	// Now is the clock used for the scheduling window; tests replace it.
	Now func() time.Time
}

// NewMeta builds a client with the production endpoint. EXT_META_GRAPH_VERSION
// overrides the API version when Meta retires the default.
func NewMeta() *Meta {
	version := strings.TrimSpace(os.Getenv("EXT_META_GRAPH_VERSION"))
	if version == "" {
		version = defaultGraphVersion
	}
	return &Meta{HTTP: &http.Client{Timeout: 60 * time.Second}, Base: defaultGraphBase, Version: version}
}

func (m *Meta) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Meta) sleep(d time.Duration) {
	if m.Sleep != nil {
		m.Sleep(d)
		return
	}
	time.Sleep(d)
}

// call sends one request and decodes the JSON answer into out.
func (m *Meta) call(ctx context.Context, method, path, token string, query url.Values, body io.Reader, contentType string, out any) error {
	u := strings.TrimRight(m.Base, "/") + "/" + m.Version + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	// The token travels in a header, never in the URL, so it cannot leak into logs.
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return &MetaError{Transient: true, Message: "não foi possível falar com a Meta: " + err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &MetaError{Transient: true, Message: "resposta da Meta incompleta: " + err.Error()}
	}
	if resp.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Message   string `json:"message"`
				Code      int    `json:"code"`
				Subcode   int    `json:"error_subcode"`
				Transient bool   `json:"is_transient"`
				UserMsg   string `json:"error_user_msg"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		msg := failure.Error.UserMsg
		if msg == "" {
			msg = failure.Error.Message
		}
		if msg == "" {
			msg = "HTTP " + strconv.Itoa(resp.StatusCode)
		}
		return &MetaError{HTTPStatus: resp.StatusCode, Code: failure.Error.Code, Subcode: failure.Error.Subcode, Message: msg, Transient: failure.Error.Transient}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("resposta da Meta em formato inesperado: %w", err)
	}
	return nil
}

func (m *Meta) postForm(ctx context.Context, path, token string, form url.Values, out any) error {
	return m.call(ctx, http.MethodPost, path, token, nil, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", out)
}

// PageInfo is what a token gives access to.
type PageInfo struct {
	PageID   string
	PageName string
	IGUserID string
}

// Inspect checks that the token reaches the Page and reports the Instagram
// account linked to it (empty when there is none). An empty pageID means "the
// Page this token belongs to", which is what a Page access token resolves "me" to.
func (m *Meta) Inspect(ctx context.Context, token, pageID string) (PageInfo, error) {
	if strings.TrimSpace(pageID) == "" {
		pageID = "me"
	}
	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		IG   *struct {
			ID string `json:"id"`
		} `json:"instagram_business_account"`
	}
	q := url.Values{"fields": {"id,name,instagram_business_account"}}
	if err := m.call(ctx, http.MethodGet, url.PathEscape(pageID), token, q, nil, "", &out); err != nil {
		return PageInfo{}, err
	}
	info := PageInfo{PageID: out.ID, PageName: out.Name}
	if info.PageID == "" && pageID != "me" {
		info.PageID = pageID
	}
	if out.IG != nil {
		info.IGUserID = out.IG.ID
	}
	return info, nil
}

// FacebookDelivery says what PublishFacebook did.
type FacebookDelivery struct {
	PostID string
	// Scheduled is true when Meta holds the post for a future time.
	Scheduled bool
}

// PublishFacebook publishes a post on the Page, or schedules it when at is in the
// future. A time closer than 10 minutes (or already past) publishes right away; a
// time beyond 30 days is rejected so the caller can retry later.
func (m *Meta) PublishFacebook(ctx context.Context, token, pageID, caption string, media []MetaMedia, at time.Time) (FacebookDelivery, error) {
	wait := at.Sub(m.now())
	if wait > fbMaxSchedule {
		return FacebookDelivery{}, &MetaError{Message: "o horário está além do limite de 30 dias do Facebook", Transient: true}
	}
	schedule := wait >= fbMinSchedule
	form := url.Values{"message": {caption}}
	if schedule {
		form.Set("published", "false")
		form.Set("scheduled_publish_time", strconv.FormatInt(at.Unix(), 10))
		form.Set("unpublished_content_type", "SCHEDULED")
	}
	if len(media) > 0 {
		ids := make([]string, 0, len(media))
		for _, item := range media {
			id, err := m.uploadFacebookPhoto(ctx, token, pageID, item, schedule)
			if err != nil {
				return FacebookDelivery{}, err
			}
			ids = append(ids, id)
		}
		for i, id := range ids {
			form.Set(fmt.Sprintf("attached_media[%d]", i), fmt.Sprintf(`{"media_fbid":%q}`, id))
		}
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := m.postForm(ctx, url.PathEscape(pageID)+"/feed", token, form, &out); err != nil {
		return FacebookDelivery{}, err
	}
	if out.ID == "" {
		return FacebookDelivery{}, errors.New("a Meta não devolveu o id do post")
	}
	return FacebookDelivery{PostID: out.ID, Scheduled: schedule}, nil
}

// uploadFacebookPhoto uploads one photo unpublished and returns its id. A photo
// that will sit in a scheduled post must be temporary (Meta doc: Page Photos).
func (m *Meta) uploadFacebookPhoto(ctx context.Context, token, pageID string, item MetaMedia, scheduled bool) (string, error) {
	path := url.PathEscape(pageID) + "/photos"
	var out struct {
		ID string `json:"id"`
	}
	fields := map[string]string{"published": "false"}
	if scheduled {
		fields["temporary"] = "true"
	}
	var err error
	if item.URL != "" {
		fields["url"] = item.URL
		form := url.Values{}
		for k, v := range fields {
			form.Set(k, v)
		}
		err = m.postForm(ctx, path, token, form, &out)
	} else {
		if len(item.Data) == 0 {
			return "", errors.New("imagem sem conteúdo nem URL")
		}
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = w.WriteField(k, v)
		}
		name := item.Filename
		if name == "" {
			name = "imagem"
		}
		part, perr := w.CreateFormFile("source", name)
		if perr != nil {
			return "", perr
		}
		_, _ = part.Write(item.Data)
		if cerr := w.Close(); cerr != nil {
			return "", cerr
		}
		err = m.call(ctx, http.MethodPost, path, token, nil, &buf, w.FormDataContentType(), &out)
	}
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("a Meta não devolveu o id da foto")
	}
	return out.ID, nil
}

// PublishInstagram publishes right now: it creates the media container, waits
// for Meta to process it and publishes it. urls must be public https addresses.
// One image is a photo post, 2 to 10 are a carousel.
func (m *Meta) PublishInstagram(ctx context.Context, token, igUserID, caption string, urls []string) (string, error) {
	if len(urls) == 0 {
		return "", errors.New("o Instagram não publica sem imagem")
	}
	if len(urls) > maxCarouselItems {
		return "", fmt.Errorf("o carrossel do Instagram aceita até %d imagens (recebi %d)", maxCarouselItems, len(urls))
	}
	var container string
	var err error
	if len(urls) == 1 {
		container, err = m.igContainer(ctx, token, igUserID, url.Values{"image_url": {urls[0]}, "caption": {caption}})
	} else {
		children := make([]string, 0, len(urls))
		for _, u := range urls {
			child, cerr := m.igContainer(ctx, token, igUserID, url.Values{"image_url": {u}, "is_carousel_item": {"true"}})
			if cerr != nil {
				return "", cerr
			}
			children = append(children, child)
		}
		container, err = m.igContainer(ctx, token, igUserID, url.Values{
			"media_type": {"CAROUSEL"}, "children": {strings.Join(children, ",")}, "caption": {caption},
		})
	}
	if err != nil {
		return "", err
	}
	return m.igPublish(ctx, token, igUserID, container)
}

// igPublish waits for Meta to process a container and publishes it.
func (m *Meta) igPublish(ctx context.Context, token, igUserID, container string) (string, error) {
	if err := m.igWaitFinished(ctx, token, container); err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := m.postForm(ctx, url.PathEscape(igUserID)+"/media_publish", token, url.Values{"creation_id": {container}}, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("a Meta não devolveu o id da publicação")
	}
	return out.ID, nil
}

func (m *Meta) igContainer(ctx context.Context, token, igUserID string, form url.Values) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := m.postForm(ctx, url.PathEscape(igUserID)+"/media", token, form, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("a Meta não devolveu o id do container")
	}
	return out.ID, nil
}

// igWaitFinished polls the container until Meta finishes processing the media.
func (m *Meta) igWaitFinished(ctx context.Context, token, container string) error {
	deadline := m.now().Add(igProcessingTimeout)
	for {
		var out struct {
			Status string `json:"status_code"`
		}
		if err := m.call(ctx, http.MethodGet, url.PathEscape(container), token, url.Values{"fields": {"status_code"}}, nil, "", &out); err != nil {
			return err
		}
		switch out.Status {
		case "FINISHED", "PUBLISHED":
			return nil
		case "ERROR", "EXPIRED":
			return fmt.Errorf("a Meta não conseguiu processar a mídia (status %s): confira o formato do arquivo (imagem JPEG ou vídeo MP4 H.264) e se a URL é pública", out.Status)
		}
		if !m.now().Before(deadline) {
			return &MetaError{Message: "a Meta demorou demais para processar a mídia", Transient: true}
		}
		m.sleep(igPollInterval)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}
