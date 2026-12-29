package controller

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

// A restore over a slow uplink outlives the server-wide timeouts; the route has
// to read the whole upload and still deliver its answer.
func TestImportDBOutlivesServerTimeouts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(middleware.KeepResponseController())
	engine.Use(gzip.Gzip(gzip.DefaultCompression))
	(&ServerController{}).initRouter(engine.Group("/server"))

	srv := httptest.NewUnstartedServer(engine)
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("db", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(strings.Repeat("not a database ", 4096)))
	_ = writer.Close()

	body, upload := io.Pipe()
	go func() {
		half := form.Len() / 2
		_, _ = upload.Write(form.Next(half))
		time.Sleep(500 * time.Millisecond)
		_, _ = upload.Write(form.Bytes())
		_ = upload.Close()
	}()

	resp, err := http.Post(srv.URL+"/server/importDB", writer.FormDataContentType(), body)
	if err != nil {
		t.Fatalf("slow upload got no response: %v", err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	// Reaching the content check means the whole body arrived.
	if !strings.Contains(string(answer), "Invalid file") {
		t.Fatalf("response = %s, want the importer's verdict on the uploaded content", answer)
	}
}
