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
