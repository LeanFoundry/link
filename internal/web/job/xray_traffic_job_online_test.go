package job

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	statsService "github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const connectedEmail = "connected@x"

// onlineCore stands in for the running core's stats service: one idle, connected user.
type onlineCore struct {
	statsService.UnimplementedStatsServiceServer
}

func (onlineCore) QueryStats(context.Context, *statsService.QueryStatsRequest) (*statsService.QueryStatsResponse, error) {
	return &statsService.QueryStatsResponse{}, nil
}

func (onlineCore) GetUsersStats(context.Context, *statsService.GetUsersStatsRequest) (*statsService.GetUsersStatsResponse, error) {
	return &statsService.GetUsersStatsResponse{Users: []*statsService.UserStat{
		{Email: connectedEmail, Ips: []*statsService.OnlineIPEntry{{Ip: "203.0.113.9"}}},
	}}, nil
}

// Catches the traffic job discarding the source IPs the core reports.
func TestTrafficJobKeepsOnlineIPs(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	if err := database.GetDB().Create(&model.ClientRecord{Email: connectedEmail, Enable: true}).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	t.Setenv("XUI_LOG_FOLDER", t.TempDir())
	stub := "#!/bin/sh\n[ \"$1\" = -version ] && { echo Xray 1.0.0; exit 0; }\nexec sleep 60\n"
	if err := os.WriteFile(xray.GetBinaryPath(), []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	statsService.RegisterStatsServiceServer(srv, onlineCore{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	process := xray.NewTestProcess(&xray.Config{InboundConfigs: []xray.InboundConfig{
		{Tag: "api", Port: lis.Addr().(*net.TCPAddr).Port},
	}}, filepath.Join(t.TempDir(), "config.json"))
	if err := process.Start(); err != nil {
		t.Fatalf("start stub core: %v", err)
	}
	t.Cleanup(func() { _ = process.Stop() })
	t.Cleanup(service.SetXrayProcessForTest(process))

	NewXrayTrafficJob().Run()

	got, err := (&service.InboundService{}).GetConnectedDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Email != connectedEmail || !slices.Equal(got[0].IPs, []string{"203.0.113.9"}) {
		t.Fatalf("connected = %+v, want %s from 203.0.113.9", got, connectedEmail)
	}
}
