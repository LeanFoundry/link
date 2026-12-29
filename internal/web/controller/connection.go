package controller

import (
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
	"github.com/mhsanaei/3x-ui/v3/internal/web/websocket"

	"github.com/gin-gonic/gin"
)

// ConnectionController manages the public endpoints devices connect through.
type ConnectionController struct {
	connectionService service.ConnectionService
	inboundService    service.InboundService
	xrayService       service.XrayService
}

func NewConnectionController(g *gin.RouterGroup) *ConnectionController {
	a := &ConnectionController{}
	a.initRouter(g)
	return a
}

func (a *ConnectionController) initRouter(g *gin.RouterGroup) {
	g.GET("/list", a.list)

	g.POST("/add", a.add)
	g.POST("/update/:id", a.update)
	g.POST("/del/:id", a.delete)
	g.POST("/reorder", a.reorder)
	g.POST("/test/:id", a.test)
}

func (a *ConnectionController) list(c *gin.Context) {
	connections, err := a.connectionService.List()
	a.respond(c, connections, err)
}

func (a *ConnectionController) add(c *gin.Context) {
	var input service.ConnectionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		a.respond(c, nil, err)
		return
	}
	view, needRestart, err := a.connectionService.Add(&a.inboundService, session.GetLoginUser(c).Id, input)
	a.changed(needRestart)
	a.respond(c, view, err)
}

func (a *ConnectionController) update(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		a.respond(c, nil, err)
		return
	}
	var input service.ConnectionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		a.respond(c, nil, err)
		return
	}
	view, needRestart, err := a.connectionService.Update(&a.inboundService, id, input)
	a.changed(needRestart)
	a.respond(c, view, err)
}

func (a *ConnectionController) delete(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		a.respond(c, nil, err)
		return
	}
	needRestart, err := a.connectionService.Delete(&a.inboundService, id)
	a.changed(needRestart)
	a.respond(c, id, err)
}

func (a *ConnectionController) reorder(c *gin.Context) {
	var request struct {
		Ids []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		a.respond(c, nil, err)
		return
	}
	a.respond(c, nil, a.connectionService.Reorder(request.Ids))
}

func (a *ConnectionController) test(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		a.respond(c, nil, err)
		return
	}
	result, err := a.connectionService.Test(c.Request.Context(), id)
	a.respond(c, result, err)
}

// changed runs before the error check: a partly-applied change still needs the restart.
func (a *ConnectionController) changed(needRestart bool) {
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	websocket.BroadcastInvalidate(websocket.MessageTypeInbounds)
	notifyClientsChanged()
}

func (a *ConnectionController) respond(c *gin.Context, obj any, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, obj, nil)
}
