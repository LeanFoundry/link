package locale

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

// A request that arrives while another is still being handled must not change its language.
func TestLocalizerStaysWithItsRequest(t *testing.T) {
	if err := InitLocalizer(fstest.MapFS{
		"translation/en-US.json": {Data: []byte(`{"greeting":"hello"}`)},
		"translation/fa-IR.json": {Data: []byte(`{"greeting":"salam"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(LocalizerMiddleware())
	translate := func(c *gin.Context) string {
		i18nFunc := c.MustGet("I18n").(func(I18nType, string, ...string) string)
		return i18nFunc(Web, "greeting")
	}
	get := func(path, lang string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Language", lang)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	engine.GET("/quick", func(c *gin.Context) { c.String(http.StatusOK, translate(c)) })
	engine.GET("/slow", func(c *gin.Context) {
		other := get("/quick", "fa-IR")
		c.String(http.StatusOK, translate(c)+" "+other)
	})

	if got := get("/slow", "en-US"); got != "hello salam" {
		t.Fatalf("responses = %q, want %q", got, "hello salam")
	}
}
