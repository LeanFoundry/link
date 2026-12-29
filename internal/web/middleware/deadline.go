package middleware

import (
	"net/http"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"

	"github.com/gin-gonic/gin"
)

const (
	responseControllerKey = "responseController"
	longTransferTimeout   = 30 * time.Minute
)

// KeepResponseController must run before gzip, whose writer hides the connection's deadline setters.
func KeepResponseController() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(responseControllerKey, http.NewResponseController(c.Writer))
		c.Next()
	}
}

// LongTransfer replaces the server-wide timeouts for a route that moves large files.
func LongTransfer(c *gin.Context) {
	if rc, ok := c.Value(responseControllerKey).(*http.ResponseController); ok {
		deadline := time.Now().Add(longTransferTimeout)
		if err := rc.SetReadDeadline(deadline); err != nil {
			logger.Warning("extend read deadline:", err)
		}
		if err := rc.SetWriteDeadline(deadline); err != nil {
			logger.Warning("extend write deadline:", err)
		}
	}
	c.Next()
}
