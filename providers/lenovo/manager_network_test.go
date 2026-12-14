package lenovo

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// Requirement: Read ethernet interfaces — the XCC manager NIC is readable.
func TestGetManagerEthernetInterfaces(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	interfaces, err := c.GetManagerEthernetInterfaces(context.Background())
	if err != nil {
		t.Fatalf("GetManagerEthernetInterfaces: %v", err)
	}
	if len(interfaces) != 1 {
		t.Fatalf("got %d interfaces, want 1", len(interfaces))
	}
	eth := interfaces[0]
	if eth.ID != "eth0" || eth.MACAddress != "7C:D3:0A:11:22:33" || eth.HostName != "XCC-SR650" || !eth.Enabled {
		t.Errorf("unexpected interface: %+v", eth)
	}
	if len(eth.IPv4Addresses) != 1 || eth.IPv4Addresses[0].Address != "10.0.0.50" || eth.IPv4Addresses[0].Origin != "Static" {
		t.Errorf("unexpected IPv4 addresses: %+v", eth.IPv4Addresses)
	}
	if len(eth.IPv6Addresses) != 1 || eth.IPv6Addresses[0].Address != "fe80::7ed3:aff:fe11:2233" || eth.IPv6Addresses[0].PrefixLength != 64 {
		t.Errorf("unexpected IPv6 addresses: %+v", eth.IPv6Addresses)
	}
}

// Requirement: Manager network protocols — only the services the XCC exposes are listed.
func TestGetManagerNetworkProtocol(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	protocol, err := c.GetManagerNetworkProtocol(context.Background())
	if err != nil {
		t.Fatalf("GetManagerNetworkProtocol: %v", err)
	}

	want := []bmc.ManagerNetworkServiceName{
		bmc.ServiceHTTP, bmc.ServiceHTTPS, bmc.ServiceSSH, bmc.ServiceIPMI, bmc.ServiceSNMP,
		bmc.ServiceNTP, bmc.ServiceKVMIP, bmc.ServiceVirtualMedia, bmc.ServiceSSDP,
	}
	if len(protocol.Services) != len(want) {
		t.Fatalf("got %d services %+v, want %d", len(protocol.Services), protocol.Services, len(want))
	}
	for i, name := range want {
		if protocol.Services[i].Name != name {
			t.Errorf("service %d = %q, want %q", i, protocol.Services[i].Name, name)
		}
		if name == bmc.ServiceTelnet {
			t.Errorf("Telnet must not be reported: the XCC mock does not expose it")
		}
	}
	for _, s := range protocol.Services {
		if s.Name == bmc.ServiceHTTPS && (!s.Enabled || s.Port == nil || *s.Port != 443) {
			t.Errorf("unexpected HTTPS service: %+v", s)
		}
	}
}

// Requirement: Manager network protocols — a service is switched with a PATCH of that service only.
func TestSetManagerNetworkService(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	if err := c.SetManagerNetworkService(context.Background(), bmc.ServiceSSDP, false, nil); err != nil {
		t.Fatalf("SetManagerNetworkService: %v", err)
	}

	patched, body := ts.networkProtocolPatch()
	if !patched {
		t.Fatal("expected the NetworkProtocol resource to be PATCHed")
	}
	if want := `{"SSDP":{"ProtocolEnabled":false}}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Manager network protocols — a service the XCC does not expose is not written.
func TestSetManagerNetworkServiceNotExposed(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	err := c.SetManagerNetworkService(context.Background(), bmc.ServiceTelnet, true, nil)
	if !errors.Is(err, bmclibErrs.ErrManagerNetworkServiceNotFound) {
		t.Fatalf("err = %v, want ErrManagerNetworkServiceNotFound", err)
	}
	if patched, _ := ts.networkProtocolPatch(); patched {
		t.Fatal("a service the XCC does not expose must not be PATCHed")
	}
}

// Requirement: Manager network protocols — the NTP server list is replaced as a whole.
func TestSetManagerNTPServers(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	if err := c.SetManagerNTPServers(context.Background(), []string{"10.0.0.1", "10.0.0.2"}); err != nil {
		t.Fatalf("SetManagerNTPServers: %v", err)
	}

	patched, body := ts.networkProtocolPatch()
	if !patched {
		t.Fatal("expected the NetworkProtocol resource to be PATCHed")
	}
	if want := `{"NTP":{"NTPServers":["10.0.0.1","10.0.0.2"]}}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Configure BMC ethernet — host name and static name servers are written in one PATCH.
func TestUpdateManagerEthernetInterface(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	hostName := "xcc-r12-u07"
	servers := []netip.Addr{netip.MustParseAddr("10.0.0.2")}
	update := bmc.ManagerEthernetInterfaceUpdate{HostName: &hostName, StaticNameServers: &servers}
	if err := c.UpdateManagerEthernetInterface(context.Background(), "eth0", update); err != nil {
		t.Fatalf("UpdateManagerEthernetInterface: %v", err)
	}

	patched, body := ts.ethernetInterfacePatch()
	if !patched {
		t.Fatal("expected the EthernetInterface resource to be PATCHed")
	}
	if want := `{"HostName":"xcc-r12-u07","StaticNameServers":["10.0.0.2"]}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Configure BMC ethernet — DHCPv4 and the VLAN tag are written in one PATCH.
func TestUpdateManagerEthernetInterfaceDHCPv4AndVLAN(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	enabled, vlanID := true, 285
	update := bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: &enabled, VLANEnabled: &enabled, VLANID: &vlanID}
	if err := c.UpdateManagerEthernetInterface(context.Background(), "eth0", update); err != nil {
		t.Fatalf("UpdateManagerEthernetInterface: %v", err)
	}

	patched, body := ts.ethernetInterfacePatch()
	if !patched {
		t.Fatal("expected the EthernetInterface resource to be PATCHed")
	}
	if want := `{"DHCPv4":{"DHCPEnabled":true},"VLAN":{"VLANEnable":true,"VLANId":285}}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Configure BMC ethernet — a static IPv4 address is written with Address, SubnetMask
// and Gateway only.
func TestUpdateManagerEthernetInterfaceStaticIPv4(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	addresses := []bmc.ManagerIPv4StaticAddress{
		{Address: netip.MustParsePrefix("10.0.0.51/24"), Gateway: netip.MustParseAddr("10.0.0.1")},
	}
	update := bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &addresses}
	if err := c.UpdateManagerEthernetInterface(context.Background(), "eth0", update); err != nil {
		t.Fatalf("UpdateManagerEthernetInterface: %v", err)
	}

	patched, body := ts.ethernetInterfacePatch()
	if !patched {
		t.Fatal("expected the EthernetInterface resource to be PATCHed")
	}
	if want := `{"IPv4StaticAddresses":[{"Address":"10.0.0.51","Gateway":"10.0.0.1","SubnetMask":"255.255.255.0"}]}`; body != want {
		t.Errorf("PATCH body = %s, want %s", body, want)
	}
}

// Requirement: Configure BMC ethernet — the XCC fixture does not report StaticNameServers, so
// clearing the list writes nothing.
func TestUpdateManagerEthernetInterfaceClearEmptyNameServers(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	update := bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{}}
	if err := c.UpdateManagerEthernetInterface(context.Background(), "eth0", update); err != nil {
		t.Fatalf("UpdateManagerEthernetInterface: %v", err)
	}

	if patched, body := ts.ethernetInterfacePatch(); patched {
		t.Fatalf("clearing an empty list must not be PATCHed, got %s", body)
	}
}

// Requirement: Configure BMC ethernet — an interface the XCC does not have is not written.
func TestUpdateManagerEthernetInterfaceNotFound(t *testing.T) {
	ts := newTestServer(t, testServerOpts{})
	c := ts.openedClient(t)

	hostName := "xcc-r12-u07"
	err := c.UpdateManagerEthernetInterface(context.Background(), "eth7", bmc.ManagerEthernetInterfaceUpdate{HostName: &hostName})
	if !errors.Is(err, bmclibErrs.ErrManagerEthernetInterfaceNotFound) {
		t.Fatalf("err = %v, want ErrManagerEthernetInterfaceNotFound", err)
	}

	if patched, _ := ts.ethernetInterfacePatch(); patched {
		t.Fatal("an interface the XCC does not have must not be PATCHed")
	}
}
