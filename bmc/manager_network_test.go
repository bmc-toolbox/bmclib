package bmc

import (
	"context"
	"net/netip"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

type mockManagerEthernetInterfacesGetter struct {
	interfaces []ManagerEthernetInterface
	err        error
}

func (m *mockManagerEthernetInterfacesGetter) GetManagerEthernetInterfaces(ctx context.Context) ([]ManagerEthernetInterface, error) {
	return m.interfaces, m.err
}

func (m *mockManagerEthernetInterfacesGetter) Name() string {
	return "mock"
}

type mockManagerNetworkProtocolGetter struct {
	protocol *ManagerNetworkProtocol
	err      error
}

func (m *mockManagerNetworkProtocolGetter) GetManagerNetworkProtocol(ctx context.Context) (*ManagerNetworkProtocol, error) {
	return m.protocol, m.err
}

func (m *mockManagerNetworkProtocolGetter) Name() string {
	return "mock"
}

func TestGetManagerEthernetInterfacesFromInterfaces(t *testing.T) {
	interfaces := []ManagerEthernetInterface{{ID: "NIC.1", MACAddress: "d0:8e:79:b3:70:1a", Enabled: true}}

	testCases := []struct {
		name               string
		generic            []interface{}
		errMsg             string
		expectedInterfaces []ManagerEthernetInterface
	}{
		{
			name:               "success",
			generic:            []interface{}{&mockManagerEthernetInterfacesGetter{interfaces: interfaces}},
			expectedInterfaces: interfaces,
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerEthernetInterfacesGetter implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerEthernetInterfacesGetter implementations found",
		},
		{
			name:    "error from getter",
			generic: []interface{}{&mockManagerEthernetInterfacesGetter{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			got, metadata, err := GetManagerEthernetInterfacesFromInterfaces(context.Background(), tt.generic)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}

			assert.Equal(t, tt.expectedInterfaces, got)
		})
	}
}

func TestGetManagerNetworkProtocolFromInterfaces(t *testing.T) {
	port := 443
	protocol := &ManagerNetworkProtocol{
		HostName: "bmc",
		Services: []ManagerNetworkService{{Name: ServiceHTTPS, Enabled: true, Port: &port}},
	}

	testCases := []struct {
		name             string
		generic          []interface{}
		errMsg           string
		expectedProtocol *ManagerNetworkProtocol
	}{
		{
			name:             "success",
			generic:          []interface{}{&mockManagerNetworkProtocolGetter{protocol: protocol}},
			expectedProtocol: protocol,
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerNetworkProtocolGetter implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerNetworkProtocolGetter implementations found",
		},
		{
			name:    "error from getter",
			generic: []interface{}{&mockManagerNetworkProtocolGetter{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			got, metadata, err := GetManagerNetworkProtocolFromInterfaces(context.Background(), tt.generic)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}

			assert.Equal(t, tt.expectedProtocol, got)
		})
	}
}

type mockManagerNetworkServiceSetter struct {
	err error
}

func (m *mockManagerNetworkServiceSetter) SetManagerNetworkService(ctx context.Context, _ ManagerNetworkServiceName, _ bool, _ *int) error {
	return m.err
}

func (m *mockManagerNetworkServiceSetter) Name() string {
	return "mock"
}

func TestSetManagerNetworkServiceFromInterfaces(t *testing.T) {
	port := 2222
	testCases := []struct {
		name    string
		generic []interface{}
		port    *int
		errMsg  string
	}{
		{
			name:    "success",
			generic: []interface{}{&mockManagerNetworkServiceSetter{}},
		},
		{
			name:    "success, with port",
			generic: []interface{}{&mockManagerNetworkServiceSetter{}},
			port:    &port,
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerNetworkServiceSetter implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerNetworkServiceSetter implementations found",
		},
		{
			name:    "error from setter",
			generic: []interface{}{&mockManagerNetworkServiceSetter{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			metadata, err := SetManagerNetworkServiceFromInterfaces(context.Background(), tt.generic, ServiceSSH, true, tt.port)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}
		})
	}
}

type mockManagerNTPServersSetter struct {
	err error
}

func (m *mockManagerNTPServersSetter) SetManagerNTPServers(ctx context.Context, _ []string) error {
	return m.err
}

func (m *mockManagerNTPServersSetter) Name() string {
	return "mock"
}

func TestSetManagerNTPServersFromInterfaces(t *testing.T) {
	testCases := []struct {
		name    string
		generic []interface{}
		servers []string
		errMsg  string
	}{
		{
			name:    "success, set",
			generic: []interface{}{&mockManagerNTPServersSetter{}},
			servers: []string{"10.0.0.1"},
		},
		{
			name:    "success, clear",
			generic: []interface{}{&mockManagerNTPServersSetter{}},
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerNTPServersSetter implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerNTPServersSetter implementations found",
		},
		{
			name:    "error from setter",
			generic: []interface{}{&mockManagerNTPServersSetter{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			metadata, err := SetManagerNTPServersFromInterfaces(context.Background(), tt.generic, tt.servers)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}
		})
	}
}

type mockManagerEthernetInterfaceUpdater struct {
	err   error
	calls int
}

func (m *mockManagerEthernetInterfaceUpdater) UpdateManagerEthernetInterface(ctx context.Context, _ string, _ ManagerEthernetInterfaceUpdate) error {
	m.calls++

	return m.err
}

func (m *mockManagerEthernetInterfaceUpdater) Name() string {
	return "mock"
}

func TestManagerEthernetInterfaceUpdateValidate(t *testing.T) {
	hostName, empty := "bmc-r12-u07", ""
	on, off := true, false
	vlanID := func(id int) *int { return &id }
	addrs := func(s ...string) *[]netip.Addr {
		out := make([]netip.Addr, 0, len(s))
		for _, a := range s {
			out = append(out, netip.MustParseAddr(a))
		}

		return &out
	}

	static := func(address, gateway string) *[]ManagerIPv4StaticAddress {
		entry := ManagerIPv4StaticAddress{Address: netip.MustParsePrefix(address)}
		if gateway != "" {
			entry.Gateway = netip.MustParseAddr(gateway)
		}

		return &[]ManagerIPv4StaticAddress{entry}
	}
	const badStatic = "IPv4 static address 0 is not a valid IPv4 address with a prefix length"
	const badGateway = "gateway of IPv4 static address 0 is not a valid IPv4 address"

	testCases := []struct {
		name   string
		update ManagerEthernetInterfaceUpdate
		errMsg string
	}{
		{name: "host name", update: ManagerEthernetInterfaceUpdate{HostName: &hostName}},
		{name: "name servers", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("10.0.0.2", "2001:db8::53")}},
		{name: "empty list clears", update: ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{}}},
		{name: "IPv4-mapped address", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("::ffff:10.0.0.2")}},
		{name: "both", update: ManagerEthernetInterfaceUpdate{HostName: &hostName, StaticNameServers: addrs("10.0.0.2")}},
		{name: "DHCPv4 on", update: ManagerEthernetInterfaceUpdate{DHCPv4Enabled: &on}},
		{name: "DHCPv4 off", update: ManagerEthernetInterfaceUpdate{DHCPv4Enabled: &off}},
		{name: "VLAN on", update: ManagerEthernetInterfaceUpdate{VLANEnabled: &on}},
		{name: "VLAN off", update: ManagerEthernetInterfaceUpdate{VLANEnabled: &off}},
		{name: "VLAN ID alone", update: ManagerEthernetInterfaceUpdate{VLANID: vlanID(285)}},
		{name: "lowest VLAN ID", update: ManagerEthernetInterfaceUpdate{VLANEnabled: &on, VLANID: vlanID(1)}},
		{name: "highest VLAN ID", update: ManagerEthernetInterfaceUpdate{VLANEnabled: &on, VLANID: vlanID(4094)}},
		{name: "static address with a gateway", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/24", "10.0.0.1")}},
		{name: "static address without a gateway", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/24", "")}},
		{name: "static address, IPv4-mapped gateway", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/24", "::ffff:10.0.0.1")}},
		{name: "static address, /32", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/32", "")}},
		{name: "empty static address list clears", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]ManagerIPv4StaticAddress{}}},
		{name: "nothing set", update: ManagerEthernetInterfaceUpdate{}, errMsg: "the update sets no property"},
		{name: "empty host name", update: ManagerEthernetInterfaceUpdate{HostName: &empty}, errMsg: "host name is empty"},
		{name: "zero address", update: ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{netip.MustParseAddr("10.0.0.2"), {}}}, errMsg: "name server 1 is not a valid address"},
		{name: "zoned address", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("fe80::1%eth0")}, errMsg: "name server 0 is not a valid address"},
		{name: "unspecified IPv4", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("0.0.0.0")}, errMsg: "name server 0 is not a valid address"},
		{name: "unspecified IPv6", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("::")}, errMsg: "name server 0 is not a valid address"},
		{name: "unspecified IPv4-mapped IPv6", update: ManagerEthernetInterfaceUpdate{StaticNameServers: addrs("::ffff:0.0.0.0")}, errMsg: "name server 0 is not a valid address"},
		{name: "valid host name, bad address", update: ManagerEthernetInterfaceUpdate{HostName: &hostName, StaticNameServers: addrs("::")}, errMsg: "name server 0 is not a valid address"},
		{name: "VLAN ID zero", update: ManagerEthernetInterfaceUpdate{VLANID: vlanID(0)}, errMsg: "VLAN ID 0 is out of range"},
		{name: "VLAN ID 4095", update: ManagerEthernetInterfaceUpdate{VLANEnabled: &on, VLANID: vlanID(4095)}, errMsg: "VLAN ID 4095 is out of range"},
		{name: "zero static address", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]ManagerIPv4StaticAddress{{}}}, errMsg: badStatic},
		{name: "second static address is bad", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]ManagerIPv4StaticAddress{{Address: netip.MustParsePrefix("10.0.0.5/24")}, {}}}, errMsg: "IPv4 static address 1 is not"},
		{name: "IPv6 static address", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("2001:db8::5/64", "")}, errMsg: badStatic},
		{name: "IPv4-mapped IPv6 static address", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]ManagerIPv4StaticAddress{{Address: netip.PrefixFrom(netip.MustParseAddr("::ffff:10.0.0.5"), 120)}}}, errMsg: badStatic},
		{name: "unspecified static address", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("0.0.0.0/24", "")}, errMsg: badStatic},
		{name: "static address, prefix length 0", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/0", "")}, errMsg: badStatic},
		{name: "IPv6 gateway", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/24", "2001:db8::1")}, errMsg: badGateway},
		{name: "unspecified gateway", update: ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: static("10.0.0.5/24", "0.0.0.0")}, errMsg: badGateway},
		{name: "valid host name, bad static address", update: ManagerEthernetInterfaceUpdate{HostName: &hostName, IPv4StaticAddresses: static("10.0.0.5/0", "")}, errMsg: badStatic},
		{name: "negative VLAN ID", update: ManagerEthernetInterfaceUpdate{VLANID: vlanID(-1)}, errMsg: "VLAN ID -1 is out of range"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.update.Validate()
			if tt.errMsg == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}
		})
	}
}

func TestUpdateManagerEthernetInterfaceFromInterfaces(t *testing.T) {
	hostName := "bmc-r12-u07"
	update := ManagerEthernetInterfaceUpdate{HostName: &hostName}

	testCases := []struct {
		name    string
		generic []interface{}
		errMsg  string
	}{
		{
			name:    "success",
			generic: []interface{}{&mockManagerEthernetInterfaceUpdater{}},
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerEthernetInterfaceUpdater implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerEthernetInterfaceUpdater implementations found",
		},
		{
			name:    "error from updater",
			generic: []interface{}{&mockManagerEthernetInterfaceUpdater{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			metadata, err := UpdateManagerEthernetInterfaceFromInterfaces(context.Background(), tt.generic, "NIC.1", update)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}
		})
	}
}

// Invalid input is refused once, before any provider is tried.
func TestUpdateManagerEthernetInterfaceFromInterfacesInvalidInput(t *testing.T) {
	hostName, empty := "bmc-r12-u07", ""

	testCases := []struct {
		name   string
		id     string
		update ManagerEthernetInterfaceUpdate
		errIs  error
		errMsg string
	}{
		{name: "empty interface ID", id: "", update: ManagerEthernetInterfaceUpdate{HostName: &hostName}, errIs: bmclibErrs.ErrManagerEthernetInterfaceNotFound},
		{name: "nothing set", id: "NIC.1", update: ManagerEthernetInterfaceUpdate{}, errMsg: "interface NIC.1: the update sets no property"},
		{name: "empty host name", id: "NIC.1", update: ManagerEthernetInterfaceUpdate{HostName: &empty}, errMsg: "interface NIC.1: host name is empty"},
		{name: "zoned address", id: "NIC.1", update: ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{netip.MustParseAddr("fe80::1%eth0")}}, errMsg: "name server 0 is not a valid address"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			first, second := &mockManagerEthernetInterfaceUpdater{}, &mockManagerEthernetInterfaceUpdater{}

			metadata, err := UpdateManagerEthernetInterfaceFromInterfaces(context.Background(), []interface{}{first, second}, tt.id, tt.update)
			require.Error(t, err)
			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}
			if tt.errMsg != "" {
				assert.ErrorContains(t, err, tt.errMsg)
			}
			assert.Zero(t, first.calls+second.calls, "no provider must be tried with invalid input")
			assert.Empty(t, metadata.ProvidersAttempted)
		})
	}
}
