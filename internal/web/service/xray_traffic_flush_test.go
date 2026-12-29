package service

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"testing"

	handlerService "github.com/xtls/xray-core/app/proxyman/command"
	statsService "github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const countedEmail = "counted@example.com"

// coreCounters stands in for the running core's stats service.
type coreCounters struct {
	statsService.UnimplementedStatsServiceServer
	mu     sync.Mutex
	uplink int64
}

func (c *coreCounters) set(uplink int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uplink = uplink
}

func (c *coreCounters) QueryStats(context.Context, *statsService.QueryStatsRequest) (*statsService.QueryStatsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &statsService.QueryStatsResponse{Stat: []*statsService.Stat{
		{Name: "user>>>" + countedEmail + ">>>traffic>>>uplink", Value: c.uplink},
	}}, nil
}

// startCountingCore runs a stand-in core whose API port serves the returned counters.
func startCountingCore(t *testing.T) (*XrayService, *coreCounters) {
	t.Helper()
	setupBulkDB(t)
	setupLocalRuntime(t)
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
	counters := &coreCounters{}
	srv := grpc.NewServer()
	statsService.RegisterStatsServiceServer(srv, counters)
	handlerService.RegisterHandlerServiceServer(srv, acceptingHandler{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	template := strings.Replace(xrayTemplateConfig, `"port": 62789`,
		fmt.Sprintf(`"port": %d`, lis.Addr().(*net.TCPAddr).Port), 1)
	if err := (&SettingService{}).saveSetting("xrayTemplateConfig", template); err != nil {
		t.Fatal(err)
	}
	client := model.Client{Email: countedEmail, ID: "44444444-4444-4444-4444-444444444444", SubID: "counted", Enable: true}
	ib := mkInbound(t, 30402, model.VLESS, clientsSettings(t, []model.Client{client}))
	if err := (&ClientService{}).SyncInbound(nil, ib.Id, []model.Client{client}); err != nil {
		t.Fatal(err)
	}
	if err := (&InboundService{}).AddClientStat(database.GetDB(), ib.Id, &client); err != nil {
		t.Fatal(err)
	}

	svc := &XrayService{}
	t.Cleanup(func() {
		_ = svc.StopXray()
		isManuallyStopped.Store(false)
		isNeedXrayRestart.Store(false)
		xrayState.replace(nil)
	})
	if err := svc.RestartXray(true); err != nil {
		t.Fatalf("start stub core: %v", err)
	}
	return svc, counters
}

func pollTraffic(t *testing.T, svc *XrayService) {
	t.Helper()
	poll, err := svc.CollectTraffic()
	if err != nil || poll.SaveErr != nil {
		t.Fatalf("collect traffic: read=%v save=%v", err, poll.SaveErr)
	}
}

func countedUp(t *testing.T) int64 {
	t.Helper()
	return readTraffic(t, database.GetDB(), countedEmail).Up
}

// Catches the bytes moved between a panel start and its first poll being taken as a baseline.
func TestFirstPollAfterPanelStartIsCounted(t *testing.T) {
	svc, counters := startCountingCore(t)
	xrayTraffic.mu.Lock()
	xrayTraffic.process = nil
	xrayTraffic.mu.Unlock()
	start := countedUp(t)

	counters.set(100)
	pollTraffic(t, svc)
	if got := countedUp(t) - start; got != 100 {
		t.Fatalf("counted %d, want the 100 bytes moved before the first poll", got)
	}
}

// Catches bytes moved since the last poll being lost when the panel stops the core,
// and the replacement core's first bytes being taken as a baseline.
func TestPanelStopAndRestartKeepEveryByte(t *testing.T) {
	svc, counters := startCountingCore(t)
	counters.set(100)
	pollTraffic(t, svc)
	start := countedUp(t)

	counters.set(150)
	if err := svc.RestartXray(true); err != nil {
		t.Fatal(err)
	}
	if got := countedUp(t) - start; got != 50 {
		t.Fatalf("after restart: counted %d, want the 50 unread bytes", got)
	}

	// A new core counts from zero, here already past the old core's last value.
	counters.set(400)
	pollTraffic(t, svc)
	if got := countedUp(t) - start; got != 450 {
		t.Fatalf("after first poll of the new core: counted %d, want 450", got)
	}

	counters.set(470)
	if err := svc.StopXray(); err != nil {
		t.Fatal(err)
	}
	if got := countedUp(t) - start; got != 520 {
		t.Fatalf("after stop: counted %d, want 520", got)
	}
}

// Catches the restarted core being given a client that the final read just depleted.
func TestRestartLeavesOutClientDepletedByFinalRead(t *testing.T) {
	svc, counters := startCountingCore(t)
	counters.set(10)
	pollTraffic(t, svc)
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", countedEmail).
		Update("total", countedUp(t)+20).Error; err != nil {
		t.Fatal(err)
	}

	counters.set(40)
	if err := svc.RestartXray(true); err != nil {
		t.Fatal(err)
	}
	for _, ib := range currentXrayProcess().GetConfig().InboundConfigs {
		if strings.Contains(string(ib.Settings), countedEmail) {
			t.Fatalf("the depleted client is in the new config: %s", ib.Settings)
		}
	}
}
