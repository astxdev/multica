// Tests for the Figma sync, against a fake Figma server and, except for the
// link parser, a real Postgres (skipped without DATABASE_URL).
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestParseFigmaFrame(t *testing.T) {
	for link, want := range map[string]figmaFrame{
		"https://www.figma.com/design/AbC123/Cliente?node-id=12-34&t=x": {"AbC123", "12:34"},
		"https://figma.com/file/AbC123?node-id=12%3A34":                 {"AbC123", "12:34"},
		"https://www.figma.com/design/AbC123/branch/XyZ9/n?node-id=1-2": {"XyZ9", "1:2"},
	} {
		if got, err := parseFigmaFrame(link); err != nil || got != want {
			t.Errorf("%s: %+v, %v", link, got, err)
		}
	}
	for _, link := range []string{
		"",
		"https://www.figma.com/design/AbC123/Cliente", // no frame
		"http://www.figma.com/design/AbC123/n?node-id=1-2",
		"https://figma.com.evil.test/design/AbC123/n?node-id=1-2",
		"https://www.figma.com/board/AbC123/n?node-id=1-2",
		"https://www.figma.com/design/AbC123/n?node-id=1-2%2C3",
	} {
		if _, err := parseFigmaFrame(link); userMessage(err) == "" {
			t.Errorf("%q: expected a message for the person, got %v", link, err)
		}
	}
}

func testPNG(shade uint8, level png.CompressionLevel) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for x := range 8 {
		for y := range 8 {
			img.Set(x, y, color.NRGBA{R: shade, A: 255})
		}
	}
	var out bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: level}).Encode(&out, img)
	return out.Bytes()
}

// figmaHarness is a fake Figma plus storage for the attachments of the test.
type figmaHarness struct {
	*socialHarness
	frames map[string][]byte // node id -> what Figma exports now
	files  map[string][]byte // attachment id -> stored bytes
	status int
	calls  int
	// largest is the most frames one export call asked for.
	largest int
	mu      sync.Mutex // the export calls run in parallel
	art     *ArtSync
}

func newFigmaHarness(t *testing.T, s *socialHarness) *figmaHarness {
	t.Helper()
	t.Setenv("EXT_SECRETS_KEY", strings.Repeat("k", 32))
	f := &figmaHarness{socialHarness: s, frames: map[string][]byte{}, files: map[string][]byte{}, status: http.StatusOK}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if node, ok := strings.CutPrefix(r.URL.Path, "/img/"); ok {
			if r.Header.Get("X-Figma-Token") != "" {
				t.Error("the token must not leave the API host")
			}
			_, _ = w.Write(f.frames[node])
			return
		}
		f.mu.Lock()
		f.calls++
		f.largest = max(f.largest, len(strings.Split(r.URL.Query().Get("ids"), ",")))
		f.mu.Unlock()
		if f.status != http.StatusOK || r.Header.Get("X-Figma-Token") != "figd_test" {
			w.WriteHeader(max(f.status, http.StatusForbidden))
			return
		}
		images := map[string]any{}
		for _, node := range strings.Split(r.URL.Query().Get("ids"), ",") {
			images[node] = nil
			if f.frames[node] != nil {
				images[node] = server.URL + "/img/" + node
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"err": nil, "images": images})
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		for _, table := range []string{"ext_figma_account", "ext_figma_export", "comment"} {
			_, _ = s.pool.Exec(context.Background(), "DELETE FROM "+table+" WHERE workspace_id = $1", s.ws)
		}
	})
	f.art = &ArtSync{
		DB:    s.pool,
		Figma: &Figma{BaseURL: server.URL, Client: server.Client()},
		Media: func(_ context.Context, id string) ([]byte, string, error) { return f.files[id], "arte.png", nil },
		Deliver: func(_ context.Context, _, issue, _ pgtype.UUID, files []ArtFile) error {
			comment := f.comment(issue, "member")
			for _, file := range files {
				f.store(issue, comment, file.Data)
			}
			return RecordArtExport(context.Background(), s.pool, s.ws, issue, comment)
		},
	}
	return f
}

func (f *figmaHarness) saveToken() {
	f.t.Helper()
	api := &API{DB: f.pool}
	if w := f.request(api.saveFigmaAccount, http.MethodPut, `{"token":" figd_test "}`); w.Code != http.StatusNoContent {
		f.t.Fatalf("save token: %d %s", w.Code, w.Body)
	}
}

func (f *figmaHarness) comment(issue pgtype.UUID, author string) pgtype.UUID {
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	f.seedRows(`INSERT INTO comment (id, issue_id, workspace_id, author_type, author_id, content, type) VALUES ($1, $2, $3, $4, $5, 'arte', 'comment')`,
		id, issue, f.ws, author, uuid.New())
	return id
}

// store adds an image; comment may be invalid for one attached to the issue.
func (f *figmaHarness) store(issue, comment pgtype.UUID, data []byte) {
	id := uuid.Must(uuid.NewV7())
	f.files[id.String()] = data
	f.seedRows(`INSERT INTO attachment (id, workspace_id, issue_id, comment_id, uploader_type, uploader_id, filename, url, content_type, size_bytes)
		VALUES ($1, $2, $3, $4, 'agent', $5, 'arte.png', 'http://x/arte.png', 'image/png', $6)`,
		pgtype.UUID{Bytes: id, Valid: true}, f.ws, issue, comment, uuid.New(), len(data))
}

// art returns the bytes of the images that would be published.
func (f *figmaHarness) published(issue pgtype.UUID) [][]byte {
	f.t.Helper()
	media, err := issueMedia(context.Background(), f.pool, f.ws, issue)
	if err != nil {
		f.t.Fatal(err)
	}
	var out [][]byte
	for _, m := range media {
		out = append(out, f.files[m.AttachmentID])
	}
	return out
}

func figmaExtra(nodes ...string) string {
	links := make([]string, len(nodes))
	for i, node := range nodes {
		links[i] = fmt.Sprintf("%q", "https://www.figma.com/design/KEY/Cliente?node-id="+strings.ReplaceAll(node, ":", "-"))
	}
	return `,"figma":[` + strings.Join(links, ",") + `]`
}

func TestFigmaSyncDeliversOnlyWhatChanged(t *testing.T) {
	f := newFigmaHarness(t, newSocialHarness(t, "IG1"))
	f.saveToken()
	ctx := context.Background()
	future := time.Now().Add(48 * time.Hour)
	issue := f.child("carrossel", "in_review_internal", postBlock(future, figmaExtra("1:1", "1:2")))
	old := testPNG(10, png.DefaultCompression)
	f.store(issue, f.comment(issue, "agent"), old)

	sync := func() ArtResult {
		t.Helper()
		out, err := f.art.Sync(ctx, f.ws, f.ws, []pgtype.UUID{issue})
		if err != nil {
			t.Fatal(err)
		}
		return out[0]
	}
	same := func(want ...[]byte) {
		t.Helper()
		if got := f.published(issue); !slices.EqualFunc(got, want, bytes.Equal) {
			t.Fatalf("published %d images, want %d, in order", len(got), len(want))
		}
	}

	f.frames["1:1"], f.frames["1:2"] = testPNG(20, png.DefaultCompression), testPNG(30, png.DefaultCompression)
	if r := sync(); !r.Changed || r.Frames != 2 {
		t.Fatalf("first sync: %+v", r)
	}
	same(f.frames["1:1"], f.frames["1:2"])
	if f.calls != 1 {
		t.Fatalf("one API call per file, got %d", f.calls)
	}

	// The same picture in other bytes is not a new version.
	exported := f.frames["1:1"]
	f.frames["1:1"] = testPNG(20, png.NoCompression)
	if r := sync(); r.Changed {
		t.Fatal("same pixels must not be delivered again")
	}
	same(exported, f.frames["1:2"])

	// An edit in Figma replaces the whole set, never adds to it.
	f.frames["1:2"] = testPNG(40, png.DefaultCompression)
	if r := sync(); !r.Changed {
		t.Fatal("an edited frame must be delivered")
	}
	same(f.frames["1:1"], f.frames["1:2"])

	// A later delivery of the designer wins over the export.
	redo := testPNG(50, png.DefaultCompression)
	f.store(issue, f.comment(issue, "agent"), redo)
	same(redo)
	// And a file attached to the issue after it wins over both.
	manual := testPNG(60, png.DefaultCompression)
	f.store(issue, pgtype.UUID{}, manual)
	same(manual)
}

// A batch of carousels is too slow to render in one call.
func TestFigmaSyncSplitsLargeExports(t *testing.T) {
	f := newFigmaHarness(t, newSocialHarness(t, "IG1"))
	f.saveToken()
	future := time.Now().Add(48 * time.Hour)
	var issues []pgtype.UUID
	var want [][][]byte
	for post := 1; post <= 3; post++ {
		var nodes []string
		var images [][]byte
		for slide := 1; slide <= 7; slide++ {
			node := fmt.Sprintf("%d:%d", post, slide)
			f.frames[node] = testPNG(uint8(post*10+slide), png.DefaultCompression)
			nodes, images = append(nodes, node), append(images, f.frames[node])
		}
		issues = append(issues, f.child(fmt.Sprintf("post %d", post), "in_review_internal", postBlock(future, figmaExtra(nodes...))))
		want = append(want, images)
	}

	if _, err := f.art.Sync(context.Background(), f.ws, f.ws, issues); err != nil {
		t.Fatal(err)
	}
	if f.calls != 3 || f.largest != framesPerRender {
		t.Fatalf("21 frames: %d calls, the largest with %d", f.calls, f.largest)
	}
	for i, issue := range issues {
		if !slices.EqualFunc(f.published(issue), want[i], bytes.Equal) {
			t.Fatalf("post %d does not show its own frames in order", i+1)
		}
	}
}

func TestFigmaSyncLeavesOtherPostsAlone(t *testing.T) {
	f := newFigmaHarness(t, newSocialHarness(t, "IG1"))
	future := time.Now().Add(48 * time.Hour)
	plain := f.child("sem figma", "in_review_internal", postBlock(future, ""))
	reel := f.child("reel", "in_review_internal", postBlock(future, figmaExtra("1:1")))
	f.attach(reel, "video/mp4")

	// No token is needed when there is nothing to export.
	out, err := f.art.Sync(context.Background(), f.ws, f.ws, []pgtype.UUID{plain, reel})
	if err != nil || f.calls != 0 || out[0].Skipped == "" || out[1].Skipped == "" {
		t.Fatalf("%+v, %v, %d calls", out, err, f.calls)
	}
}

func TestFigmaSyncFailuresDeliverNothing(t *testing.T) {
	f := newFigmaHarness(t, newSocialHarness(t, "IG1"))
	ctx := context.Background()
	future := time.Now().Add(48 * time.Hour)
	ok := f.child("bom", "in_review_internal", postBlock(future, figmaExtra("1:1")))
	gone := f.child("apagado", "in_review_internal", postBlock(future, figmaExtra("9:9")))
	f.frames["1:1"] = testPNG(1, png.DefaultCompression)

	expect := func(part string) {
		t.Helper()
		_, err := f.art.Sync(ctx, f.ws, f.ws, []pgtype.UUID{ok, gone})
		if msg := userMessage(err); !strings.Contains(msg, part) {
			t.Fatalf("want %q, got %v", part, err)
		}
		if len(f.published(ok)) != 0 {
			t.Fatal("a half-updated batch was delivered")
		}
	}
	expect("cadastre o token")
	f.saveToken()
	expect("9:9")
	f.status = http.StatusTooManyRequests
	expect("limitou")
	f.status = http.StatusForbidden
	expect("file_content:read")
}

func TestFigmaTokenIsSealedAndForgettable(t *testing.T) {
	f := newFigmaHarness(t, newSocialHarness(t, "IG1"))
	api := &API{DB: f.pool}
	status := func() string { return f.request(api.figmaAccountStatus, http.MethodGet, "").Body.String() }
	f.saveToken()
	var sealed []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT token_enc FROM ext_figma_account WHERE workspace_id = $1`, f.ws).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("figd_test")) {
		t.Fatalf("stored in the clear: %v", err)
	}
	if got := status(); !strings.Contains(got, `"saved":true`) || strings.Contains(got, "figd_test") {
		t.Fatalf("status: %s", got)
	}
	if w := f.request(api.forgetFigmaAccount, http.MethodDelete, ""); w.Code != http.StatusNoContent || !strings.Contains(status(), `"saved":false`) {
		t.Fatalf("forget: %d", w.Code)
	}
}

func TestSendApprovalSendsWhatIsInFigma(t *testing.T) {
	s := newSendHarness(t)
	f := newFigmaHarness(t, s.socialHarness)
	f.saveToken()
	future := s.now.Add(10 * 24 * time.Hour)
	issue := s.child("post", "in_review_internal", postBlock(future, figmaExtra("1:1")))
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, s.project)
	f.store(issue, f.comment(issue, "agent"), testPNG(1, png.DefaultCompression))
	f.frames["1:1"] = testPNG(2, png.DefaultCompression)
	s.art = f.art

	s.tick(s.now)
	f.frames["1:1"] = testPNG(3, png.DefaultCompression) // edited during the window
	s.tick(s.now.Add(31 * time.Minute))
	if len(s.sent) != 1 || !s.linked(issue) || f.calls != 1 {
		t.Fatalf("sent %d, %d exports", len(s.sent), f.calls)
	}
	got := f.published(issue)
	if len(got) != 1 || !bytes.Equal(got[0], testPNG(2, png.DefaultCompression)) {
		t.Fatal("the art at the internal approval is what goes")
	}
}

func TestSendApprovalStopsWhenFigmaFails(t *testing.T) {
	s := newSendHarness(t)
	f := newFigmaHarness(t, s.socialHarness)
	issue := s.child("post", "in_review_internal", postBlock(s.now.Add(10*24*time.Hour), figmaExtra("1:1")))
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, s.project)
	f.store(issue, f.comment(issue, "agent"), testPNG(1, png.DefaultCompression))
	s.art = f.art

	s.tick(s.now) // no token saved
	s.tick(s.now.Add(time.Hour))
	if run, msg := s.runStatus(); run != "failed" || !strings.Contains(msg, "Figma") || len(s.sent) != 0 {
		t.Fatalf("old art must not leave: %s %s, %d sent", run, msg, len(s.sent))
	}
}

func TestClientApprovalRefreshesBeforeLinking(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	f := newFigmaHarness(t, s)
	ctx := context.Background()
	project := uuid.New()
	issue := s.child("post", "in_review", postBlock(time.Now().Add(48*time.Hour), figmaExtra("1:1")))
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project)
	s.seedRows(`INSERT INTO project_resource (workspace_id, project_id, resource_type, resource_ref) VALUES ($1, $2, 'contact', '{"name":"Ana","phone":"5511999999999"}')`, s.ws, project)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})
	api := &API{DB: s.pool, Flags: approvalFlags(), Art: f.art}
	id := uuid.UUID(issue.Bytes).String()
	links := func() (n int) {
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ext_client_approval WHERE workspace_id = $1`, s.ws).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	one := `{"issue_id":"` + id + `"}`
	batch := `{"issue_ids":["` + id + `"]}`
	for name, call := range map[string]func() int{
		"single": func() int { return s.request(api.createClientApproval, http.MethodPost, one).Code },
		"batch":  func() int { return s.request(api.createApprovalBatch, http.MethodPost, batch).Code },
	} {
		if code := call(); code != http.StatusUnprocessableEntity || links() != 0 {
			t.Fatalf("%s: a failed export must not make a link: %d", name, code)
		}
	}

	f.saveToken()
	f.frames["1:1"] = testPNG(7, png.DefaultCompression)
	// The post had no art at all: the export is its art.
	if w := s.request(api.createClientApproval, http.MethodPost, one); w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	f.frames["1:1"] = testPNG(8, png.DefaultCompression)
	w := s.request(api.syncFigmaPost, http.MethodPost, one)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"changed":true`) || !strings.Contains(w.Body.String(), `"scheduled":false`) {
		t.Fatalf("button: %d %s", w.Code, w.Body)
	}
	if w := s.request(api.createApprovalBatch, http.MethodPost, batch); w.Code != http.StatusCreated {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
}
