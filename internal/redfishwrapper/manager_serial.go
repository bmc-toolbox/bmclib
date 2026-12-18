package redfishwrapper

import (
	"context"
	"fmt"

	"github.com/stmcginnis/gofish/schemas"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// GetManagerSerialInterfaces returns the serial interfaces of the first manager whose
// SerialInterfaces collection has members. A manager without the link, or with an empty
// collection, is skipped; an error raised while collecting, including a collection or member the
// BMC advertises but does not serve, is returned to the caller.
func (c *Client) GetManagerSerialInterfaces(ctx context.Context) ([]bmc.ManagerSerialInterface, error) {
	managers, err := c.Managers(ctx)
	if err != nil {
		return nil, err
	}

	for _, m := range managers {
		if m == nil {
			continue
		}

		members, err := m.SerialInterfaces()
		if err != nil {
			return nil, fmt.Errorf("manager %s SerialInterfaces: %w", m.ID, err)
		}

		interfaces := make([]bmc.ManagerSerialInterface, 0, len(members))
		for _, member := range members {
			if member == nil {
				continue
			}
			interfaces = append(interfaces, toManagerSerialInterface(member))
		}
		if len(interfaces) == 0 {
			continue
		}

		return interfaces, nil
	}

	return nil, bmclibErrs.ErrManagerSerialInterfacesNotFound
}

// toManagerSerialInterface maps a Redfish SerialInterface to the bmclib representation. The
// settings are passed on as the BMC reports them.
func toManagerSerialInterface(serial *schemas.SerialInterface) bmc.ManagerSerialInterface {
	return bmc.ManagerSerialInterface{
		ID:            serial.ID,
		Name:          serial.Name,
		Enabled:       serial.InterfaceEnabled,
		BitRate:       bmc.ManagerSerialBitRate(serial.BitRate),
		DataBits:      bmc.ManagerSerialDataBits(serial.DataBits),
		Parity:        bmc.ManagerSerialParity(serial.Parity),
		StopBits:      bmc.ManagerSerialStopBits(serial.StopBits),
		FlowControl:   bmc.ManagerSerialFlowControl(serial.FlowControl),
		ConnectorType: string(serial.ConnectorType),
		SignalType:    string(serial.SignalType),
	}
}

// UpdateManagerSerialInterface writes the properties set in the update to the serial interface
// with the given ID of the BMC that manages the selected system, in one request. Only the
// properties whose value differs from what the BMC reports are sent, and an update that changes
// nothing sends no request. A property the interface does not report is not written: the update is
// refused with ErrManagerSerialInterfacePropertyNotFound and nothing is sent.
//
// The interface is looked up on the manager of type BMC only (see bmcManager): unlike a read, a
// write is refused rather than sent to a manager picked by its position in the collection.
func (c *Client) UpdateManagerSerialInterface(ctx context.Context, id string, update bmc.ManagerSerialInterfaceUpdate) error {
	// Checked before any request; bmc.UpdateManagerSerialInterfaceFromInterfaces does the same for
	// a client, this covers a provider called directly.
	if id == "" {
		return fmt.Errorf("%w: ID is empty", bmclibErrs.ErrManagerSerialInterfaceNotFound)
	}
	if err := update.Validate(); err != nil {
		return fmt.Errorf("interface %s: %w", id, err)
	}

	serial, err := c.bmcSerialInterface(ctx, id)
	if err != nil {
		return err
	}

	// gofish decodes an absent property into a zero value: without the check, turning off an
	// interface that does not report InterfaceEnabled would send nothing and report success, and a
	// setting the interface does not report would be written blindly.
	present, err := resourceProperties(serial.RawData)
	if err != nil {
		return fmt.Errorf("interface %s: %w", serial.ID, err)
	}
	require := func(property string) error {
		if !present[property] {
			return fmt.Errorf("%w: interface %s, %s", bmclibErrs.ErrManagerSerialInterfacePropertyNotFound, serial.ID, property)
		}

		return nil
	}

	if update.Enabled != nil {
		if err := require("InterfaceEnabled"); err != nil {
			return err
		}
		serial.InterfaceEnabled = *update.Enabled
	}

	if update.BitRate != nil {
		if err := require("BitRate"); err != nil {
			return err
		}
		serial.BitRate = schemas.BitRate(*update.BitRate)
	}

	if update.DataBits != nil {
		if err := require("DataBits"); err != nil {
			return err
		}
		serial.DataBits = schemas.DataBits(*update.DataBits)
	}

	if update.Parity != nil {
		if err := require("Parity"); err != nil {
			return err
		}
		serial.Parity = schemas.Parity(*update.Parity)
	}

	if update.StopBits != nil {
		if err := require("StopBits"); err != nil {
			return err
		}
		serial.StopBits = schemas.StopBits(*update.StopBits)
	}

	if update.FlowControl != nil {
		if err := require("FlowControl"); err != nil {
			return err
		}
		serial.FlowControl = schemas.SerialInferfaceFlowControl(*update.FlowControl)
	}

	// gofish PATCHes only the properties changed since the resource was read and sends the
	// resource ETag in If-Match unless ETag matching is disabled for the client; it returns an
	// error for any non-2xx response, carrying the BMC's error body.
	serial.DisableEtagMatch(c.disableEtagMatch)

	if err := serial.Update(); err != nil {
		return fmt.Errorf("%w: interface %s: %w", bmclibErrs.ErrManagerSerialInterfaceSet, serial.ID, err)
	}

	return nil
}

// bmcSerialInterface returns the SerialInterface resource with the given ID of the BMC that
// manages the selected system.
func (c *Client) bmcSerialInterface(ctx context.Context, id string) (*schemas.SerialInterface, error) {
	manager, err := c.bmcManager(ctx)
	if err != nil {
		return nil, err
	}
	if manager == nil {
		return nil, fmt.Errorf("%w: no manager of type BMC manages the selected system", bmclibErrs.ErrManagerSerialInterfacesNotFound)
	}

	members, err := manager.SerialInterfaces()
	if err != nil {
		return nil, fmt.Errorf("manager %s SerialInterfaces: %w", manager.ID, err)
	}

	found := false
	for _, serial := range members {
		if serial == nil {
			continue
		}
		if serial.ID == id {
			return serial, nil
		}
		found = true
	}
	if !found {
		return nil, fmt.Errorf("%w: manager %s", bmclibErrs.ErrManagerSerialInterfacesNotFound, manager.ID)
	}

	return nil, fmt.Errorf("%w: manager %s, ID %q", bmclibErrs.ErrManagerSerialInterfaceNotFound, manager.ID, id)
}
