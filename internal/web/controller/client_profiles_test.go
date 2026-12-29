package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// Catches an administrator getting a URL that does not serve the client, or one of a turned-off connection.
func TestClientProfilesListsTheURLsThatServeTheClient(t *testing.T) {
	srv := newOIDCTestServer(t, newMockOIDCProvider(t))
	seedThreeConnections(t)
	router := gin.New()
	NewClientController(router.Group("/panel/api/clients"))
	profiles := func() []service.ClientProfile {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panel/api/clients/profiles/bob@example.com", nil))
		var body struct {
			Success bool                    `json:"success"`
			Obj     []service.ClientProfile `json:"obj"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.Success || body.Obj == nil {
			t.Fatalf("GET profiles: %d %s (%v)", rec.Code, rec.Body, err)
		}
		return body.Obj
	}
	if err := database.GetDB().Model(&model.Connection{}).Where("slug = ?", "cloudflare").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	got := profiles()
	if len(got) != 2 || got[0].Slug != "direct" || got[1].Slug != "udp" {
		t.Fatalf("profiles = %+v, want direct and udp", got)
	}
	for _, profile := range got {
		prefix := srv.URL + "/p/" + bobToken + "/" + profile.Slug + "/"
		if profile.Split.URL != prefix+"split.json" || profile.Full.URL != prefix+"full.json" {
			t.Fatalf("%s URLs = %q, %q, want them under %q", profile.Slug, profile.Split.URL, profile.Full.URL, prefix)
		}
		summary(t, profile.Split.URL)
		summary(t, profile.Full.URL)
	}

	if err := database.GetDB().Model(&model.ClientRecord{}).Where("email = ?", "bob@example.com").Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	if got := profiles(); len(got) != 0 {
		t.Fatalf("disabled client: profiles = %+v, want none", got)
	}
}
