// Reels: the video side of the Meta client. Both networks receive the video as a
// public URL that Meta downloads. Instagram uses the same container flow as
// images; Facebook Pages have their own three step flow (start, upload, finish).
package ext

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// PublishInstagramReel publishes a reel right now. It also appears in the feed.
func (m *Meta) PublishInstagramReel(ctx context.Context, token, igUserID, caption, videoURL string) (string, error) {
	container, err := m.igContainer(ctx, token, igUserID, url.Values{
		"media_type": {"REELS"}, "video_url": {videoURL}, "caption": {caption}, "share_to_feed": {"true"},
	})
	if err != nil {
		return "", err
	}
	return m.igPublish(ctx, token, igUserID, container)
}

// PublishFacebookReel publishes a reel on the Page, or schedules it when at is at
// least 10 minutes ahead. Facebook accepts reels of 3 to 90 seconds.
func (m *Meta) PublishFacebookReel(ctx context.Context, token, pageID, caption, videoURL string, at time.Time) (FacebookDelivery, error) {
	wait := at.Sub(m.now())
	if wait > fbMaxSchedule {
		return FacebookDelivery{}, &MetaError{Message: "o horário está além do limite de 30 dias do Facebook", Transient: true}
	}
	path := url.PathEscape(pageID) + "/video_reels"
	var started struct {
		VideoID   string `json:"video_id"`
		UploadURL string `json:"upload_url"`
	}
	if err := m.postForm(ctx, path, token, url.Values{"upload_phase": {"start"}}, &started); err != nil {
		return FacebookDelivery{}, err
	}
	if started.VideoID == "" || started.UploadURL == "" {
		return FacebookDelivery{}, errors.New("a Meta não abriu o envio do reel")
	}
	if err := m.uploadReel(ctx, token, started.UploadURL, videoURL); err != nil {
		return FacebookDelivery{}, err
	}
	schedule := wait >= fbMinSchedule
	form := url.Values{"upload_phase": {"finish"}, "video_id": {started.VideoID}, "description": {caption}, "video_state": {"PUBLISHED"}}
	if schedule {
		form.Set("video_state", "SCHEDULED")
		form.Set("scheduled_publish_time", strconv.FormatInt(at.Unix(), 10))
	}
	if err := m.postForm(ctx, path, token, form, nil); err != nil {
		return FacebookDelivery{}, err
	}
	return FacebookDelivery{PostID: started.VideoID, Scheduled: schedule}, nil
}

// uploadReel tells Meta's upload host to fetch the video. The page token travels
// with the request, so only Meta's own hosts are accepted.
func (m *Meta) uploadReel(ctx context.Context, token, uploadURL, videoURL string) error {
	target, err := url.Parse(uploadURL)
	if err != nil {
		return errors.New("a Meta devolveu um endereço de envio inválido")
	}
	base, err := url.Parse(m.Base)
	if err != nil {
		return err
	}
	fromMeta := target.Scheme == "https" && strings.HasSuffix(target.Hostname(), ".facebook.com")
	if !fromMeta && target.Host != base.Host {
		return fmt.Errorf("a Meta devolveu um endereço de envio inesperado: %s", target.Host)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "OAuth "+token)
	req.Header.Set("file_url", videoURL)
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return &MetaError{Transient: true, Message: "não foi possível enviar o vídeo à Meta: " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return &MetaError{HTTPStatus: resp.StatusCode, Message: "a Meta recusou o vídeo: " + strings.TrimSpace(string(detail))}
	}
	return nil
}
