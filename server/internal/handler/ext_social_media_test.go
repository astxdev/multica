package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// The route must read the id without the ".jpg" suffix and demand a signature.
func TestSocialJPEGRouteRequiresSignature(t *testing.T) {
	router := chi.NewRouter()
	router.Get("/api/ext-media/{id}.jpg", (&Handler{}).ServeSocialJPEG)
	const id = "01a2add4-b8e8-7a5b-89eb-9fe80289423a"
	exp := time.Now().Add(time.Minute).Unix()
	get := func(signature string) int {
		query := url.Values{"exp": {strconv.FormatInt(exp, 10)}, "sig": {signature}}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ext-media/"+id+".jpg?"+query.Encode(), nil))
		return w.Code
	}
	if code := get("forged"); code != http.StatusForbidden {
		t.Fatalf("forged signature: %d", code)
	}
	// Accepted signature, then stopped for lack of storage.
	if code := get(signAttachmentCapability(id, exp)); code != http.StatusServiceUnavailable {
		t.Fatalf("valid signature: %d", code)
	}
}
