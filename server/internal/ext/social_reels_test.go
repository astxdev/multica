// Tests of reel posts: the Meta calls, which attachment is the reel, the
// publisher and the client page. The database ones need DATABASE_URL.
package ext

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// reelServer is a fake Graph API and upload host for the reel flows.
type reelServer struct {
	calls   []string
	fileURL string
}

func newReelMeta(t *testing.T, now time.Time) (*Meta, *reelServer) {
	t.Helper()
	fake := &reelServer{}
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		call := r.URL.Path
		switch {
		case r.URL.Path == "/upload/V1":
			fake.fileURL = r.Header.Get("file_url")
			if r.Header.Get("Authorization") != "OAuth tok" {
				t.Errorf("upload authorization: %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case strings.HasSuffix(r.URL.Path, "/video_reels"):
			if r.PostForm.Get("upload_phase") == "start" {
				call += " start"
				_, _ = w.Write([]byte(`{"video_id":"V1","upload_url":"` + base + `/upload/V1"}`))
			} else {
				call += " finish " + r.PostForm.Get("video_state")
				_, _ = w.Write([]byte(`{"success":true}`))
			}
		case strings.HasSuffix(r.URL.Path, "/media"):
			call += " " + r.PostForm.Get("media_type") + " " + r.PostForm.Get("video_url")
			_, _ = w.Write([]byte(`{"id":"CONTAINER"}`))
		case strings.HasSuffix(r.URL.Path, "/media_publish"):
			_, _ = w.Write([]byte(`{"id":"IG_REEL"}`))
		default:
			_, _ = w.Write([]byte(`{"status_code":"FINISHED"}`))
		}
		fake.calls = append(fake.calls, call)
	}))
	t.Cleanup(srv.Close)
	base = srv.URL
	return &Meta{HTTP: srv.Client(), Base: srv.URL, Version: "v1", Sleep: func(time.Duration) {}, Now: func() time.Time { return now }}, fake
}

func TestMetaPublishReels(t *testing.T) {
	now := time.Now()
	ctx := context.Background()

	m, fake := newReelMeta(t, now)
	id, err := m.PublishInstagramReel(ctx, "tok", "IG1", "legenda", "https://x/v.mp4")
	if err != nil || id != "IG_REEL" || fake.calls[0] != "/v1/IG1/media REELS https://x/v.mp4" {
		t.Fatalf("instagram: %q %v %v", id, err, fake.calls)
	}

	for name, c := range map[string]struct {
		at        time.Time
		state     string
		scheduled bool
	}{
		"now":   {now, "PUBLISHED", false},
		"later": {now.Add(time.Hour), "SCHEDULED", true},
	} {
		m, fake := newReelMeta(t, now)
		got, err := m.PublishFacebookReel(ctx, "tok", "PAGE", "legenda", "https://x/v.mp4", c.at)
		if err != nil || got.PostID != "V1" || got.Scheduled != c.scheduled {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
		want := "/v1/PAGE/video_reels start|/upload/V1|/v1/PAGE/video_reels finish " + c.state
		if strings.Join(fake.calls, "|") != want || fake.fileURL != "https://x/v.mp4" {
			t.Fatalf("%s: calls %v, file_url %q", name, fake.calls, fake.fileURL)
		}
	}

	m, _ = newReelMeta(t, now)
	if err := m.uploadReel(ctx, "tok", "https://evil.example.com/u", "https://x/v.mp4"); err == nil {
		t.Fatal("the token must not leave Meta's hosts")
	}
}

func TestReelPost(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM comment WHERE workspace_id = $1`, s.ws) })
	issue := s.child("reel", "in_review", postBlock(time.Now().Add(48*time.Hour), ""))

	start := time.Now().Add(-time.Hour)
	deliver := func(minute int, contentType string) string {
		comment, file := uuid.New(), uuid.New()
		at := start.Add(time.Duration(minute) * time.Minute)
		s.seedRows(`INSERT INTO comment (id, workspace_id, issue_id, author_type, author_id, content, type, created_at) VALUES ($1, $2, $3, 'agent', $4, 'x', 'comment', $5)`,
			comment, s.ws, issue, uuid.New(), at)
		s.seedRows(`INSERT INTO attachment (id, workspace_id, issue_id, comment_id, uploader_type, uploader_id, filename, url, content_type, size_bytes, created_at) VALUES ($1, $2, $3, $4, 'agent', $5, 'f', 'http://x/f', $6, 10, $7)`,
			file, s.ws, issue, comment, uuid.New(), contentType, at)
		return file.String()
	}
	deliver(1, "video/mp4")
	video := deliver(2, "video/mp4")
	deliver(3, "image/png") // a check frame posted after the final cut

	media, err := issueMedia(ctx, s.pool, s.ws, issue)
	if err != nil {
		t.Fatal(err)
	}
	if got, reel := reelVideo(media); !reel || got.AttachmentID != video {
		t.Fatalf("want the newest video alone, got %+v", media)
	}

	token, _ := s.link(issue)
	var decisions []ClientDecision
	w := s.call(http.MethodGet, token, nil, &decisions)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `<video class="reel" src="/media/`+video+`#t=0.1"`) || strings.Contains(body, "<figure>") {
		t.Fatalf("page: %d %s", w.Code, body)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "media-src 'self'") {
		t.Fatal("the policy must allow the video")
	}

	p := &SocialPublisher{VideoURL: func(context.Context, string) string { return "" }}
	if _, _, err := p.deliverReel(ctx, duePost{Platform: PlatformInstagram}, "tok", "PAGE", "IG1", media[0]); err == nil || !strings.Contains(err.Error(), "MULTICA_PUBLIC_URL") {
		t.Fatalf("without a public URL the reason must say so, got %v", err)
	}
}
