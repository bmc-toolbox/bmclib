package lenovo

import (
	"context"
	"errors"
	"testing"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// Requirement: Read serial interface — the XCC serial interface is readable.
func TestGetManagerSerialInterfaces(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	interfaces, err := c.GetManagerSerialInterfaces(context.Background())
	if err != nil {
		t.Fatalf("GetManagerSerialInterfaces: %v", err)
	}
	if len(interfaces) != 1 {
		t.Fatalf("got %d serial interfaces, want 1", len(interfaces))
	}

	want := bmc.ManagerSerialInterface{
		ID:          "1",
		Name:        "Serial Interface 1",
		Enabled:     true,
		BitRate:     bmc.ManagerSerialBitRate115200,
		DataBits:    bmc.ManagerSerialDataBits8,
		Parity:      bmc.ManagerSerialParityNone,
		StopBits:    bmc.ManagerSerialStopBits1,
		FlowControl: bmc.ManagerSerialFlowControlNone,
	}
	if interfaces[0] != want {
		t.Errorf("serial interface = %+v, want %+v", interfaces[0], want)
	}
}

// Requirement: Configure serial interface — the bit rate is written in one PATCH.
func TestUpdateManagerSerialInterface(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	bitRate := bmc.ManagerSerialBitRate57600
	if err := c.UpdateManagerSerialInterface(context.Background(), "1", bmc.ManagerSerialInterfaceUpdate{BitRate: &bitRate}); err != nil {
		t.Fatalf("UpdateManagerSerialInterface: %v", err)
	}

	patched, body := ts.serialInterfacePatch()
	if !patched {
		t.Fatal("expected the SerialInterface resource to be PATCHed")
	}
	if want := `{"BitRate":"57600"}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Configure serial interface — a value the XCC rejects is an error.
func TestUpdateManagerSerialInterfaceRejected(t *testing.T) {
	ts := newTestServer(t, testServerOpts{rejectSerialPatch: true})
	c := ts.openedClient(t)

	bitRate := bmc.ManagerSerialBitRate230400
	err := c.UpdateManagerSerialInterface(context.Background(), "1", bmc.ManagerSerialInterfaceUpdate{BitRate: &bitRate})
	if !errors.Is(err, bmclibErrs.ErrManagerSerialInterfaceSet) {
		t.Fatalf("err = %v, want ErrManagerSerialInterfaceSet", err)
	}
}

// Requirement: Configure serial interface — an interface the XCC does not have is not written.
func TestUpdateManagerSerialInterfaceNotFound(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	bitRate := bmc.ManagerSerialBitRate57600
	err := c.UpdateManagerSerialInterface(context.Background(), "2", bmc.ManagerSerialInterfaceUpdate{BitRate: &bitRate})
	if !errors.Is(err, bmclibErrs.ErrManagerSerialInterfaceNotFound) {
		t.Fatalf("err = %v, want ErrManagerSerialInterfaceNotFound", err)
	}

	if patched, _ := ts.serialInterfacePatch(); patched {
		t.Fatal("an interface the XCC does not have must not be PATCHed")
	}
}
