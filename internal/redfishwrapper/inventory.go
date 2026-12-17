package redfishwrapper

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"

	"github.com/bmc-toolbox/common"
	"github.com/stmcginnis/gofish/schemas"
)

var (
	// KnownChassisOdataIDs lists the Chassis Odata IDs known to be supported.
	KnownChassisOdataIDs = []string{
		// Dells
		"/redfish/v1/Chassis/Enclosure.Internal.0-1",
		"/redfish/v1/Chassis/System.Embedded.1",
		"/redfish/v1/Chassis/Enclosure.Internal.0-1:NonRAID.Integrated.1-1",
		// Supermicro
		"/redfish/v1/Chassis/1",
		// MegaRAC/ARockRack
		"/redfish/v1/Chassis/Self",
		// OpenBMC on ASRock
		"/redfish/v1/Chassis/ASRock_ROMED8HM3",
	}
)

// TODO: consider removing this
func (c *Client) compatibleOdataID(odataID string, knownOdataIDs []string) bool {
	for _, url := range knownOdataIDs {
		if url == odataID {
			return true
		}
	}

	return false
}

// Inventory collects hardware inventory and firmware information for the device.
func (c *Client) Inventory(ctx context.Context, failOnError bool) (device *common.Device, err error) {
	updateService, err := c.UpdateService()
	if err != nil && failOnError {
		return nil, errors.Wrap(bmclibErrs.ErrRedfishSoftwareInventory, err.Error())
	}

	softwareInventory := []*schemas.SoftwareInventory{}

	if updateService != nil {
		// nolint
		softwareInventory, err = updateService.FirmwareInventory()
		if err != nil && failOnError {
			return nil, errors.Wrap(bmclibErrs.ErrRedfishSoftwareInventory, err.Error())
		}
	}

	// initialize device to be populated with inventory
	newDevice := common.NewDevice()
	device = &newDevice

	// populate device Chassis components attributes
	err = c.chassisAttributes(ctx, device, failOnError, softwareInventory)
	if err != nil && failOnError {
		return nil, err
	}

	// populate device System components attributes
	err = c.systemAttributes(device, failOnError, softwareInventory)
	if err != nil && failOnError {
		return nil, err
	}

	// populate device BMC component attributes
	err = c.bmcAttributes(ctx, device, softwareInventory)
	if err != nil && failOnError {
		return nil, err
	}

	return device, nil
}

// ChassisInventory collects hardware and firmware inventory for every system in the chassis.
func (c *Client) ChassisInventory(ctx context.Context, failOnError bool) (chassis *common.Chassis, err error) {
	updateService, err := c.UpdateService()
	if err != nil && failOnError {
		return nil, errors.Wrap(bmclibErrs.ErrRedfishSoftwareInventory, err.Error())
	}

	softwareInventory := []*schemas.SoftwareInventory{}

	if updateService != nil {
		// nolint
		softwareInventory, err = updateService.FirmwareInventory()
		if err != nil && failOnError {
			return nil, errors.Wrap(bmclibErrs.ErrRedfishSoftwareInventory, err.Error())
		}
	}

	// initialize chassis to be populated with inventory
	newChassis := common.NewChassis()
	chassis = &newChassis

	// populate one device per System
	err = c.chassisSystemAttributes(chassis, failOnError, softwareInventory)
	if err != nil && failOnError {
		return nil, err
	}

	return chassis, nil
}

// DeviceVendorModel returns the device vendor and model attributes

// bmcManager returns the BMC that manages the selected system, or nil when no
// manager of type BMC manages it.
//
// A service with a single manager needs no system selection. Otherwise the BMC
// is looked up in the system's ManagedBy links first, then in each manager's
// ManagerForServers links, since some firmware fills only one side. A service
// with several systems needs a system name to select one.
func (c *Client) bmcManager(ctx context.Context) (*schemas.Manager, error) {
	managers, err := c.Managers(ctx)
	if err != nil {
		return nil, err
	}

	isBMC := func(m *schemas.Manager) bool { return m != nil && m.ManagerType == "BMC" }

	if len(managers) == 1 {
		if isBMC(managers[0]) {
			return managers[0], nil
		}
		return nil, nil
	}

	sys, err := c.System()
	if err != nil {
		return nil, err
	}

	managedBy, err := sys.ManagedBy()
	if err != nil {
		return nil, err
	}

	for _, m := range managedBy {
		if isBMC(m) {
			return m, nil
		}
	}

	for _, m := range managers {
		if !isBMC(m) {
			continue
		}

		servers, err := m.ManagerForServers()
		if err != nil {
			return nil, err
		}

		for _, s := range servers {
			if s != nil && s.ODataID == sys.ODataID {
				return m, nil
			}
		}
	}

	return nil, nil
}

// bmcAttributes collects the attributes of the BMC that manages the selected system.
func (c *Client) bmcAttributes(ctx context.Context, device *common.Device, softwareInventory []*schemas.SoftwareInventory) (err error) {
	manager, err := c.bmcManager(ctx)
	if err != nil {
		return err
	}

	if manager == nil {
		return nil
	}

	device.BMC = &common.BMC{
		Common: common.Common{
			Description: manager.Description,
			Vendor:      device.Vendor,
			Model:       device.Model,
			Status: &common.Status{
				Health: string(manager.Status.Health),
				State:  string(manager.Status.State),
			},
			Firmware: &common.Firmware{
				Installed: manager.FirmwareVersion,
			},
		},

		ID: manager.ID,
	}

	// include additional firmware attributes from redfish firmware inventory
	c.firmwareAttributes("", device.BMC.ID, device.BMC.Firmware, softwareInventory)

	// collect the BMC's own management network interface(s), distinct from
	// the host NICs collected via ComputerSystem in collectNICs.
	c.collectBMCNIC(manager, device.BMC)

	return nil
}

// chassisAttributes populates the device chassis attributes
func (c *Client) chassisAttributes(ctx context.Context, device *common.Device, failOnError bool, softwareInventory []*schemas.SoftwareInventory) (err error) {
	chassis, err := c.Chassis(ctx)
	if err != nil {
		return err
	}

	compatible := 0
	for _, ch := range chassis {
		if !c.compatibleOdataID(ch.ODataID, KnownChassisOdataIDs) {
			continue
		}

		compatible++

		err = c.collectEnclosure(ch, device, softwareInventory)
		if err != nil && failOnError {
			return err
		}

		err = c.collectMainboard(ch, device, softwareInventory)
		if err != nil && failOnError {
			return err
		}

		err = c.collectPSUs(ch, device, softwareInventory)
		if err != nil && failOnError {
			return err
		}
	}

	err = c.collectCPLDs(device, softwareInventory)
	if err != nil && failOnError {
		return err
	}

	if compatible == 0 {
		return bmclibErrs.ErrRedfishChassisOdataID
	}

	return nil
}

func (c *Client) systemAttributes(device *common.Device, failOnError bool, softwareInventory []*schemas.SoftwareInventory) (err error) {
	sys, err := c.System()
	if err != nil {
		return err
	}

	if sys.Manufacturer != "" && sys.Model != "" && sys.SerialNumber != "" {
		device.Vendor = sys.Manufacturer
		device.Model = sys.Model
		device.Serial = sys.SerialNumber
	}

	type collectorFuncs []func(
		sys *schemas.ComputerSystem,
		device *common.Device,
		softwareInventory []*schemas.SoftwareInventory,
	) error

	// slice of collector methods
	funcs := collectorFuncs{
		c.collectCPUs,
		c.collectDIMMs,
		c.collectDrives,
		c.collectBIOS,
		c.collectNICs,
		c.collectTPMs,
		c.collectStorageControllers,
	}

	// execute collector methods
	for _, f := range funcs {
		err := f(sys, device, softwareInventory)
		if err != nil && failOnError {
			return err
		}
	}

	return nil
}

// chassisSystemAttributes adds one device to the chassis for every system the service lists
func (c *Client) chassisSystemAttributes(chassis *common.Chassis, failOnError bool, softwareInventory []*schemas.SoftwareInventory) (err error) {
	sys, err := c.Systems()
	if err != nil {
		return err
	}

	type collectorFuncs []func(
		sys *schemas.ComputerSystem,
		device *common.Device,
		softwareInventory []*schemas.SoftwareInventory,
	) error

	// slice of collector methods
	funcs := collectorFuncs{
		c.collectCPUs,
		c.collectDIMMs,
		c.collectDrives,
		c.collectBIOS,
		c.collectNICs,
		c.collectTPMs,
		c.collectStorageControllers,
	}

	for _, s := range sys {
		newDevice := common.NewDevice()

		newDevice.Vendor = s.Manufacturer
		newDevice.Model = s.Model
		newDevice.Serial = s.SerialNumber

		// execute collector methods
		for _, f := range funcs {

			err := f(s, &newDevice, softwareInventory)
			if err != nil && failOnError {
				return err
			}
		}

		chassis.Devices = append(chassis.Devices, &newDevice)

	}

	return nil
}

// firmwareInventory looks up the redfish inventory for objects that
// match - 1. slug, 2. id
// and returns the installed or previous firmware for objects that matched
//
// slug - the component slug constant
// id - the component ID
// previous - when true returns previously installed firmware, else returns the current
func (c *Client) firmwareAttributes(slug, id string, firmwareObj *common.Firmware, softwareInventory []*schemas.SoftwareInventory) {
	if len(softwareInventory) == 0 {
		return
	}

	if id == "" {
		id = slug
	}

	for _, inv := range softwareInventory {
		// include previously installed firmware attributes
		if strings.HasPrefix(inv.ID, "Previous") {
			if strings.Contains(inv.ID, id) || strings.EqualFold(slug, inv.Name) {
				if firmwareObj == nil {
					firmwareObj = &common.Firmware{}
				}

				if firmwareObj.Installed == inv.Version {
					continue
				}

				firmwareObj.Previous = append(firmwareObj.Previous, &common.Firmware{
					Installed:  inv.Version,
					SoftwareID: inv.SoftwareID,
				})
			}
		}

		// update firmwareObj with installed firmware attributes
		if strings.HasPrefix(inv.ID, "Installed") {
			if strings.Contains(inv.ID, id) || strings.EqualFold(slug, inv.Name) {
				if firmwareObj == nil {
					firmwareObj = &common.Firmware{}
				}

				if firmwareObj.Installed == "" || firmwareObj.Installed != inv.Version {
					firmwareObj.Installed = inv.Version
				}

				firmwareObj.Metadata = map[string]string{"name": inv.Name}
				firmwareObj.SoftwareID = inv.SoftwareID
			}
		}
	}
}
