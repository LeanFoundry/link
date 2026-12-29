package service

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

var (
	ErrDeviceNotFound  = errors.New("device not found")
	ErrDeviceName      = errors.New("device name must be 1 to 40 characters without control characters")
	ErrDeviceLimit     = errors.New("device limit reached")
	ErrDeviceDisabled  = errors.New("a device is disabled by an administrator")
	ErrDeviceExpired   = errors.New("a device has expired")
	ErrDeviceOverQuota = errors.New("a device is over its traffic limit")
	ErrDeviceHasLimits = errors.New("only an administrator can remove a device whose limits would be lost")
)

const (
	maxDeviceNameLength = 40
	firstDeviceName     = "First device"
)

// Not "#": the panel puts emails into URL paths unencoded, where "#" cuts them off.
const deviceEmailSeparator = "~"

var newDeviceSuffix = func() string { return random.NumLower(4) }

// deviceOwnerLocks serializes each owner's adds and removes, so checks stay true until the write.
var deviceOwnerLocks sync.Map

// OwnedDevice is one of a person's devices with the client that carries it.
type OwnedDevice struct {
	Device model.Device
	Client model.ClientRecord
}

type DeviceService struct {
	clientService ClientService
}

// List returns the owner's devices, oldest first.
func (s *DeviceService) List(owner string) ([]OwnedDevice, error) {
	db := database.GetDB()
	var devices []model.Device
	if err := db.Joins("JOIN clients ON clients.id = devices.client_id").
		Where("devices.owner_email = ?", deviceOwner(owner)).
		Order("devices.created_at, devices.id").Find(&devices).Error; err != nil {
		return nil, err
	}
	owned := make([]OwnedDevice, 0, len(devices))
	for _, device := range devices {
		client, err := s.clientService.GetByID(device.ClientId)
		if err != nil {
			return nil, err
		}
		owned = append(owned, OwnedDevice{Device: device, Client: *client})
	}
	return owned, nil
}

// Add creates a client and its device row; the bool asks for an Xray restart.
func (s *DeviceService) Add(inboundSvc *InboundService, owner, name string, limit int, inboundIds []int) (model.Device, bool, error) {
	name, err := deviceName(name)
	if err != nil {
		return model.Device{}, false, err
	}
	owner = deviceOwner(owner)
	defer lockDeviceOwner(owner)()
	owned, err := s.List(owner)
	if err != nil {
		return model.Device{}, false, err
	}
	if err := AddRefusal(owned, limit); err != nil {
		return model.Device{}, false, err
	}
	return s.create(inboundSvc, owner, name, owned, inboundIds)
}

// EnsureFirst gives an owner without devices the client stored under exactly their email,
// else, when create is set, a new device. The bool asks for an Xray restart.
func (s *DeviceService) EnsureFirst(inboundSvc *InboundService, owner string, create bool, inboundIds []int) (bool, error) {
	owner = deviceOwner(owner)
	defer lockDeviceOwner(owner)()
	owned, err := s.List(owner)
	if err != nil || len(owned) > 0 {
		return false, err
	}
	var unowned []model.ClientRecord
	if err := database.GetDB().Where("LOWER(email) = ? AND id NOT IN (SELECT client_id FROM devices)", owner).
		Order("id").Limit(1).Find(&unowned).Error; err != nil {
		return false, err
	}
	if len(unowned) > 0 {
		if err := database.GetDB().Create(&model.Device{OwnerEmail: owner, Name: firstDeviceName, ClientId: unowned[0].Id}).Error; err != nil {
			return false, err
		}
		return s.joinConnections(inboundSvc, unowned[0])
	}
	if !create || len(inboundIds) == 0 {
		return false, nil
	}
	_, needRestart, err := s.create(inboundSvc, owner, firstDeviceName, nil, inboundIds)
	return needRestart, err
}

// joinConnections attaches an adopted client to every connection's inbound; one an admin
// detached from every inbound stays detached.
func (s *DeviceService) joinConnections(inboundSvc *InboundService, client model.ClientRecord) (bool, error) {
	attached, err := s.clientService.GetInboundIdsForRecord(client.Id)
	if err != nil || len(attached) == 0 {
		return false, err
	}
	var inboundIds []int
	if err := database.GetDB().Model(&model.Connection{}).Distinct().Order("inbound_id").Pluck("inbound_id", &inboundIds).Error; err != nil {
		return false, err
	}
	result, needRestart, err := s.clientService.BulkAttach(inboundSvc, []string{client.Email}, inboundIds)
	if err == nil && len(result.Errors) > 0 {
		err = errors.New(strings.Join(result.Errors, "; "))
	}
	return needRestart, err
}

// create makes the client and device row; the caller holds the owner's lock.
func (s *DeviceService) create(inboundSvc *InboundService, owner, name string, owned []OwnedDevice, inboundIds []int) (model.Device, bool, error) {
	var err error
	client := model.Client{Enable: true}
	if len(owned) > 0 {
		first := owned[0].Client
		client.Flow = first.Flow
		client.LimitIP = first.LimitIP
		client.TotalGB = first.TotalGB
		client.ExpiryTime = inheritedExpiry(owned)
		client.Reset = first.Reset
		client.ResetDay = first.ResetDay
		client.ResetWeekday = first.ResetWeekday
		client.ResetMax = first.ResetMax
		client.TrafficReset = first.TrafficReset
		client.TrafficResetDay = first.TrafficResetDay
	}
	if client.Email, err = freeDeviceEmail(owner); err != nil {
		return model.Device{}, false, err
	}
	client.SubID = random.NumLower(16)

	needRestart, err := s.clientService.Create(inboundSvc, &ClientCreatePayload{Client: client, InboundIds: inboundIds})
	device := model.Device{OwnerEmail: owner, Name: name}
	if err == nil {
		err = s.linkDevice(&device, client.Email)
	}
	if err != nil {
		undoRestart, undoErr := s.discardClient(inboundSvc, client.Email, client.SubID)
		return model.Device{}, needRestart || undoRestart, errors.Join(err, undoErr)
	}
	return device, needRestart, nil
}

// Rename changes the device's name only; its client is not touched.
func (s *DeviceService) Rename(owner string, id int, name string) error {
	name, err := deviceName(name)
	if err != nil {
		return err
	}
	owned, err := s.List(owner)
	if err != nil {
		return err
	}
	if _, err := findDevice(owned, id); err != nil {
		return err
	}
	return database.GetDB().Model(&model.Device{}).Where("id = ?", id).Update("name", name).Error
}

// Remove deletes the device's client, and the device row with it.
func (s *DeviceService) Remove(inboundSvc *InboundService, owner string, id int) (bool, error) {
	owner = deviceOwner(owner)
	defer lockDeviceOwner(owner)()
	owned, err := s.List(owner)
	if err != nil {
		return false, err
	}
	device, err := findDevice(owned, id)
	if err != nil {
		return false, err
	}
	if err := RemoveRefusal(owned, device.ClientId); err != nil {
		return false, err
	}
	return s.clientService.Delete(inboundSvc, device.ClientId, false)
}

func (s *DeviceService) linkDevice(device *model.Device, email string) error {
	record, err := s.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		return err
	}
	device.ClientId = record.Id
	return database.GetDB().Create(device).Error
}

// discardClient deletes what a failed add left behind, matched on its own subId.
func (s *DeviceService) discardClient(inboundSvc *InboundService, email, subID string) (bool, error) {
	var records []model.ClientRecord
	if err := database.GetDB().Where("email = ? AND sub_id = ?", email, subID).Find(&records).Error; err != nil {
		return false, err
	}
	if len(records) == 0 {
		return false, nil
	}
	return s.clientService.Delete(inboundSvc, records[0].Id, false)
}

// moveRenamedDevice hands a client that carried its owner's own email to the person the
// new email names, once the client row is renamed.
func moveRenamedDevice(tx *gorm.DB, oldEmail, newEmail string) error {
	return tx.Model(&model.Device{}).
		Where("owner_email = ? AND client_id IN (SELECT id FROM clients WHERE email = ?)", deviceOwner(oldEmail), newEmail).
		Update("owner_email", ownerNamedBy(newEmail)).Error
}

// ownerNamedBy drops the suffix an added device's email carries after the owner's address.
func ownerNamedBy(email string) string {
	owner := deviceOwner(email)
	at := strings.LastIndex(owner, "@")
	if i := strings.LastIndex(owner, deviceEmailSeparator); at >= 0 && i > at {
		owner = owner[:i]
	}
	return owner
}

func deviceOwner(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func lockDeviceOwner(owner string) (unlock func()) {
	lock, _ := deviceOwnerLocks.LoadOrStore(owner, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func deviceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxDeviceNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrDeviceName
	}
	return name, nil
}

func findDevice(owned []OwnedDevice, id int) (model.Device, error) {
	i := slices.IndexFunc(owned, func(d OwnedDevice) bool { return d.Device.Id == id })
	if i < 0 {
		return model.Device{}, ErrDeviceNotFound
	}
	return owned[i].Device, nil
}

// AddRefusal is why the owner of these devices may not add another, or nil.
func AddRefusal(owned []OwnedDevice, limit int) error {
	if err := checkDevicesNotBlocked(owned); err != nil {
		return err
	}
	if len(owned) >= limit {
		return ErrDeviceLimit
	}
	return nil
}

// RemoveRefusal is why the owner may not remove the device carried by clientID, or nil.
func RemoveRefusal(owned []OwnedDevice, clientID int) error {
	if err := checkDevicesNotBlocked(owned); err != nil {
		return err
	}
	if removalShedsLimits(owned, clientID) {
		return ErrDeviceHasLimits
	}
	return nil
}

// DeviceStatus is "active", "disabled", "expired" or "overQuota".
func DeviceStatus(d OwnedDevice) (string, error) {
	err := checkDevicesNotBlocked([]OwnedDevice{d})
	switch {
	case errors.Is(err, ErrDeviceDisabled):
		return "disabled", nil
	case errors.Is(err, ErrDeviceExpired), d.Client.ExpiryTime > 0 && d.Client.ExpiryTime <= time.Now().UnixMilli():
		return "expired", nil
	case errors.Is(err, ErrDeviceOverQuota):
		return "overQuota", nil
	case err != nil:
		return "", err
	case !d.Client.Enable:
		return "disabled", nil
	}
	return "active", nil
}

// inheritedExpiry is what a new device copies: the first device's expiry, unless its "days after
// first use" have not started while another device's have, which would renew that time.
func inheritedExpiry(owned []OwnedDevice) int64 {
	expiry := owned[0].Client.ExpiryTime
	if expiry >= 0 {
		return expiry
	}
	for _, d := range owned {
		if e := d.Client.ExpiryTime; e > 0 && (expiry < 0 || e < expiry) {
			expiry = e
		}
	}
	return expiry
}

// removalShedsLimits: a re-added device starts at zero usage, and copies the remaining
// limits only from another device.
func removalShedsLimits(owned []OwnedDevice, clientID int) bool {
	i := slices.IndexFunc(owned, func(d OwnedDevice) bool { return d.Client.Id == clientID })
	if i < 0 {
		return false
	}
	removed := owned[i].Client
	rest := slices.Concat(owned[:i], owned[i+1:])
	if len(rest) == 0 {
		return removed.TotalGB > 0 || removed.ExpiryTime != 0 || removed.LimitIP > 0
	}
	return removed.TotalGB > 0 || removed.ExpiryTime > 0 && inheritedExpiry(rest) < 0
}

// checkDevicesNotBlocked stops a delete and re-add from undoing a block or a used-up quota.
func checkDevicesNotBlocked(owned []OwnedDevice) error {
	now := time.Now().UnixMilli()
	emails := make([]string, 0, len(owned))
	for _, d := range owned {
		if d.Client.DisabledByOperator {
			return ErrDeviceDisabled
		}
		if d.Client.ExpiryTime > 0 && d.Client.ExpiryTime <= now {
			return ErrDeviceExpired
		}
		emails = append(emails, d.Client.Email)
	}
	var traffics []xray.ClientTraffic
	if err := database.GetDB().Where("email IN ?", emails).Find(&traffics).Error; err != nil {
		return err
	}
	for _, t := range traffics {
		if t.ExpiryTime > 0 && t.ExpiryTime <= now {
			return ErrDeviceExpired
		}
		if t.Total > 0 && t.Up+t.Down >= t.Total {
			return ErrDeviceOverQuota
		}
	}
	return nil
}

// freeDeviceEmail skips emails that still have a client or leftover usage.
func freeDeviceEmail(owner string) (string, error) {
	for {
		email := owner + deviceEmailSeparator + newDeviceSuffix()
		var clients, traffics int64
		if err := whereEmailIn(database.GetDB().Model(&model.ClientRecord{}), []string{email}).Count(&clients).Error; err != nil {
			return "", err
		}
		if err := whereEmailIn(database.GetDB().Model(&xray.ClientTraffic{}), []string{email}).Count(&traffics).Error; err != nil {
			return "", err
		}
		if clients+traffics == 0 {
			return email, nil
		}
	}
}
