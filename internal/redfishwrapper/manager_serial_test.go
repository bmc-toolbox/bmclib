package redfishwrapper

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

const (
	serialManagerPath    = "/redfish/v1/Managers/1"
	serialInterfacesPath = serialManagerPath + "/SerialInterfaces"
	serialInterfacePath  = serialInterfacesPath + "/1"
)

// newSerialInterfaceClient serves the service root, the manager collection and its one manager of
// type BMC, which links the SerialInterfaces collection; the collection and its member are served
// by the handlers of mux.
func newSerialInterfaceClient(t *testing.T, mux *http.ServeMux) *Client {
	t.Helper()

	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "managers.json"))
	mux.HandleFunc(serialManagerPath, endpointFunc(t, "managers_1.json"))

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

// The fixtures are the SerialInterfaces collection and its member as a Lenovo XCC returns them.
func TestGetManagerSerialInterfaces(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(serialInterfacesPath, endpointFunc(t, "lenovo/serialinterfaces.json"))
	mux.HandleFunc(serialInterfacePath, endpointFunc(t, "lenovo/serialinterface_1.json"))
	client := newSerialInterfaceClient(t, mux)

	interfaces, err := client.GetManagerSerialInterfaces(context.Background())
	require.NoError(t, err)

	assert.Equal(t, []bmc.ManagerSerialInterface{{
		ID:          "1",
		Name:        "Serial Interface",
		Enabled:     true,
		BitRate:     bmc.ManagerSerialBitRate115200,
		DataBits:    bmc.ManagerSerialDataBits8,
		Parity:      bmc.ManagerSerialParityNone,
		StopBits:    bmc.ManagerSerialStopBits1,
		FlowControl: bmc.ManagerSerialFlowControlNone,
		SignalType:  "Rs232",
	}}, interfaces)
}

// A value that is none of the bmc constants is passed on as the BMC reports it.
func TestGetManagerSerialInterfacesValueOutsideConstants(t *testing.T) {
	member := strings.Replace(string(mustReadFile(t, "lenovo/serialinterface_1.json")), `"BitRate": "115200"`, `"BitRate": "460800"`, 1)

	mux := http.NewServeMux()
	mux.HandleFunc(serialInterfacesPath, endpointFunc(t, "lenovo/serialinterfaces.json"))
	mux.HandleFunc(serialInterfacePath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(member))
	})
	client := newSerialInterfaceClient(t, mux)

	interfaces, err := client.GetManagerSerialInterfaces(context.Background())
	require.NoError(t, err)
	require.Len(t, interfaces, 1)
	assert.Equal(t, bmc.ManagerSerialBitRate("460800"), interfaces[0].BitRate)
}

// serialManagersMockup builds a mockup with one system and the given managers, in order. A manager
// listed in members links a SerialInterfaces collection with those member IDs, each reporting
// 115200 bit/s; a manager that is not listed has no SerialInterfaces link.
func serialManagersMockup(t *testing.T, managers []mockupManager, members map[string][]string) string {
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
			"@odata.id": "/" + base,
			"Id":        m.id,
			"Name":      m.id,
			"Links":     map[string]any{"ManagerForServers": links("Systems", m.forServers)},
		}
		if m.managerType != "" {
			manager["ManagerType"] = m.managerType
		}

		if ids, ok := members[m.id]; ok {
			manager["SerialInterfaces"] = map[string]string{"@odata.id": "/" + base + "/SerialInterfaces"}

			memberLinks := make([]map[string]string, 0, len(ids))
			for _, id := range ids {
				memberPath := base + "/SerialInterfaces/" + id
				memberLinks = append(memberLinks, map[string]string{"@odata.id": "/" + memberPath})
				resources[memberPath] = mustJSON(t, map[string]any{
					"@odata.id": "/" + memberPath,
					"Id":        id,
					"BitRate":   "115200",
				})
			}
			resources[base+"/SerialInterfaces"] = mustJSON(t, map[string]any{
				"@odata.id": "/" + base + "/SerialInterfaces",
				"Members":   memberLinks,
			})
		}
		resources[base] = mustJSON(t, manager)
	}

	resources["redfish/v1/Managers"] = mustJSON(t, map[string]any{
		"@odata.id": "/redfish/v1/Managers",
		"Members":   links("Managers", managerIDs),
	})

	return writeMockup(t, resources)
}

func TestGetManagerSerialInterfacesManagerSelection(t *testing.T) {
	bmcManager := mockupManager{id: "BMC", managerType: "BMC", forServers: []string{"1"}}
	enclosure := mockupManager{id: "CMC", managerType: "EnclosureManager"}

	t.Run("a manager without the link is skipped", func(t *testing.T) {
		root := serialManagersMockup(t, []mockupManager{enclosure, bmcManager}, map[string][]string{"BMC": {"1"}})
		client, _ := newMockupClient(t, root)

		interfaces, err := client.GetManagerSerialInterfaces(context.Background())
		require.NoError(t, err)
		require.Len(t, interfaces, 1)
		assert.Equal(t, "1", interfaces[0].ID)
	})

	t.Run("a manager with an empty collection is skipped", func(t *testing.T) {
		root := serialManagersMockup(t, []mockupManager{enclosure, bmcManager}, map[string][]string{"CMC": {}, "BMC": {"1", "2"}})
		client, _ := newMockupClient(t, root)

		interfaces, err := client.GetManagerSerialInterfaces(context.Background())
		require.NoError(t, err)
		require.Len(t, interfaces, 2)
		assert.Equal(t, "1", interfaces[0].ID)
		assert.Equal(t, "2", interfaces[1].ID)
	})

	t.Run("no manager links the collection", func(t *testing.T) {
		root := serialManagersMockup(t, []mockupManager{bmcManager}, nil)
		client, _ := newMockupClient(t, root)

		_, err := client.GetManagerSerialInterfaces(context.Background())
		assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfacesNotFound)
	})

	t.Run("no manager has members", func(t *testing.T) {
		root := serialManagersMockup(t, []mockupManager{bmcManager}, map[string][]string{"BMC": {}})
		client, _ := newMockupClient(t, root)

		_, err := client.GetManagerSerialInterfaces(context.Background())
		assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfacesNotFound)
	})
}

// A collection the manager links but the BMC does not serve is an error, not an empty list.
func TestGetManagerSerialInterfacesErrorSurfaced(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(serialInterfacesPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	client := newSerialInterfaceClient(t, mux)

	_, err := client.GetManagerSerialInterfaces(context.Background())
	require.Error(t, err)
	assert.NotErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfacesNotFound)
	assert.ErrorContains(t, err, "manager 1 SerialInterfaces")
}
