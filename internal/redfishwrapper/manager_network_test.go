package redfishwrapper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"

	"github.com/stmcginnis/gofish/schemas"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

const (
	dellManagerPath            = "/redfish/v1/Managers/iDRAC.Embedded.1"
	dellEthernetInterfacesPath = dellManagerPath + "/EthernetInterfaces"
	dellEthernetInterfacePath  = dellEthernetInterfacesPath + "/NIC.1"
)

// newDellManagerNetworkClient serves the Dell service root and manager collection with the given
// manager handler; the EthernetInterfaces and NetworkProtocol handlers are left to the test.
func newDellManagerNetworkClient(t *testing.T, mux *http.ServeMux, manager http.HandlerFunc) *Client {
	t.Helper()

	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc(dellManagerPath, manager)

	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	ctx := context.Background()
	require.NoError(t, client.Open(ctx))
	t.Cleanup(func() { _ = client.Close(ctx) })

	return client
}

func TestGetManagerEthernetInterfaces(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
	mux.HandleFunc(dellEthernetInterfacePath, endpointFunc(t, "dell/ethernetinterface_nic_1.json"))
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	interfaces, err := client.GetManagerEthernetInterfaces(context.Background())
	require.NoError(t, err)
	require.Len(t, interfaces, 1)

	speed, mtu := 1000, 1500
	assert.Equal(t, bmc.ManagerEthernetInterface{
		ID:                  "NIC.1",
		Name:                "Manager Ethernet Interface",
		MACAddress:          "D0:8E:79:B3:70:1A",
		PermanentMACAddress: "D0:8E:79:B3:70:1A",
		HostName:            "idrac-7XK9Q33",
		FQDN:                "idrac-7XK9Q33.example.com",
		Enabled:             true,
		LinkStatus:          "LinkUp",
		SpeedMbps:           &speed,
		MTUSize:             &mtu,
		IPv4Addresses: []bmc.ManagerIPv4Address{
			{Address: "10.0.0.5", SubnetMask: "255.255.255.0", Gateway: "10.0.0.1", Origin: "Static"},
		},
		IPv6Addresses: []bmc.ManagerIPv6Address{
			{Address: "fe80::d28e:79ff:feb3:701a", PrefixLength: 64, Origin: "LinkLocal"},
		},
		IPv4StaticAddresses: []bmc.ManagerIPv4Address{
			{Address: "10.0.0.5", SubnetMask: "255.255.255.0", Gateway: "10.0.0.1"},
		},
		DHCPv4Enabled:     false,
		VLANEnabled:       false,
		VLANID:            1,
		NameServers:       []string{"10.0.0.2", "10.0.0.3"},
		StaticNameServers: []string{"10.0.0.2", "10.0.0.3"},
		Health:            "OK",
		State:             "Enabled",
	}, interfaces[0])
}

func TestGetManagerEthernetInterfacesMinimal(t *testing.T) {
	// An interface reporting only the mandatory properties maps to zero values and nil pointers.
	mux := http.NewServeMux()
	mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
	mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"@odata.id": "` + dellEthernetInterfacePath + `", "Id": "NIC.1", "MACAddress": "D0:8E:79:B3:70:1A"}`))
	})
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	interfaces, err := client.GetManagerEthernetInterfaces(context.Background())
	require.NoError(t, err)
	require.Len(t, interfaces, 1)
	assert.Equal(t, bmc.ManagerEthernetInterface{ID: "NIC.1", MACAddress: "D0:8E:79:B3:70:1A"}, interfaces[0])
}

func TestGetManagerEthernetInterfacesNotFound(t *testing.T) {
	// A manager without an EthernetInterfaces link.
	client := newDellManagerNetworkClient(t, http.NewServeMux(), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"@odata.id": "` + dellManagerPath + `", "Id": "iDRAC.Embedded.1", "Name": "Manager"}`))
	})

	_, err := client.GetManagerEthernetInterfaces(context.Background())
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfacesNotFound)

	_, err = client.GetManagerNetworkProtocol(context.Background())
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolNotFound)
}

// ethernetManagersMockup builds a mockup with one system and the given managers, in order. Each
// manager links an EthernetInterfaces collection with the given member IDs; every member reports
// the host name "old-name" and no StaticNameServers.
func ethernetManagersMockup(t *testing.T, managers []mockupManager, members map[string][]string) string {
	t.Helper()

	resources := map[string]string{
		"redfish/v1": mustJSON(t, map[string]any{
			"@odata.id":      "/redfish/v1",
			"RedfishVersion": "1.17.0",
			"Systems":        map[string]string{"@odata.id": "/redfish/v1/Systems"},
			"Managers":       map[string]string{"@odata.id": "/redfish/v1/Managers"},
		}),
		"redfish/v1/Systems": mustJSON(t, map[string]any{
			"@odata.id": "/redfish/v1/Systems",
			"Members":   links("Systems", []string{"1"}),
		}),
		"redfish/v1/Systems/1": mustJSON(t, map[string]any{
			"@odata.id": "/redfish/v1/Systems/1",
			"Id":        "1",
			"Name":      "1",
		}),
	}

	managerIDs := make([]string, 0, len(managers))
	for _, m := range managers {
		managerIDs = append(managerIDs, m.id)

		base := "redfish/v1/Managers/" + m.id
		manager := map[string]any{
			"@odata.id":          "/" + base,
			"Id":                 m.id,
			"Name":               m.id,
			"Links":              map[string]any{"ManagerForServers": links("Systems", m.forServers)},
			"EthernetInterfaces": map[string]string{"@odata.id": "/" + base + "/EthernetInterfaces"},
		}
		if m.managerType != "" {
			manager["ManagerType"] = m.managerType
		}
		resources[base] = mustJSON(t, manager)

		memberLinks := make([]map[string]string, 0, len(members[m.id]))
		for _, id := range members[m.id] {
			memberPath := base + "/EthernetInterfaces/" + id
			memberLinks = append(memberLinks, map[string]string{"@odata.id": "/" + memberPath})
			resources[memberPath] = mustJSON(t, map[string]any{
				"@odata.id": "/" + memberPath,
				"Id":        id,
				"HostName":  "old-name",
			})
		}
		resources[base+"/EthernetInterfaces"] = mustJSON(t, map[string]any{
			"@odata.id": "/" + base + "/EthernetInterfaces",
			"Members":   memberLinks,
		})
	}

	resources["redfish/v1/Managers"] = mustJSON(t, map[string]any{
		"@odata.id": "/redfish/v1/Managers",
		"Members":   links("Managers", managerIDs),
	})

	return writeMockup(t, resources)
}

func TestGetManagerEthernetInterfacesEmptyCollectionSkipped(t *testing.T) {
	t.Run("the next manager with members is read", func(t *testing.T) {
		root := ethernetManagersMockup(t,
			[]mockupManager{{id: "CMC", managerType: "EnclosureManager"}, {id: "BMC", managerType: "BMC", forServers: []string{"1"}}},
			map[string][]string{"BMC": {"eth0"}},
		)
		client, _ := newMockupClient(t, root)

		interfaces, err := client.GetManagerEthernetInterfaces(context.Background())
		require.NoError(t, err)
		require.Len(t, interfaces, 1)
		assert.Equal(t, "eth0", interfaces[0].ID)
	})

	t.Run("no manager has members", func(t *testing.T) {
		root := ethernetManagersMockup(t, []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}}, nil)
		client, _ := newMockupClient(t, root)

		_, err := client.GetManagerEthernetInterfaces(context.Background())
		assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfacesNotFound)
	})
}

func TestGetManagerNetworkLinkNotFound(t *testing.T) {
	// A manager that advertises NetworkProtocol but answers 404 is skipped; a 404 on the
	// EthernetInterfaces collection is a collection failure and is returned.
	mux := http.NewServeMux()
	mux.HandleFunc(dellEthernetInterfacesPath, notFound)
	mux.HandleFunc(dellNetworkProtocolPath, notFound)
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	_, err := client.GetManagerNetworkProtocol(context.Background())
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolNotFound)

	_, err = client.GetManagerEthernetInterfaces(context.Background())
	require.Error(t, err)
	assert.ErrorContains(t, err, "manager iDRAC.Embedded.1 EthernetInterfaces")
}

// A failure other than 404 while collecting is returned, not skipped.
func TestGetManagerNetworkErrorSurfaced(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellEthernetInterfacesPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc(dellNetworkProtocolPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	_, err := client.GetManagerEthernetInterfaces(context.Background())
	require.Error(t, err)
	assert.ErrorContains(t, err, "manager iDRAC.Embedded.1 EthernetInterfaces")

	_, err = client.GetManagerNetworkProtocol(context.Background())
	require.Error(t, err)
	assert.ErrorContains(t, err, "manager iDRAC.Embedded.1 NetworkProtocol")
}

func TestGetManagerNetworkProtocol(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, endpointFunc(t, "dell/networkprotocol.json"))
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	protocol, err := client.GetManagerNetworkProtocol(context.Background())
	require.NoError(t, err)

	https, ssh, ipmi, ntp := 443, 22, 623, 123
	assert.Equal(t, &bmc.ManagerNetworkProtocol{
		HostName: "idrac-7XK9Q33",
		Services: []bmc.ManagerNetworkService{
			{Name: bmc.ServiceHTTPS, Enabled: true, Port: &https},
			{Name: bmc.ServiceSSH, Enabled: true, Port: &ssh},
			{Name: bmc.ServiceIPMI, Enabled: true, Port: &ipmi},
			{Name: bmc.ServiceNTP, Enabled: false, Port: &ntp},
		},
	}, protocol, "services absent from the resource (HTTP, SNMP, Telnet, ...) must be omitted")
}

func TestGetManagerNetworkProtocolServiceWithoutPort(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"@odata.id": "` + dellNetworkProtocolPath + `",
			"Id": "NetworkProtocol",
			"HostName": "bmc",
			"FQDN": "bmc.example.com",
			"Telnet": {"ProtocolEnabled": false},
			"NTP": {"ProtocolEnabled": true, "NTPServers": ["10.0.0.9"]},
			"SNMP": null
		}`))
	})
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	protocol, err := client.GetManagerNetworkProtocol(context.Background())
	require.NoError(t, err)
	assert.Equal(t, &bmc.ManagerNetworkProtocol{
		HostName:   "bmc",
		FQDN:       "bmc.example.com",
		NTPServers: []string{"10.0.0.9"},
		Services: []bmc.ManagerNetworkService{
			{Name: bmc.ServiceTelnet, Enabled: false},
			{Name: bmc.ServiceNTP, Enabled: true},
		},
	}, protocol, "a present service without Port has a nil Port; a null service is absent")
}

// networkProtocolPatch is a PATCH request received by the NetworkProtocol handler.
type networkProtocolPatch struct {
	body    string
	ifMatch string
}

// dellNetworkProtocolHandler serves the Dell NetworkProtocol fixture and records PATCH requests.
func dellNetworkProtocolHandler(t *testing.T, patches *[]networkProtocolPatch) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write(mustReadFile(t, "dell/networkprotocol.json"))
		case http.MethodPatch:
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			*patches = append(*patches, networkProtocolPatch{body: string(body), ifMatch: r.Header.Get("If-Match")})
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}
}

func TestSetManagerNetworkService(t *testing.T) {
	port := 2222
	testCases := []struct {
		name    string
		service bmc.ManagerNetworkServiceName
		enabled bool
		port    *int
		want    string
	}{
		{name: "disable", service: bmc.ServiceIPMI, want: `{"IPMI":{"ProtocolEnabled":false}}`},
		{name: "enable a disabled service", service: bmc.ServiceNTP, enabled: true, want: `{"NTP":{"ProtocolEnabled":true}}`},
		{name: "change the port", service: bmc.ServiceSSH, enabled: true, port: &port, want: `{"SSH":{"Port":2222,"ProtocolEnabled":true}}`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []networkProtocolPatch

			mux := http.NewServeMux()
			mux.HandleFunc(dellNetworkProtocolPath, dellNetworkProtocolHandler(t, &patches))
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			require.NoError(t, client.SetManagerNetworkService(context.Background(), tt.service, tt.enabled, tt.port))

			require.Len(t, patches, 1, "expected one PATCH of the NetworkProtocol resource")
			assert.JSONEq(t, tt.want, patches[0].body, "only the named service must be sent")
			assert.Empty(t, patches[0].ifMatch, "the fixture carries no ETag")
		})
	}
}

func TestSetManagerNetworkServiceRefused(t *testing.T) {
	zero, tooHigh := 0, 65536
	testCases := []struct {
		name    string
		service bmc.ManagerNetworkServiceName
		port    *int
		errIs   error
		errMsg  string
	}{
		{name: "service absent from the resource", service: bmc.ServiceSNMP, errIs: bmclibErrs.ErrManagerNetworkServiceNotFound},
		{name: "unknown service", service: "Status", errIs: bmclibErrs.ErrManagerNetworkServiceNotFound},
		{name: "service name is case sensitive", service: "ipmi", errIs: bmclibErrs.ErrManagerNetworkServiceNotFound},
		{name: "port zero", service: bmc.ServiceSSH, port: &zero, errMsg: "port 0 is out of range"},
		{name: "port above 65535", service: bmc.ServiceSSH, port: &tooHigh, errMsg: "port 65536 is out of range"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []networkProtocolPatch

			mux := http.NewServeMux()
			mux.HandleFunc(dellNetworkProtocolPath, dellNetworkProtocolHandler(t, &patches))
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			err := client.SetManagerNetworkService(context.Background(), tt.service, true, tt.port)
			require.Error(t, err)
			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}
			if tt.errMsg != "" {
				assert.ErrorContains(t, err, tt.errMsg)
			}
			assert.Empty(t, patches, "a refused change must not reach the BMC")
		})
	}
}

func TestSetManagerNetworkServiceIfMatch(t *testing.T) {
	newMux := func(patches *[]networkProtocolPatch) *http.ServeMux {
		handler := dellNetworkProtocolHandler(t, patches)
		mux := http.NewServeMux()
		mux.HandleFunc(dellNetworkProtocolPath, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `W/"7d1a"`)
			handler(w, r)
		})

		return mux
	}

	t.Run("resource ETag is sent", func(t *testing.T) {
		var patches []networkProtocolPatch
		client := newDellManagerNetworkClient(t, newMux(&patches), endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

		require.NoError(t, client.SetManagerNetworkService(context.Background(), bmc.ServiceIPMI, false, nil))
		require.Len(t, patches, 1)
		assert.Equal(t, `W/"7d1a"`, patches[0].ifMatch)
	})

	t.Run("ETag matching disabled", func(t *testing.T) {
		var patches []networkProtocolPatch
		client := newDellManagerNetworkClient(t, newMux(&patches), endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
		client.disableEtagMatch = true

		require.NoError(t, client.SetManagerNetworkService(context.Background(), bmc.ServiceIPMI, false, nil))
		require.Len(t, patches, 1)
		assert.Empty(t, patches[0].ifMatch)
	})
}

func TestSetManagerNetworkServiceRejected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write(mustReadFile(t, "dell/networkprotocol.json"))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Port is in use"}}`))
		}
	})
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	port := 443
	err := client.SetManagerNetworkService(context.Background(), bmc.ServiceSSH, true, &port)
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolSet)
	assert.ErrorContains(t, err, "Port is in use")
}

func TestSetManagerNetworkServiceNoResource(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, notFound)
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	err := client.SetManagerNetworkService(context.Background(), bmc.ServiceIPMI, false, nil)
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolNotFound)
}

func TestSetManagerNTPServers(t *testing.T) {
	testCases := []struct {
		name    string
		servers []string
		want    string
	}{
		{name: "set", servers: []string{"10.0.0.1", "ntp.example.org"}, want: `{"NTP":{"NTPServers":["10.0.0.1","ntp.example.org"]}}`},
		{name: "clear with nil", want: `{"NTP":{"NTPServers":[]}}`},
		{name: "clear with an empty list", servers: []string{}, want: `{"NTP":{"NTPServers":[]}}`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []networkProtocolPatch

			mux := http.NewServeMux()
			mux.HandleFunc(dellNetworkProtocolPath, dellNetworkProtocolHandler(t, &patches))
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			require.NoError(t, client.SetManagerNTPServers(context.Background(), tt.servers))

			require.Len(t, patches, 1, "expected one PATCH of the NetworkProtocol resource")
			assert.JSONEq(t, tt.want, patches[0].body, "only NTP.NTPServers must be sent")
		})
	}
}

func TestSetManagerNTPServersRejected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write(mustReadFile(t, "dell/networkprotocol.json"))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"too many NTP servers"}}`))
		}
	})
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	err := client.SetManagerNTPServers(context.Background(), []string{"a", "b", "c", "d"})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolSet)
	assert.ErrorContains(t, err, "too many NTP servers")
}

func TestSetManagerNTPServersNoResource(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(dellNetworkProtocolPath, notFound)
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	err := client.SetManagerNTPServers(context.Background(), []string{"10.0.0.1"})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerNetworkProtocolNotFound)
}

// ethernetInterfacePatch is a PATCH request received by the EthernetInterface handler.
type ethernetInterfacePatch struct {
	body    string
	ifMatch string
}

// newDellEthernetInterfaceMux serves the Dell EthernetInterfaces collection and its NIC.1 member,
// recording PATCH requests to the member and answering them with the given status. A non-empty
// etag is returned in the ETag header of the member.
func newDellEthernetInterfaceMux(t *testing.T, patches *[]ethernetInterfacePatch, patchStatus int, etag string) *http.ServeMux {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
	mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if etag != "" {
				w.Header().Set("ETag", etag)
			}
			_, _ = w.Write(mustReadFile(t, "dell/ethernetinterface_nic_1.json"))
		case http.MethodPatch:
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			*patches = append(*patches, ethernetInterfacePatch{body: string(body), ifMatch: r.Header.Get("If-Match")})
			w.WriteHeader(patchStatus)
			if patchStatus >= http.StatusBadRequest {
				_, _ = w.Write([]byte(`{"error":{"message":"The value is not valid for the property"}}`))
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	return mux
}

func ptr[T any](v T) *T { return &v }

func nameServers(servers ...string) *[]netip.Addr {
	out := make([]netip.Addr, 0, len(servers))
	for _, s := range servers {
		out = append(out, netip.MustParseAddr(s))
	}

	return &out
}

// staticIPv4 builds a static address list from address/prefix and gateway pairs; an empty gateway
// leaves the entry without one.
func staticIPv4(pairs ...string) *[]bmc.ManagerIPv4StaticAddress {
	out := make([]bmc.ManagerIPv4StaticAddress, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		entry := bmc.ManagerIPv4StaticAddress{Address: netip.MustParsePrefix(pairs[i])}
		if pairs[i+1] != "" {
			entry.Gateway = netip.MustParseAddr(pairs[i+1])
		}
		out = append(out, entry)
	}

	return &out
}

func TestUpdateManagerEthernetInterface(t *testing.T) {
	// The fixture reports HostName "idrac-7XK9Q33", StaticNameServers 10.0.0.2, 10.0.0.3,
	// DHCPv4 disabled, the VLAN disabled with ID 1 and the static IPv4 address 10.0.0.5/24 with
	// gateway 10.0.0.1.
	testCases := []struct {
		name   string
		update bmc.ManagerEthernetInterfaceUpdate
		// want is the PATCH body; empty when no request must be sent.
		want string
	}{
		{
			name:   "host name",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")},
			want:   `{"HostName":"bmc-r12-u07"}`,
		},
		{
			name:   "name servers, IPv4 and IPv6",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("10.0.0.9", "2001:db8::53")},
			want:   `{"StaticNameServers":["10.0.0.9","2001:db8::53"]}`,
		},
		{
			name:   "name servers, order is kept",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("10.0.0.3", "10.0.0.2")},
			want:   `{"StaticNameServers":["10.0.0.3","10.0.0.2"]}`,
		},
		{
			name:   "IPv4-mapped address is sent as IPv4",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("::ffff:10.0.0.9")},
			want:   `{"StaticNameServers":["10.0.0.9"]}`,
		},
		{
			name:   "empty list clears",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{}},
			want:   `{"StaticNameServers":[]}`,
		},
		{
			name:   "host name and name servers travel in one request",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), StaticNameServers: nameServers("10.0.0.9")},
			want:   `{"HostName":"bmc-r12-u07","StaticNameServers":["10.0.0.9"]}`,
		},
		{
			name:   "only what differs is sent",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), StaticNameServers: nameServers("10.0.0.2", "10.0.0.3")},
			want:   `{"HostName":"bmc-r12-u07"}`,
		},
		{
			name:   "host name the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("idrac-7XK9Q33")},
		},
		{
			name:   "name servers the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("10.0.0.2", "10.0.0.3")},
		},
		{
			name:   "IPv4-mapped form of the name servers the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("::ffff:10.0.0.2", "::ffff:10.0.0.3")},
		},
		{
			name:   "DHCPv4 on",
			update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true)},
			want:   `{"DHCPv4":{"DHCPEnabled":true}}`,
		},
		{
			name:   "DHCPv4 state the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(false)},
		},
		{
			name:   "host name and DHCPv4 travel in one request",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), DHCPv4Enabled: ptr(true)},
			want:   `{"DHCPv4":{"DHCPEnabled":true},"HostName":"bmc-r12-u07"}`,
		},
		{
			name:   "VLAN on with an ID",
			update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(true), VLANID: ptr(285)},
			want:   `{"VLAN":{"VLANEnable":true,"VLANId":285}}`,
		},
		{
			name:   "VLAN on, the ID is left as it is",
			update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(true)},
			want:   `{"VLAN":{"VLANEnable":true}}`,
		},
		{
			name:   "VLAN ID alone",
			update: bmc.ManagerEthernetInterfaceUpdate{VLANID: ptr(285)},
			want:   `{"VLAN":{"VLANId":285}}`,
		},
		{
			name:   "VLAN on with the ID the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(true), VLANID: ptr(1)},
			want:   `{"VLAN":{"VLANEnable":true}}`,
		},
		{
			name:   "VLAN state the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(false), VLANID: ptr(1)},
		},
		{
			name:   "DHCPv4 and VLAN travel in one request",
			update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true), VLANEnabled: ptr(true), VLANID: ptr(285)},
			want:   `{"DHCPv4":{"DHCPEnabled":true},"VLAN":{"VLANEnable":true,"VLANId":285}}`,
		},
		{
			name:   "static address with a gateway",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.6/24", "10.0.0.1")},
			want:   `{"IPv4StaticAddresses":[{"Address":"10.0.0.6","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:   "static address without a gateway carries no Gateway member",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "")},
			want:   `{"IPv4StaticAddresses":[{"Address":"10.0.0.5","SubnetMask":"255.255.255.0"}]}`,
		},
		{
			name:   "host bits are kept, the mask comes from the prefix length",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("172.16.5.130/23", "172.16.4.1")},
			want:   `{"IPv4StaticAddresses":[{"Address":"172.16.5.130","SubnetMask":"255.255.254.0","Gateway":"172.16.4.1"}]}`,
		},
		{
			name:   "IPv4-mapped gateway is sent as IPv4",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.6/24", "::ffff:10.0.0.1")},
			want:   `{"IPv4StaticAddresses":[{"Address":"10.0.0.6","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:   "static addresses, order is kept",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.1.5/24", "", "10.0.0.5/24", "10.0.0.1")},
			want:   `{"IPv4StaticAddresses":[{"Address":"10.0.1.5","SubnetMask":"255.255.255.0"},{"Address":"10.0.0.5","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:   "empty static address list clears",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]bmc.ManagerIPv4StaticAddress{}},
			want:   `{"IPv4StaticAddresses":[]}`,
		},
		{
			name:   "static address the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "10.0.0.1")},
		},
		{
			name:   "DHCPv4 and the static address travel in one request",
			update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true), IPv4StaticAddresses: staticIPv4("10.0.0.6/24", "10.0.0.1")},
			want:   `{"DHCPv4":{"DHCPEnabled":true},"IPv4StaticAddresses":[{"Address":"10.0.0.6","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:   "host name with the static address the interface already has",
			update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "10.0.0.1")},
			want:   `{"HostName":"bmc-r12-u07"}`,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := newDellEthernetInterfaceMux(t, &patches, http.StatusOK, "")
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", tt.update))

			if tt.want == "" {
				assert.Empty(t, patches, "an update that changes nothing must not be written")
				return
			}

			require.Len(t, patches, 1, "expected one PATCH of the EthernetInterface resource")
			assert.JSONEq(t, tt.want, patches[0].body)
			assert.Empty(t, patches[0].ifMatch, "the fixture carries no ETag")
		})
	}
}

// Clearing a static name server list that is already empty sends nothing, however the BMC reports
// the empty list: a BMC without the property may refuse a PATCH that names it.
func TestUpdateManagerEthernetInterfaceClearEmptyNameServers(t *testing.T) {
	testCases := []struct {
		name     string
		property string
	}{
		{name: "property omitted", property: ""},
		{name: "property is null", property: `, "StaticNameServers": null`},
		{name: "property is an empty list", property: `, "StaticNameServers": []`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := http.NewServeMux()
			mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
			mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPatch {
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					patches = append(patches, ethernetInterfacePatch{body: string(body)})
					return
				}
				_, _ = w.Write([]byte(`{"@odata.id": "` + dellEthernetInterfacePath + `", "Id": "NIC.1", "HostName": "idrac-7XK9Q33"` + tt.property + `}`))
			})
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			for _, servers := range []*[]netip.Addr{{}, ptr([]netip.Addr(nil))} {
				update := bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: servers}
				require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
			}
			assert.Empty(t, patches, "clearing an empty list must not be written")

			// Setting a list on such an interface is still written.
			update := bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("10.0.0.9")}
			require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
			require.Len(t, patches, 1)
			assert.JSONEq(t, `{"StaticNameServers":["10.0.0.9"]}`, patches[0].body)
		})
	}
}

// Static IPv4 addresses are compared by value: what a BMC adds to the entries it reports, or how it
// spells a missing gateway, does not make an unchanged list look changed.
func TestUpdateManagerEthernetInterfaceStaticIPv4AsReported(t *testing.T) {
	testCases := []struct {
		name     string
		reported string
		update   *[]bmc.ManagerIPv4StaticAddress
		// want is the PATCH body; empty when no request must be sent.
		want string
	}{
		{
			name:     "entry with AddressOrigin and Oem",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.255.0", "Gateway": "10.0.0.1", "AddressOrigin": "Static", "Oem": {"Vendor": {"Index": 1}}}]`,
			update:   staticIPv4("10.0.0.5/24", "10.0.0.1"),
		},
		{
			name:     "no gateway reported as 0.0.0.0",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.255.0", "Gateway": "0.0.0.0"}]`,
			update:   staticIPv4("10.0.0.5/24", ""),
		},
		{
			name:     "no gateway reported as null",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.255.0", "Gateway": null}]`,
			update:   staticIPv4("10.0.0.5/24", ""),
		},
		{
			name:     "another subnet mask",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.0.0", "Gateway": "10.0.0.1"}]`,
			update:   staticIPv4("10.0.0.5/24", "10.0.0.1"),
			want:     `{"IPv4StaticAddresses":[{"Address":"10.0.0.5","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:     "gateway added",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.255.0", "Gateway": "0.0.0.0"}]`,
			update:   staticIPv4("10.0.0.5/24", "10.0.0.1"),
			want:     `{"IPv4StaticAddresses":[{"Address":"10.0.0.5","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:     "another order",
			reported: `[{"Address": "10.0.0.5", "SubnetMask": "255.255.255.0"}, {"Address": "10.0.1.5", "SubnetMask": "255.255.255.0"}]`,
			update:   staticIPv4("10.0.1.5/24", "", "10.0.0.5/24", ""),
			want:     `{"IPv4StaticAddresses":[{"Address":"10.0.1.5","SubnetMask":"255.255.255.0"},{"Address":"10.0.0.5","SubnetMask":"255.255.255.0"}]}`,
		},
		{
			name:     "entry that is not an address is replaced",
			reported: `[{"Address": "", "SubnetMask": ""}]`,
			update:   staticIPv4("10.0.0.5/24", ""),
			want:     `{"IPv4StaticAddresses":[{"Address":"10.0.0.5","SubnetMask":"255.255.255.0"}]}`,
		},
		{
			name:     "first address on an empty list",
			reported: `[]`,
			update:   staticIPv4("10.0.0.5/24", "10.0.0.1"),
			want:     `{"IPv4StaticAddresses":[{"Address":"10.0.0.5","SubnetMask":"255.255.255.0","Gateway":"10.0.0.1"}]}`,
		},
		{
			name:     "clearing an empty list",
			reported: `[]`,
			update:   &[]bmc.ManagerIPv4StaticAddress{},
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := http.NewServeMux()
			mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
			mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPatch {
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					patches = append(patches, ethernetInterfacePatch{body: string(body)})
					return
				}
				_, _ = w.Write([]byte(`{"@odata.id": "` + dellEthernetInterfacePath + `", "Id": "NIC.1", "IPv4StaticAddresses": ` + tt.reported + `}`))
			})
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			update := bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: tt.update}
			require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))

			if tt.want == "" {
				assert.Empty(t, patches, "an unchanged list must not be written")
				return
			}

			require.Len(t, patches, 1)
			assert.JSONEq(t, tt.want, patches[0].body)
		})
	}
}

// Clearing the static IPv4 addresses of an interface that does not report the property is nothing
// to do; setting them there is refused (TestUpdateManagerEthernetInterfacePropertyNotReported).
func TestUpdateManagerEthernetInterfaceClearUnreportedStaticIPv4(t *testing.T) {
	for name, property := range map[string]string{"property omitted": "", "property is null": `, "IPv4StaticAddresses": null`} {
		t.Run(name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := http.NewServeMux()
			mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
			mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPatch {
					patches = append(patches, ethernetInterfacePatch{})
					return
				}
				_, _ = w.Write([]byte(`{"@odata.id": "` + dellEthernetInterfacePath + `", "Id": "NIC.1"` + property + `}`))
			})
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			update := bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]bmc.ManagerIPv4StaticAddress{}}
			require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
			assert.Empty(t, patches, "clearing a list the BMC does not report must not be written")
		})
	}
}

// A property the interface does not report is not written, and neither is anything else the
// update carries: gofish reads the absent property as its zero value, so "off" would otherwise
// send nothing and report success.
func TestUpdateManagerEthernetInterfacePropertyNotReported(t *testing.T) {
	testCases := []struct {
		name string
		// resource is appended to the interface document.
		resource string
		update   bmc.ManagerEthernetInterfaceUpdate
		property string
	}{
		{name: "DHCPv4 off, property omitted", update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(false)}, property: "DHCPv4"},
		{name: "DHCPv4 on, property omitted", update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true)}, property: "DHCPv4"},
		{name: "DHCPv4, property is null", resource: `, "DHCPv4": null`, update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true)}, property: "DHCPv4"},
		{name: "host name is not written either", update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), DHCPv4Enabled: ptr(true)}, property: "DHCPv4"},
		{name: "VLAN off, property omitted", update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(false)}, property: "VLAN"},
		{name: "VLAN ID, property omitted", update: bmc.ManagerEthernetInterfaceUpdate{VLANID: ptr(285)}, property: "VLAN"},
		{name: "VLAN, property is null", resource: `, "VLAN": null`, update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(true), VLANID: ptr(285)}, property: "VLAN"},
		{name: "static address, property omitted", update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "10.0.0.1")}, property: "IPv4StaticAddresses"},
		{name: "static address, property is null", resource: `, "IPv4StaticAddresses": null`, update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "")}, property: "IPv4StaticAddresses"},
		{name: "host name is not written without the static address", update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "")}, property: "IPv4StaticAddresses"},
		{name: "DHCPv4 is not written without VLAN", resource: `, "DHCPv4": {"DHCPEnabled": false}`, update: bmc.ManagerEthernetInterfaceUpdate{DHCPv4Enabled: ptr(true), VLANID: ptr(285)}, property: "VLAN"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := http.NewServeMux()
			mux.HandleFunc(dellEthernetInterfacesPath, endpointFunc(t, "dell/ethernetinterfaces.json"))
			mux.HandleFunc(dellEthernetInterfacePath, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPatch {
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					patches = append(patches, ethernetInterfacePatch{body: string(body)})
					return
				}
				_, _ = w.Write([]byte(`{"@odata.id": "` + dellEthernetInterfacePath + `", "Id": "NIC.1", "HostName": "idrac-7XK9Q33"` + tt.resource + `}`))
			})
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			err := client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", tt.update)
			assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfacePropertyNotFound)
			assert.ErrorContains(t, err, "interface NIC.1, "+tt.property)
			assert.Empty(t, patches, "a refused update must not reach the BMC")

			// What the interface does report is still written.
			update := bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")}
			require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
			require.Len(t, patches, 1)
			assert.JSONEq(t, `{"HostName":"bmc-r12-u07"}`, patches[0].body)
		})
	}
}

func TestUpdateManagerEthernetInterfaceRefused(t *testing.T) {
	hostName := bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")}
	testCases := []struct {
		name   string
		id     string
		update bmc.ManagerEthernetInterfaceUpdate
		errIs  error
		errMsg string
	}{
		{name: "unknown interface", id: "eth9", update: hostName, errIs: bmclibErrs.ErrManagerEthernetInterfaceNotFound},
		{name: "interface ID is case sensitive", id: "nic.1", update: hostName, errIs: bmclibErrs.ErrManagerEthernetInterfaceNotFound},
		{name: "nothing set", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{}, errMsg: "interface NIC.1: the update sets no property"},
		{name: "empty host name", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("")}, errMsg: "host name is empty"},
		{name: "zero address", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: &[]netip.Addr{netip.MustParseAddr("10.0.0.9"), {}}}, errMsg: "name server 1 is not a valid address"},
		{name: "zoned IPv6 address", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("fe80::1%eth0")}, errMsg: "name server 0 is not a valid address"},
		{name: "unspecified IPv4 address", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("0.0.0.0")}, errMsg: "name server 0 is not a valid address"},
		{name: "unspecified IPv6 address", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{StaticNameServers: nameServers("::")}, errMsg: "name server 0 is not a valid address"},
		{name: "VLAN ID out of range", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{VLANEnabled: ptr(true), VLANID: ptr(4095)}, errMsg: "interface NIC.1: VLAN ID 4095 is out of range"},
		{name: "static address without a prefix length", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: &[]bmc.ManagerIPv4StaticAddress{{}}}, errMsg: "interface NIC.1: IPv4 static address 0 is not a valid IPv4 address with a prefix length"},
		{name: "IPv6 gateway", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{IPv4StaticAddresses: staticIPv4("10.0.0.5/24", "2001:db8::1")}, errMsg: "gateway of IPv4 static address 0 is not a valid IPv4 address"},
		{name: "a valid host name does not carry a bad address", id: "NIC.1", update: bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07"), StaticNameServers: nameServers("::")}, errMsg: "name server 0 is not a valid address"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []ethernetInterfacePatch
			mux := newDellEthernetInterfaceMux(t, &patches, http.StatusOK, "")
			client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

			err := client.UpdateManagerEthernetInterface(context.Background(), tt.id, tt.update)
			require.Error(t, err)
			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}
			if tt.errMsg != "" {
				assert.ErrorContains(t, err, tt.errMsg)
			}
			assert.Empty(t, patches, "a refused change must not reach the BMC")
		})
	}
}

// Input that cannot be sent is refused before the BMC is asked for anything.
func TestUpdateManagerEthernetInterfaceInvalidInputSendsNoRequest(t *testing.T) {
	root := ethernetManagersMockup(t, []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}}, map[string][]string{"BMC": {"eth0"}})
	client, mockup := newMockupClient(t, root)
	before := len(mockup.Requests())

	err := client.UpdateManagerEthernetInterface(context.Background(), "", bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfaceNotFound)
	assert.ErrorContains(t, err, "ID is empty")

	err = client.UpdateManagerEthernetInterface(context.Background(), "eth0", bmc.ManagerEthernetInterfaceUpdate{})
	assert.ErrorContains(t, err, "the update sets no property")

	assert.Len(t, mockup.Requests(), before, "no request must be made for input that cannot be sent")
}

func TestUpdateManagerEthernetInterfaceIfMatch(t *testing.T) {
	update := bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")}

	t.Run("resource ETag is sent", func(t *testing.T) {
		var patches []ethernetInterfacePatch
		mux := newDellEthernetInterfaceMux(t, &patches, http.StatusOK, `W/"3c9e"`)
		client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

		require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
		require.Len(t, patches, 1)
		assert.Equal(t, `W/"3c9e"`, patches[0].ifMatch)
	})

	t.Run("ETag matching disabled", func(t *testing.T) {
		var patches []ethernetInterfacePatch
		mux := newDellEthernetInterfaceMux(t, &patches, http.StatusOK, `W/"3c9e"`)
		client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
		client.disableEtagMatch = true

		require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", update))
		require.Len(t, patches, 1)
		assert.Empty(t, patches[0].ifMatch)
	})
}

// A rejection carries both the bmclib error and the gofish one, with the status and the BMC's
// message.
func TestUpdateManagerEthernetInterfaceRejected(t *testing.T) {
	var patches []ethernetInterfacePatch
	mux := newDellEthernetInterfaceMux(t, &patches, http.StatusBadRequest, "")
	client := newDellManagerNetworkClient(t, mux, endpointFunc(t, "dell/manager.idrac.embedded.1.json"))

	err := client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc r12")})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfaceSet)
	assert.ErrorContains(t, err, "The value is not valid for the property")

	var redfishErr *schemas.Error
	require.ErrorAs(t, err, &redfishErr)
	assert.Equal(t, http.StatusBadRequest, redfishErr.HTTPReturnedStatusCode)
}

func TestUpdateManagerEthernetInterfaceNoCollection(t *testing.T) {
	// A BMC without an EthernetInterfaces link.
	client := newDellManagerNetworkClient(t, http.NewServeMux(), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"@odata.id": "` + dellManagerPath + `", "Id": "iDRAC.Embedded.1", "Name": "Manager", "ManagerType": "BMC"}`))
	})

	err := client.UpdateManagerEthernetInterface(context.Background(), "NIC.1", bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfacesNotFound)
}

// A write goes to the BMC that manages the selected system, wherever it stands in the manager
// collection, and is refused when there is none.
func TestUpdateManagerEthernetInterfaceManagerSelection(t *testing.T) {
	update := bmc.ManagerEthernetInterfaceUpdate{HostName: ptr("bmc-r12-u07")}

	testCases := []struct {
		name     string
		managers []mockupManager
		members  map[string][]string
		// want is the path of the PATCH; empty when the write must be refused.
		want  string
		errIs error
	}{
		{
			name: "enclosure manager listed before the BMC",
			managers: []mockupManager{
				{id: "CMC", managerType: "EnclosureManager", forServers: []string{"1"}},
				{id: "BMC", managerType: "BMC", forServers: []string{"1"}},
			},
			members: map[string][]string{"CMC": {"eth0"}, "BMC": {"eth0"}},
			want:    "/redfish/v1/Managers/BMC/EthernetInterfaces/eth0",
		},
		{
			name:     "single BMC without ManagerForServers",
			managers: []mockupManager{{id: "1", managerType: "BMC"}},
			members:  map[string][]string{"1": {"eth0"}},
			want:     "/redfish/v1/Managers/1/EthernetInterfaces/eth0",
		},
		{
			name:     "single manager that is not a BMC",
			managers: []mockupManager{{id: "CMC", managerType: "EnclosureManager", forServers: []string{"1"}}},
			members:  map[string][]string{"CMC": {"eth0"}},
			errIs:    bmclibErrs.ErrManagerEthernetInterfacesNotFound,
		},
		{
			name:     "single manager that reports no type",
			managers: []mockupManager{{id: "1", forServers: []string{"1"}}},
			members:  map[string][]string{"1": {"eth0"}},
			errIs:    bmclibErrs.ErrManagerEthernetInterfacesNotFound,
		},
		{
			name: "the BMC does not manage the system",
			managers: []mockupManager{
				{id: "CMC", managerType: "EnclosureManager", forServers: []string{"1"}},
				{id: "BMC", managerType: "BMC"},
			},
			members: map[string][]string{"CMC": {"eth0"}, "BMC": {"eth0"}},
			errIs:   bmclibErrs.ErrManagerEthernetInterfacesNotFound,
		},
		{
			name:     "BMC with an empty collection",
			managers: []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}},
			errIs:    bmclibErrs.ErrManagerEthernetInterfacesNotFound,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			client, mockup := newMockupClient(t, ethernetManagersMockup(t, tt.managers, tt.members))

			err := client.UpdateManagerEthernetInterface(context.Background(), "eth0", update)

			if tt.want == "" {
				assert.ErrorIs(t, err, tt.errIs)
				assert.Empty(t, mockup.writes(), "a refused change must not reach any manager")
				return
			}

			require.NoError(t, err)
			writes := mockup.writes()
			require.Len(t, writes, 1)
			assert.Equal(t, http.MethodPatch, writes[0].Method)
			assert.Equal(t, tt.want, writes[0].Path)
			assert.JSONEq(t, `{"HostName":"bmc-r12-u07"}`, writes[0].Body)
		})
	}
}
