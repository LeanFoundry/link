package job

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/proxy/vless"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// recordingCore is the core's handler service; it refuses any user change on failTag.
type recordingCore struct {
	command.UnimplementedHandlerServiceServer
	mu      sync.Mutex
	failTag string
	calls   []string
}

func (f *recordingCore) AlterInbound(_ context.Context, req *command.AlterInboundRequest) (*command.AlterInboundResponse, error) {
	op, err := req.Operation.GetInstance()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.Tag == f.failTag {
		return nil, errors.New("refused")
	}
	switch o := op.(type) {
	case *command.RemoveUserOperation:
		f.calls = append(f.calls, "remove "+req.Tag+" "+o.Email)
	case *command.AddUserOperation:
		acc, err := o.User.Account.GetInstance()
		if err != nil {
			return nil, err
		}
		switch a := acc.(type) {
		case *vless.Account:
			f.calls = append(f.calls, fmt.Sprintf("add %s id=%s flow=%s", req.Tag, a.Id, a.Flow))
		case *account.Account:
			f.calls = append(f.calls, fmt.Sprintf("add %s auth=%s", req.Tag, a.Auth))
		}
	}
	return &command.AlterInboundResponse{}, nil
}

func (f *recordingCore) GetInboundUsers(context.Context, *command.GetInboundUserRequest) (*command.GetInboundUserResponse, error) {
	return &command.GetInboundUserResponse{}, nil
}

// startRecordingCore serves core and points the job's API port lookup at it.
func startRecordingCore(t *testing.T, core *recordingCore) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	command.RegisterHandlerServiceServer(server, core)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	binDir := t.TempDir()
	t.Setenv("XUI_BIN_FOLDER", binDir)
	cfg := fmt.Sprintf(`{"inbounds":[{"tag":"api","port":%d}]}`, listener.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(filepath.Join(binDir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Catches an over-limit device being disconnected on one of its inbounds only.
func TestIPLimitDisconnectsEveryEnabledInboundOfTheClient(t *testing.T) {
	setupIntegrationDB(t)
	core := &recordingCore{failTag: "in-broken"}
	startRecordingCore(t, core)

	const email, uuid = "multi@example.com", "33333333-3333-3333-3333-333333333333"
	db := database.GetDB()
	record := &model.ClientRecord{Email: email, UUID: uuid, LimitIP: 1, Enable: true}
	if err := db.Create(record).Error; err != nil {
		t.Fatal(err)
	}
	attach := func(port int, tag string, protocol model.Protocol, flow string, enable bool) {
		t.Helper()
		ib := &model.Inbound{
			Port: port, Tag: tag, Protocol: protocol, Enable: true,
			Settings: fmt.Sprintf(`{"clients":[{"email":%q,"id":%q,"flow":%q,"limitIp":1,"enable":true}]}`, email, uuid, flow),
		}
		if err := db.Create(ib).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(ib).Update("enable", enable).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ClientInbound{ClientId: record.Id, InboundId: ib.Id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	attach(4001, "in-broken", model.VLESS, "", true)
	attach(4002, "in-ws", model.VLESS, "", true)
	attach(4003, "in-reality", model.VLESS, "xtls-rprx-vision", true)
	attach(4004, "in-off", model.VLESS, "", false)
	attach(4005, "in-hy2", model.Hysteria, "", true)

	now := time.Now().Unix()
	seedClientIps(t, email, []model.ClientIpEntry{{IP: "192.0.2.1", Timestamp: now - 10}})
	NewCheckClientIpJob().processObserved(map[string]map[string]int64{
		email: {"192.0.2.1": now - 10, "192.0.2.2": now},
	}, true, true)

	want := []string{
		"remove in-ws " + email, "add in-ws id=" + uuid + " flow=",
		"remove in-reality " + email, "add in-reality id=" + uuid + " flow=xtls-rprx-vision",
		"remove in-hy2 " + email, "add in-hy2 auth=" + uuid,
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if !slices.Equal(core.calls, want) {
		t.Fatalf("core calls = %q, want %q", core.calls, want)
	}
}
