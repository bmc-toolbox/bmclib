package lenovo

import (
	"context"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
)

// compile-time assertions that the provider implements the interfaces.
var (
	_ bmc.ManagerSerialInterfacesGetter = (*Conn)(nil)
	_ bmc.ManagerSerialInterfaceUpdater = (*Conn)(nil)
)

// GetManagerSerialInterfaces returns the XCC serial interfaces.
//
// Implements bmc.ManagerSerialInterfacesGetter.
func (c *Conn) GetManagerSerialInterfaces(ctx context.Context) (interfaces []bmc.ManagerSerialInterface, err error) {
	return c.redfishwrapper.GetManagerSerialInterfaces(ctx)
}

// UpdateManagerSerialInterface applies the update to the XCC serial interface with the given ID;
// the settings set in it are written in one request.
//
// Implements bmc.ManagerSerialInterfaceUpdater.
func (c *Conn) UpdateManagerSerialInterface(ctx context.Context, id string, update bmc.ManagerSerialInterfaceUpdate) (err error) {
	return c.redfishwrapper.UpdateManagerSerialInterface(ctx, id, update)
}
