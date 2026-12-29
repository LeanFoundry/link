package service

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	gopsnet "github.com/shirou/gopsutil/v4/net"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

var (
	ErrConnectionNotFound    = errors.New("connection not found")
	ErrConnectionName        = errors.New("connection name must be 1 to 40 characters")
	ErrConnectionSlug        = errors.New("slug must be at most 40 lower-case letters and digits, separated by single hyphens")
	ErrConnectionSlugTaken   = errors.New("slug is already used by another connection")
	ErrConnectionType        = errors.New("type must be ws-cdn, ws-direct or hysteria2")
	ErrConnectionTypeChange  = errors.New("the type of a connection cannot be changed")
	ErrConnectionAddress     = errors.New("address must be a host name or IP address without scheme, path or port")
	ErrConnectionPort        = errors.New("port must be 1 to 65535")
	ErrConnectionInbound     = errors.New("choose an enabled VLESS WebSocket inbound")
	ErrConnectionCertMode    = errors.New("certificate mode must be self-signed or files")
	ErrConnectionCertificate = errors.New("certificate and key files do not load as a pair")
	ErrConnectionOrder       = errors.New("the new order must list every connection exactly once")
	ErrInboundHasConnection  = errors.New("a connection uses this inbound; change or delete the connection instead")
)

const (
	CertModeSelfSigned = "self-signed"
	CertModeFiles      = "files"
)

const (
	maxConnectionNameLength = 40
	maxConnectionSlugLength = 40
	connectionTestTimeout   = 5 * time.Second
)

var (
	connectionSlugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	hostNamePattern       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
)

// connectionWrites serializes connection changes, so checks stay true until the write.
var connectionWrites sync.Mutex

// ConnectionInput is what an admin sets. ListenPort and the certificate apply to Hysteria2 only.
type ConnectionInput struct {
	Name       string               `json:"name"`
	Enabled    bool                 `json:"enabled"`
	Slug       string               `json:"slug"`
	Type       model.ConnectionType `json:"type"`
	InboundId  int                  `json:"inboundId"`
	Address    string               `json:"address"`
	Port       int                  `json:"port"`
	ListenPort int                  `json:"listenPort"`
	CertMode   string               `json:"certMode"`
	CertFile   string               `json:"certFile"`
	KeyFile    string               `json:"keyFile"`
}

type ConnectionView struct {
	model.Connection
	ListenPort int `json:"listenPort" example:"8443"`
}

// ConnectionTestResult is a short status only: the admin picks the target, so no response is relayed.
type ConnectionTestResult struct {
	Ok     bool   `json:"ok" example:"true"`
	Status string `json:"status" example:"ok"`
}

type ConnectionService struct {
	clientService ClientService
	rootCAs       *x509.CertPool // nil trusts the system roots
	corePID       func() int     // nil reads the running core
}

// List returns every connection in display order.
func (s *ConnectionService) List() ([]ConnectionView, error) {
	connections, err := orderedConnections(database.GetDB())
	if err != nil {
		return nil, err
	}
	views := make([]ConnectionView, 0, len(connections))
	for _, connection := range connections {
		view, err := connectionView(connection)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

// Add creates a connection, last in order; Hysteria2 also gets its own inbound, owned by userId.
func (s *ConnectionService) Add(inboundSvc *InboundService, userId int, in ConnectionInput) (ConnectionView, bool, error) {
	connectionWrites.Lock()
	defer connectionWrites.Unlock()

	connection, err := checkConnectionInput(in, nil)
	if err != nil {
		return ConnectionView{}, false, err
	}
	if err := database.GetDB().Model(&model.Connection{}).
		Select("COALESCE(MAX(sort_order), 0) + 1").Scan(&connection.SortOrder).Error; err != nil {
		return ConnectionView{}, false, err
	}
	needRestart := false
	if connection.Type == model.ConnectionHysteria2 {
		needRestart, err = s.addHysteria(inboundSvc, userId, &connection, in.ListenPort)
	} else {
		needRestart, err = s.addWebSocket(inboundSvc, &connection)
	}
	if err != nil {
		return ConnectionView{}, needRestart, err
	}
	view, err := connectionView(connection)
	return view, needRestart, err
}

// Update replaces a connection's settings; the type is fixed and an unchanged certificate is kept.
func (s *ConnectionService) Update(inboundSvc *InboundService, id int, in ConnectionInput) (ConnectionView, bool, error) {
	connectionWrites.Lock()
	defer connectionWrites.Unlock()

	stored, err := findConnection(id)
	if err != nil {
		return ConnectionView{}, false, err
	}
	connection, err := checkConnectionInput(in, &stored)
	if err != nil {
		return ConnectionView{}, false, err
	}
	needRestart := false
	if connection.Type == model.ConnectionHysteria2 {
		needRestart, err = s.updateHysteria(inboundSvc, stored, &connection, in.ListenPort)
	} else {
		needRestart, err = s.updateWebSocket(inboundSvc, stored, &connection)
	}
	if err != nil {
		return ConnectionView{}, needRestart, err
	}
	view, err := connectionView(connection)
	return view, needRestart, err
}

// Delete removes a connection, and the inbound a Hysteria2 one owns; clients stay.
func (s *ConnectionService) Delete(inboundSvc *InboundService, id int) (bool, error) {
	connectionWrites.Lock()
	defer connectionWrites.Unlock()

	connection, err := findConnection(id)
	if err != nil {
		return false, err
	}
	if connection.Type == model.ConnectionHysteria2 {
		return inboundSvc.delInbound(connection.InboundId)
	}
	return false, database.GetDB().Delete(&model.Connection{}, id).Error
}

// Reorder sets the display order from the full list of ids.
func (s *ConnectionService) Reorder(ids []int) error {
	connectionWrites.Lock()
	defer connectionWrites.Unlock()

	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		var stored []int
		if err := tx.Model(&model.Connection{}).Order("id").Pluck("id", &stored).Error; err != nil {
			return err
		}
		if !slices.Equal(slices.Sorted(slices.Values(ids)), stored) {
			return ErrConnectionOrder
		}
		for i, id := range ids {
			if err := tx.Model(&model.Connection{}).Where("id = ?", id).Update("sort_order", i+1).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// Test checks a connection as far as the server itself can.
func (s *ConnectionService) Test(ctx context.Context, id int) (ConnectionTestResult, error) {
	connection, err := findConnection(id)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	inbound, err := (&InboundService{}).GetInbound(connection.InboundId)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	if connection.Type == model.ConnectionHysteria2 {
		return s.testHysteria(ctx, connection, inbound)
	}
	return s.testWebSocket(ctx, connection, inbound), nil
}

// testWebSocket upgrades to the public address with exactly what a profile would send.
func (s *ConnectionService) testWebSocket(ctx context.Context, connection model.Connection, inbound *model.Inbound) ConnectionTestResult {
	unsupported := ConnectionTestResult{Status: "the inbound is not a TLS WebSocket endpoint"}
	outbound, ok := SingboxOutbound(connectionLink(VPNProfile{
		Address: connection.Address, Port: connection.Port, UUID: uuid.NewString(), Email: "connection-test",
	}, inbound))
	if !ok {
		return unsupported
	}
	transport, _ := outbound["transport"].(map[string]any)
	headers, isWS := transport["headers"].(map[string]string)
	tlsOptions, isTLS := outbound["tls"].(map[string]any)
	if !isWS || !isTLS {
		return unsupported
	}
	path, _ := transport["path"].(string)
	serverName, _ := tlsOptions["server_name"].(string)
	target, err := url.Parse("wss://" + net.JoinHostPort(connection.Address, strconv.Itoa(connection.Port)) +
		"/" + strings.TrimPrefix(path, "/"))
	if err != nil {
		return unsupported
	}

	ctx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{ServerName: serverName, RootCAs: s.rootCAs}}
	conn, response, err := dialer.DialContext(ctx, target.String(), http.Header{"Host": {headers["Host"]}})
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	var certificateError *tls.CertificateVerificationError
	var netError net.Error
	switch {
	case err == nil:
		conn.Close()
		return ConnectionTestResult{Ok: true, Status: "ok"}
	case errors.As(err, &certificateError):
		return ConnectionTestResult{Status: "TLS certificate rejected"}
	case response != nil:
		return ConnectionTestResult{Status: "HTTP " + strconv.Itoa(response.StatusCode)}
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netError) && netError.Timeout():
		return ConnectionTestResult{Status: "timed out"}
	default:
		return ConnectionTestResult{Status: "could not connect"}
	}
}

// testHysteria checks the listener and certificate; UDP reachability cannot be proved from here.
func (s *ConnectionService) testHysteria(ctx context.Context, connection model.Connection, inbound *model.Inbound) (ConnectionTestResult, error) {
	if !connection.Enabled || !inbound.Enable {
		return ConnectionTestResult{Status: "the inbound is disabled"}, nil
	}
	corePID := s.corePID
	if corePID == nil {
		corePID = runningCorePID
	}
	pid := corePID()
	if pid == 0 {
		return ConnectionTestResult{Status: "Xray is not running"}, nil
	}
	sockets, err := gopsnet.ConnectionsPidWithContext(ctx, "udp", int32(pid))
	if err != nil {
		return ConnectionTestResult{}, err
	}
	if !slices.ContainsFunc(sockets, func(c gopsnet.ConnectionStat) bool { return c.Laddr.Port == uint32(inbound.Port) }) {
		return ConnectionTestResult{Status: "Xray does not have the UDP port open"}, nil
	}
	leaf, err := inboundCertificate(inbound.StreamSettings)
	switch {
	case err != nil:
		return ConnectionTestResult{Status: "certificate does not load"}, nil
	case time.Now().After(leaf.NotAfter):
		return ConnectionTestResult{Status: "certificate has expired"}, nil
	case time.Now().Before(leaf.NotBefore):
		return ConnectionTestResult{Status: "certificate is not valid yet"}, nil
	}
	return ConnectionTestResult{Ok: true, Status: "port open and certificate valid; reachability from outside not tested"}, nil
}

func runningCorePID() int {
	if process := currentXrayProcess(); process != nil {
		return process.Pid()
	}
	return 0
}

// addWebSocket also puts every device on the inbound, or their URLs for it would answer 404.
func (s *ConnectionService) addWebSocket(inboundSvc *InboundService, connection *model.Connection) (bool, error) {
	db := database.GetDB()
	lifted, err := inboundTakesAnyHost(connection.InboundId)
	if err != nil {
		return false, err
	}
	if err := db.Create(connection).Error; err != nil {
		return false, err
	}
	needRestart, err := s.attachDevices(inboundSvc, connection.InboundId)
	if err != nil {
		return needRestart, errors.Join(err, db.Delete(&model.Connection{}, connection.Id).Error)
	}
	lift, err := inboundTakesAnyHost(connection.InboundId)
	return needRestart || lift != lifted, err
}

func inboundTakesAnyHost(inboundId int) (bool, error) {
	inbound, err := (&InboundService{}).GetInbound(inboundId)
	if err != nil {
		return false, err
	}
	return connectionsNeedAnyHost(database.GetDB(), inboundId, unmarshalStreamSettings(inbound.StreamSettings))
}

func (s *ConnectionService) updateWebSocket(inboundSvc *InboundService, stored model.Connection, connection *model.Connection) (bool, error) {
	db := database.GetDB()
	lifted, err := inboundTakesAnyHost(connection.InboundId)
	if err != nil {
		return false, err
	}
	if err := db.Save(connection).Error; err != nil {
		return false, err
	}
	needRestart := false
	if connection.InboundId != stored.InboundId {
		if needRestart, err = s.attachDevices(inboundSvc, connection.InboundId); err != nil {
			return needRestart, errors.Join(err, db.Save(&stored).Error)
		}
	}
	lift, err := inboundTakesAnyHost(connection.InboundId)
	return needRestart || lift != lifted, err
}

func (s *ConnectionService) addHysteria(inboundSvc *InboundService, userId int, connection *model.Connection, listenPort int) (bool, error) {
	stream, err := hysteriaStreamSettings(connection)
	if err != nil {
		return false, err
	}
	if listenPort == 0 {
		listenPort = connection.Port
	}
	inbound, needRestart, err := inboundSvc.AddInbound(&model.Inbound{
		UserId: userId, Remark: connection.Name, Enable: connection.Enabled, Port: listenPort,
		Protocol: model.Hysteria, Settings: `{"version":2,"clients":[]}`, StreamSettings: stream,
		// routeOnly: domain and protocol rules apply, but the traffic still goes to the address asked for.
		Sniffing:     `{"enabled":true,"destOverride":["http","tls","quic"],"routeOnly":true}`,
		TrafficReset: "never",
	})
	if err != nil {
		return false, err
	}
	connection.InboundId = inbound.Id
	err = database.GetDB().Create(connection).Error
	if err == nil {
		var restart bool
		restart, err = s.attachDevices(inboundSvc, inbound.Id)
		// The core does not hold a disabled inbound, so its users need no restart.
		needRestart = needRestart || restart && connection.Enabled
	}
	if err != nil {
		undoRestart, undoErr := inboundSvc.delInbound(inbound.Id)
		return needRestart || undoRestart, errors.Join(err, undoErr)
	}
	return needRestart, nil
}

func (s *ConnectionService) attachDevices(inboundSvc *InboundService, inboundId int) (bool, error) {
	var emails []string
	if err := database.GetDB().Model(&model.ClientRecord{}).
		Joins("JOIN devices ON devices.client_id = clients.id").
		Order("clients.id").Pluck("clients.email", &emails).Error; err != nil {
		return false, err
	}
	result, needRestart, err := s.clientService.BulkAttach(inboundSvc, emails, []int{inboundId})
	if err == nil && len(result.Errors) > 0 {
		err = errors.New(strings.Join(result.Errors, "; "))
	}
	return needRestart, err
}

func (s *ConnectionService) updateHysteria(inboundSvc *InboundService, stored model.Connection, connection *model.Connection, listenPort int) (bool, error) {
	inbound, err := inboundSvc.GetInbound(stored.InboundId)
	if err != nil {
		return false, err
	}
	next := *inbound
	next.Remark = connection.Name
	if listenPort != 0 {
		next.Port = listenPort
	}
	// Only a changed certificate choice replaces it: installed profiles pin the key.
	if connection.CertMode != stored.CertMode || connection.CertFile != stored.CertFile || connection.KeyFile != stored.KeyFile {
		if next.StreamSettings, err = hysteriaStreamSettings(connection); err != nil {
			return false, err
		}
	}

	db := database.GetDB()
	if err := db.Save(connection).Error; err != nil {
		return false, err
	}
	needRestart := false
	original := *inbound
	changed := next.Remark != inbound.Remark || next.Port != inbound.Port || next.StreamSettings != inbound.StreamSettings
	if changed {
		_, needRestart, err = inboundSvc.updateInbound(&next)
	}
	if err == nil && connection.Enabled != original.Enable {
		var restart bool
		restart, err = inboundSvc.setInboundEnable(original.Id, connection.Enabled)
		needRestart = needRestart || restart
		if err != nil && changed {
			_, restart, undoErr := inboundSvc.updateInbound(&original)
			needRestart = needRestart || restart
			err = errors.Join(err, undoErr)
		}
	}
	if err != nil {
		return needRestart, errors.Join(err, db.Save(&stored).Error)
	}
	return needRestart, nil
}

// checkConnectionInput returns the row to store; stored is nil for a new connection.
func checkConnectionInput(in ConnectionInput, stored *model.Connection) (model.Connection, error) {
	connection := model.Connection{
		Name: strings.TrimSpace(in.Name), Enabled: in.Enabled, Slug: in.Slug, Type: in.Type,
		Address: in.Address, Port: in.Port,
	}
	if stored != nil {
		connection.Id, connection.SortOrder, connection.InboundId = stored.Id, stored.SortOrder, stored.InboundId
		connection.PublicKeySha256 = stored.PublicKeySha256
		if in.Type != stored.Type {
			return connection, ErrConnectionTypeChange
		}
	}
	switch {
	case connection.Name == "" || utf8.RuneCountInString(connection.Name) > maxConnectionNameLength:
		return connection, ErrConnectionName
	case len(in.Slug) > maxConnectionSlugLength || !connectionSlugPattern.MatchString(in.Slug):
		return connection, ErrConnectionSlug
	case !validConnectionAddress(in.Address):
		return connection, ErrConnectionAddress
	case in.Port < 1 || in.Port > 65535:
		return connection, ErrConnectionPort
	}
	var sameSlug int64
	if err := database.GetDB().Model(&model.Connection{}).
		Where("slug = ? AND id <> ?", in.Slug, connection.Id).Count(&sameSlug).Error; err != nil {
		return connection, err
	}
	if sameSlug > 0 {
		return connection, ErrConnectionSlugTaken
	}

	switch in.Type {
	case model.ConnectionWSCDN, model.ConnectionWSDirect:
		// A connection being switched off may keep pointing at an inbound that is off.
		mustBeEnabled := stored == nil || in.Enabled || in.InboundId != stored.InboundId
		inbound, err := (&InboundService{}).GetInbound(in.InboundId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return connection, ErrConnectionInbound
		}
		if err != nil {
			return connection, err
		}
		if !isVlessWebSocket(inbound) || inbound.NodeID != nil || mustBeEnabled && !inbound.Enable {
			return connection, ErrConnectionInbound
		}
		connection.InboundId = inbound.Id
	case model.ConnectionHysteria2:
		if in.ListenPort < 0 || in.ListenPort > 65535 {
			return connection, ErrConnectionPort
		}
		switch in.CertMode {
		case CertModeSelfSigned:
		case CertModeFiles:
			connection.CertFile, connection.KeyFile = in.CertFile, in.KeyFile
		default:
			return connection, ErrConnectionCertMode
		}
		connection.CertMode = in.CertMode
	default:
		return connection, ErrConnectionType
	}
	return connection, nil
}

func validConnectionAddress(address string) bool {
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip.Zone() == ""
	}
	return len(address) <= 253 && hostNamePattern.MatchString(address)
}

// connectionsNeedAnyHost reports whether a connection of the inbound sends another Host than the
// inbound's own, the only one the core accepts. Switched-off ones count: turning one on changes nothing.
func connectionsNeedAnyHost(tx *gorm.DB, inboundId int, stream map[string]any) (bool, error) {
	ws, _ := stream["wsSettings"].(map[string]any)
	host, _ := ws["host"].(string)
	if host == "" {
		return false, nil
	}
	var connections []model.Connection
	if err := tx.Where("inbound_id = ?", inboundId).Find(&connections).Error; err != nil {
		return false, err
	}
	return slices.ContainsFunc(connections, func(c model.Connection) bool {
		return net.ParseIP(c.Address) == nil && !strings.EqualFold(c.Address, host) && ownEndpoint(stream, c.Address, c.Port) == nil
	}), nil
}

// acceptConnectionHosts lifts the core's Host check when the inbound's connections need it.
func acceptConnectionHosts(tx *gorm.DB, inboundId int, stream map[string]any) (bool, error) {
	lift, err := connectionsNeedAnyHost(tx, inboundId, stream)
	if lift {
		delete(stream["wsSettings"].(map[string]any), "host")
	}
	return lift, err
}

func isVlessWebSocket(inbound *model.Inbound) bool {
	network, _ := inboundStreamHints(inbound.StreamSettings)
	return inbound.Protocol == model.VLESS && (network == "ws" || network == "websocket")
}

// hysteriaStreamSettings builds the inbound's transport and sets the connection's pin.
func hysteriaStreamSettings(connection *model.Connection) (string, error) {
	var certificate map[string]any
	connection.PublicKeySha256 = ""
	if connection.CertMode == CertModeFiles {
		if _, err := tls.LoadX509KeyPair(connection.CertFile, connection.KeyFile); err != nil {
			return "", fmt.Errorf("%w: %w", ErrConnectionCertificate, err)
		}
		certificate = map[string]any{"certificateFile": connection.CertFile, "keyFile": connection.KeyFile}
	} else {
		certPEM, keyPEM, err := selfSignedCertificate(connection.Address, time.Now().AddDate(selfSignedYears, 0, 0))
		if err != nil {
			return "", err
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(pair.Leaf.RawSubjectPublicKeyInfo)
		connection.PublicKeySha256 = base64.StdEncoding.EncodeToString(sum[:])
		lines := func(pem []byte) []string { return strings.Split(strings.TrimSpace(string(pem)), "\n") }
		certificate = map[string]any{"certificate": lines(certPEM), "key": lines(keyPEM)}
	}
	raw, err := json.MarshalIndent(map[string]any{
		"network":          "hysteria",
		"security":         "tls",
		"tlsSettings":      map[string]any{"alpn": []string{"h3"}, "certificates": []any{certificate}},
		"hysteriaSettings": map[string]any{"version": 2},
	}, "", "  ")
	return string(raw), err
}

// inboundCertificate loads the pair the inbound serves, inline or from its files.
func inboundCertificate(streamSettings string) (*x509.Certificate, error) {
	var stream struct {
		TLSSettings struct {
			Certificates []struct {
				Certificate     []string `json:"certificate"`
				Key             []string `json:"key"`
				CertificateFile string   `json:"certificateFile"`
				KeyFile         string   `json:"keyFile"`
			} `json:"certificates"`
		} `json:"tlsSettings"`
	}
	if err := json.Unmarshal([]byte(streamSettings), &stream); err != nil {
		return nil, err
	}
	if len(stream.TLSSettings.Certificates) == 0 {
		return nil, ErrConnectionCertificate
	}
	certificate := stream.TLSSettings.Certificates[0]
	var pair tls.Certificate
	var err error
	if certificate.CertificateFile != "" {
		pair, err = tls.LoadX509KeyPair(certificate.CertificateFile, certificate.KeyFile)
	} else {
		pair, err = tls.X509KeyPair(
			[]byte(strings.Join(certificate.Certificate, "\n")), []byte(strings.Join(certificate.Key, "\n")))
	}
	if err != nil {
		return nil, err
	}
	return pair.Leaf, nil
}

func orderedConnections(db *gorm.DB) ([]model.Connection, error) {
	var connections []model.Connection
	err := db.Order("sort_order, id").Find(&connections).Error
	return connections, err
}

func findConnection(id int) (model.Connection, error) {
	var connection model.Connection
	err := database.GetDB().First(&connection, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrConnectionNotFound
	}
	return connection, err
}

func connectionView(connection model.Connection) (ConnectionView, error) {
	var listenPort int
	err := database.GetDB().Model(&model.Inbound{}).Select("port").
		Where("id = ?", connection.InboundId).Scan(&listenPort).Error
	return ConnectionView{Connection: connection, ListenPort: listenPort}, err
}

func connectionsUsing(db *gorm.DB, inboundId int) ([]model.Connection, error) {
	var connections []model.Connection
	err := db.Where("inbound_id = ?", inboundId).Order("sort_order, id").Find(&connections).Error
	return connections, err
}

// refuseIfConnectionUses stops an inbound delete or toggle from stranding a connection.
func refuseIfConnectionUses(inboundId int, only ...model.ConnectionType) error {
	connections, err := connectionsUsing(database.GetDB(), inboundId)
	if err != nil {
		return err
	}
	for _, connection := range connections {
		if len(only) == 0 || slices.Contains(only, connection.Type) {
			return fmt.Errorf("%w: %s", ErrInboundHasConnection, connection.Name)
		}
	}
	return nil
}

// refuseEditThatStrands: a Hysteria2 inbound is edited through its connection only, and a
// shared one must stay a VLESS WebSocket inbound.
func refuseEditThatStrands(next *model.Inbound) error {
	if isVlessWebSocket(next) {
		return refuseIfConnectionUses(next.Id, model.ConnectionHysteria2)
	}
	return refuseIfConnectionUses(next.Id)
}
