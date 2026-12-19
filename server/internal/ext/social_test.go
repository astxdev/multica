// Tests for the social publishing building blocks that need no database:
// secret sealing, the post block parser and the Meta Graph client.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const testKey = "uma-chave-de-teste-com-mais-de-32-caracteres"

func TestSecretBox(t *testing.T) {
	if _, err := NewSecretBox(""); !errors.Is(err, ErrSecretsNotConfigured) {
		t.Fatalf("empty key: %v", err)
	}
	if _, err := NewSecretBox("curta"); err == nil {
		t.Fatal("a short key must be refused")
	}
	box, err := NewSecretBox(testKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("EAAB-token")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "EAAB") {
		t.Fatal("the sealed value must not contain the plain text")
	}
	if got, err := box.Open(sealed); err != nil || got != "EAAB-token" {
		t.Fatalf("round trip: %q, %v", got, err)
	}
	other, _ := NewSecretBox(testKey + "x")
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("another key must not open the secret")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := box.Open(sealed); err == nil {
		t.Fatal("a tampered secret must not open")
	}
	if _, err := box.Open([]byte("x")); err == nil {
		t.Fatal("a truncated secret must not open")
	}
}

func TestParsePostBlock(t *testing.T) {
	good := "Brief da arte:\n```json\n{\"cor\": \"azul\"}\n```\n\nPost:\n```json\n{\"legenda\": \" Olá \", \"publicar_em\": \"2026-12-22T09:00:00-03:00\", \"plataformas\": [\"Instagram\"], \"imagens\": [\"https://x.com/a.jpg\"]}\n```"
	post, err := ParsePostBlock(good)
	if err != nil {
		t.Fatal(err)
	}
	if post.Caption != "Olá" || !post.PublishAt.Equal(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("parsed %+v", post)
	}
	if got, err := post.PlatformsFor(true); err != nil || len(got) != 1 || got[0] != PlatformInstagram {
		t.Fatalf("platforms: %v, %v", got, err)
	}
	if _, err := post.PlatformsFor(false); err == nil {
		t.Fatal("instagram without an account must be refused")
	}

	both, _ := ParsePostBlock("```json\n{\"legenda\":\"a\",\"publicar_em\":\"2026-12-22T09:00:00Z\"}\n```")
	if got, _ := both.PlatformsFor(true); len(got) != 2 {
		t.Fatalf("default platforms with instagram: %v", got)
	}
	if got, _ := both.PlatformsFor(false); len(got) != 1 || got[0] != PlatformFacebook {
		t.Fatalf("default platforms without instagram: %v", got)
	}

	bad := map[string]string{
		"sem bloco":       "só texto",
		"só brief":        "```json\n{\"cor\":\"azul\"}\n```",
		"sem legenda":     "```json\n{\"publicar_em\":\"2026-12-22T09:00:00Z\"}\n```",
		"sem data":        "```json\n{\"legenda\":\"a\"}\n```",
		"data sem fuso":   "```json\n{\"legenda\":\"a\",\"publicar_em\":\"2026-12-22 09:00\"}\n```",
		"plataforma":      "```json\n{\"legenda\":\"a\",\"publicar_em\":\"2026-12-22T09:00:00Z\",\"plataformas\":[\"tiktok\"]}\n```",
		"imagem insegura": "```json\n{\"legenda\":\"a\",\"publicar_em\":\"2026-12-22T09:00:00Z\",\"imagens\":[\"http://x/a.jpg\"]}\n```",
	}
	for name, text := range bad {
		if _, err := ParsePostBlock(text); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// graphStub records the requests the client makes and answers from canned bodies.
type graphStub struct {
	mu       sync.Mutex
	requests []string
	forms    []map[string]string
	status   map[string]int // path suffix -> HTTP status
	polls    int
}

func (g *graphStub) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("token must travel in the Authorization header")
		}
		if strings.Contains(r.URL.RawQuery, "tok") {
			t.Errorf("token leaked into the URL: %s", r.URL.RawQuery)
		}
		_ = r.ParseForm()
		_ = r.ParseMultipartForm(1 << 20)
		form := map[string]string{}
		for k, v := range r.Form {
			form[k] = v[0]
		}
		if r.MultipartForm != nil {
			for k, v := range r.MultipartForm.Value {
				form[k] = v[0]
			}
			if len(r.MultipartForm.File["source"]) == 1 {
				form["source"] = "file"
			}
		}
		g.requests = append(g.requests, r.Method+" "+r.URL.Path)
		g.forms = append(g.forms, form)
		for suffix, code := range g.status {
			if strings.HasSuffix(r.URL.Path, suffix) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"error":{"message":"falhou","code":190}}`))
				return
			}
		}
		switch {
		case (strings.HasSuffix(r.URL.Path, "/PAGE") || strings.HasSuffix(r.URL.Path, "/me")) && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"PAGE","name":"Minha Página","instagram_business_account":{"id":"IG1"}}`))
		case strings.HasSuffix(r.URL.Path, "/photos"):
			_, _ = w.Write([]byte(`{"id":"photo` + string(rune('0'+len(g.requests))) + `"}`))
		case strings.HasSuffix(r.URL.Path, "/feed"):
			_, _ = w.Write([]byte(`{"id":"PAGE_POST"}`))
		case strings.HasSuffix(r.URL.Path, "/media"):
			_, _ = w.Write([]byte(`{"id":"C` + string(rune('0'+len(g.requests))) + `"}`))
		case strings.HasSuffix(r.URL.Path, "/media_publish"):
			_, _ = w.Write([]byte(`{"id":"IG_MEDIA"}`))
		default: // container status
			g.polls++
			status := "IN_PROGRESS"
			if g.polls > 1 {
				status = "FINISHED"
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status_code": status})
		}
	})
}

func newTestMeta(t *testing.T, stub *graphStub, now time.Time) *Meta {
	srv := httptest.NewServer(stub.handler(t))
	t.Cleanup(srv.Close)
	return &Meta{HTTP: srv.Client(), Base: srv.URL, Version: "v1", Sleep: func(time.Duration) {}, Now: func() time.Time { return now }}
}

func TestMetaInspect(t *testing.T) {
	m := newTestMeta(t, &graphStub{}, time.Now())
	info, err := m.Inspect(context.Background(), "tok", "PAGE")
	if err != nil || info.PageName != "Minha Página" || info.IGUserID != "IG1" || info.PageID != "PAGE" {
		t.Fatalf("inspect: %+v, %v", info, err)
	}
	// Without a Page id the token's own Page is resolved through "me".
	if info, err := m.Inspect(context.Background(), "tok", ""); err != nil || info.PageID != "PAGE" {
		t.Fatalf("inspect me: %+v, %v", info, err)
	}
}

func TestMetaPublishFacebook(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	t.Run("future post is scheduled natively", func(t *testing.T) {
		stub := &graphStub{}
		m := newTestMeta(t, stub, now)
		at := now.Add(48 * time.Hour)
		got, err := m.PublishFacebook(context.Background(), "tok", "PAGE", "legenda", []MetaMedia{{URL: "https://x/a.jpg"}, {Data: []byte("img"), Filename: "b.jpg"}}, at)
		if err != nil || !got.Scheduled || got.PostID != "PAGE_POST" {
			t.Fatalf("got %+v, %v", got, err)
		}
		feed := stub.forms[len(stub.forms)-1]
		if feed["published"] != "false" || feed["unpublished_content_type"] != "SCHEDULED" || feed["scheduled_publish_time"] == "" || feed["message"] != "legenda" {
			t.Fatalf("feed form: %v", feed)
		}
		if !strings.Contains(feed["attached_media[0]"], "media_fbid") || feed["attached_media[1]"] == "" {
			t.Fatalf("attached media missing: %v", feed)
		}
		if stub.forms[0]["temporary"] != "true" || stub.forms[0]["url"] != "https://x/a.jpg" || stub.forms[1]["source"] != "file" {
			t.Fatalf("photo uploads: %v", stub.forms[:2])
		}
	})
	t.Run("a time under ten minutes publishes now", func(t *testing.T) {
		stub := &graphStub{}
		m := newTestMeta(t, stub, now)
		got, err := m.PublishFacebook(context.Background(), "tok", "PAGE", "oi", nil, now.Add(2*time.Minute))
		if err != nil || got.Scheduled {
			t.Fatalf("got %+v, %v", got, err)
		}
		if f := stub.forms[0]; f["published"] != "" || f["scheduled_publish_time"] != "" {
			t.Fatalf("immediate post must not carry scheduling fields: %v", f)
		}
	})
	t.Run("beyond thirty days waits", func(t *testing.T) {
		m := newTestMeta(t, &graphStub{}, now)
		_, err := m.PublishFacebook(context.Background(), "tok", "PAGE", "oi", nil, now.Add(40*24*time.Hour))
		var me *MetaError
		if !errors.As(err, &me) || !me.Retryable() {
			t.Fatalf("expected a retryable error, got %v", err)
		}
	})
	t.Run("bad token is not retryable", func(t *testing.T) {
		m := newTestMeta(t, &graphStub{status: map[string]int{"/feed": 400}}, now)
		_, err := m.PublishFacebook(context.Background(), "tok", "PAGE", "oi", nil, now)
		var me *MetaError
		if !errors.As(err, &me) || me.Retryable() || me.Code != 190 {
			t.Fatalf("got %v", err)
		}
	})
}

func TestMetaPublishInstagram(t *testing.T) {
	now := time.Now()
	t.Run("single image waits for processing then publishes", func(t *testing.T) {
		stub := &graphStub{}
		m := newTestMeta(t, stub, now)
		id, err := m.PublishInstagram(context.Background(), "tok", "IG1", "legenda", []string{"https://x/a.jpg"})
		if err != nil || id != "IG_MEDIA" {
			t.Fatalf("got %q, %v", id, err)
		}
		if stub.polls != 2 {
			t.Fatalf("expected 2 status polls, got %d", stub.polls)
		}
		if f := stub.forms[0]; f["image_url"] != "https://x/a.jpg" || f["caption"] != "legenda" {
			t.Fatalf("container form: %v", f)
		}
	})
	t.Run("several images make a carousel", func(t *testing.T) {
		stub := &graphStub{}
		m := newTestMeta(t, stub, now)
		if _, err := m.PublishInstagram(context.Background(), "tok", "IG1", "c", []string{"https://x/1.jpg", "https://x/2.jpg"}); err != nil {
			t.Fatal(err)
		}
		if stub.forms[0]["is_carousel_item"] != "true" || stub.forms[1]["is_carousel_item"] != "true" {
			t.Fatalf("items: %v", stub.forms[:2])
		}
		parent := stub.forms[2]
		if parent["media_type"] != "CAROUSEL" || strings.Count(parent["children"], ",") != 1 || parent["caption"] != "c" {
			t.Fatalf("carousel container: %v", parent)
		}
	})
	t.Run("refuses no image and too many", func(t *testing.T) {
		m := newTestMeta(t, &graphStub{}, now)
		if _, err := m.PublishInstagram(context.Background(), "tok", "IG1", "c", nil); err == nil {
			t.Fatal("no image must be refused")
		}
		if _, err := m.PublishInstagram(context.Background(), "tok", "IG1", "c", make([]string, 11)); err == nil {
			t.Fatal("more than 10 images must be refused")
		}
	})
}
