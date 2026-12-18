package redfishwrapper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stmcginnis/gofish/schemas"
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

// serialInterfacePatch is a PATCH request received by the SerialInterface handler.
type serialInterfacePatch struct {
	body    string
	ifMatch string
}

// newSerialInterfaceMux serves the Lenovo XCC SerialInterfaces collection and its member 1,
// recording PATCH requests to the member and answering them with the given status. A non-empty
// etag is returned in the ETag header of the member.
func newSerialInterfaceMux(t *testing.T, patches *[]serialInterfacePatch, patchStatus int, etag string) *http.ServeMux {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc(serialInterfacesPath, endpointFunc(t, "lenovo/serialinterfaces.json"))
	mux.HandleFunc(serialInterfacePath, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if etag != "" {
				w.Header().Set("ETag", etag)
			}
			_, _ = w.Write(mustReadFile(t, "lenovo/serialinterface_1.json"))
		case http.MethodPatch:
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			*patches = append(*patches, serialInterfacePatch{body: string(body), ifMatch: r.Header.Get("If-Match")})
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

func TestUpdateManagerSerialInterface(t *testing.T) {
	// The fixture reports the interface enabled, 115200 bit/s, 8 data bits, parity None, 1 stop
	// bit and flow control None.
	testCases := []struct {
		name   string
		update bmc.ManagerSerialInterfaceUpdate
		// want is the PATCH body; empty when no request must be sent.
		want string
	}{
		{
			name:   "bit rate",
			update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600)},
			want:   `{"BitRate":"57600"}`,
		},
		{
			name:   "disabled",
			update: bmc.ManagerSerialInterfaceUpdate{Enabled: ptr(false)},
			want:   `{"InterfaceEnabled":false}`,
		},
		{
			name:   "several settings travel in one request",
			update: bmc.ManagerSerialInterfaceUpdate{Enabled: ptr(false), FlowControl: ptr(bmc.ManagerSerialFlowControlHardware)},
			want:   `{"FlowControl":"Hardware","InterfaceEnabled":false}`,
		},
		{
			name: "every setting",
			update: bmc.ManagerSerialInterfaceUpdate{
				Enabled:     ptr(false),
				BitRate:     ptr(bmc.ManagerSerialBitRate9600),
				DataBits:    ptr(bmc.ManagerSerialDataBits7),
				Parity:      ptr(bmc.ManagerSerialParityEven),
				StopBits:    ptr(bmc.ManagerSerialStopBits2),
				FlowControl: ptr(bmc.ManagerSerialFlowControlSoftware),
			},
			want: `{"BitRate":"9600","DataBits":"7","FlowControl":"Software","InterfaceEnabled":false,"Parity":"Even","StopBits":"2"}`,
		},
		{
			name:   "only what differs is sent",
			update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600), Parity: ptr(bmc.ManagerSerialParityNone)},
			want:   `{"BitRate":"57600"}`,
		},
		{
			name:   "bit rate the interface already has",
			update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate115200)},
		},
		{
			name: "every setting as the interface already has it",
			update: bmc.ManagerSerialInterfaceUpdate{
				Enabled:     ptr(true),
				BitRate:     ptr(bmc.ManagerSerialBitRate115200),
				DataBits:    ptr(bmc.ManagerSerialDataBits8),
				Parity:      ptr(bmc.ManagerSerialParityNone),
				StopBits:    ptr(bmc.ManagerSerialStopBits1),
				FlowControl: ptr(bmc.ManagerSerialFlowControlNone),
			},
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []serialInterfacePatch
			client := newSerialInterfaceClient(t, newSerialInterfaceMux(t, &patches, http.StatusOK, ""))

			require.NoError(t, client.UpdateManagerSerialInterface(context.Background(), "1", tt.update))

			if tt.want == "" {
				assert.Empty(t, patches, "an update that changes nothing must not be written")
				return
			}

			require.Len(t, patches, 1, "expected one PATCH of the SerialInterface resource")
			assert.JSONEq(t, tt.want, patches[0].body)
		})
	}
}

func TestUpdateManagerSerialInterfaceRefused(t *testing.T) {
	bitRate := bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600)}
	testCases := []struct {
		name   string
		id     string
		update bmc.ManagerSerialInterfaceUpdate
		errIs  error
		errMsg string
	}{
		{name: "unknown interface", id: "2", update: bitRate, errIs: bmclibErrs.ErrManagerSerialInterfaceNotFound},
		{name: "nothing set", id: "1", update: bmc.ManagerSerialInterfaceUpdate{}, errMsg: "interface 1: the update sets no property"},
		{name: "bit rate outside the set", id: "1", update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate("460800"))}, errMsg: `interface 1: bit rate "460800" is not a serial interface bit rate`},
		{name: "a valid setting does not carry a bad one", id: "1", update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600), Parity: ptr(bmc.ManagerSerialParity("none"))}, errMsg: `parity "none" is not a serial interface parity`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			var patches []serialInterfacePatch
			client := newSerialInterfaceClient(t, newSerialInterfaceMux(t, &patches, http.StatusOK, ""))

			err := client.UpdateManagerSerialInterface(context.Background(), tt.id, tt.update)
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
func TestUpdateManagerSerialInterfaceInvalidInputSendsNoRequest(t *testing.T) {
	root := serialManagersMockup(t, []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}}, map[string][]string{"BMC": {"1"}})
	client, mockup := newMockupClient(t, root)
	before := len(mockup.Requests())

	err := client.UpdateManagerSerialInterface(context.Background(), "", bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600)})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfaceNotFound)
	assert.ErrorContains(t, err, "ID is empty")

	err = client.UpdateManagerSerialInterface(context.Background(), "1", bmc.ManagerSerialInterfaceUpdate{})
	assert.ErrorContains(t, err, "the update sets no property")

	assert.Len(t, mockup.Requests(), before, "no request must be made for input that cannot be sent")
}

// The mockup member reports BitRate only. A setting it does not report is not written, whatever
// the value: gofish decodes the absent InterfaceEnabled as false, so turning the interface off
// would otherwise send nothing and report success.
func TestUpdateManagerSerialInterfacePropertyNotReported(t *testing.T) {
	testCases := []struct {
		name     string
		update   bmc.ManagerSerialInterfaceUpdate
		property string
	}{
		{name: "enabled off", update: bmc.ManagerSerialInterfaceUpdate{Enabled: ptr(false)}, property: "InterfaceEnabled"},
		{name: "enabled on", update: bmc.ManagerSerialInterfaceUpdate{Enabled: ptr(true)}, property: "InterfaceEnabled"},
		{name: "data bits", update: bmc.ManagerSerialInterfaceUpdate{DataBits: ptr(bmc.ManagerSerialDataBits8)}, property: "DataBits"},
		{name: "parity", update: bmc.ManagerSerialInterfaceUpdate{Parity: ptr(bmc.ManagerSerialParityEven)}, property: "Parity"},
		{name: "stop bits", update: bmc.ManagerSerialInterfaceUpdate{StopBits: ptr(bmc.ManagerSerialStopBits1)}, property: "StopBits"},
		{name: "flow control", update: bmc.ManagerSerialInterfaceUpdate{FlowControl: ptr(bmc.ManagerSerialFlowControlHardware)}, property: "FlowControl"},
		{name: "a reported setting does not carry an unreported one", update: bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600), FlowControl: ptr(bmc.ManagerSerialFlowControlHardware)}, property: "FlowControl"},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			root := serialManagersMockup(t, []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}}, map[string][]string{"BMC": {"1"}})
			client, mockup := newMockupClient(t, root)

			err := client.UpdateManagerSerialInterface(context.Background(), "1", tt.update)
			assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfacePropertyNotFound)
			assert.ErrorContains(t, err, "interface 1, "+tt.property)
			assert.Empty(t, mockup.writes(), "a refused change must not reach the BMC")
		})
	}
}

func TestUpdateManagerSerialInterfaceIfMatch(t *testing.T) {
	update := bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600)}

	// The XCC reports the ETag in the @odata.etag property of the resource as well as in the ETag
	// header; gofish sends the one of the property.
	t.Run("resource ETag is sent", func(t *testing.T) {
		var patches []serialInterfacePatch
		client := newSerialInterfaceClient(t, newSerialInterfaceMux(t, &patches, http.StatusOK, `W/"3c9e"`))

		require.NoError(t, client.UpdateManagerSerialInterface(context.Background(), "1", update))
		require.Len(t, patches, 1)
		assert.Equal(t, `"422191e272c428aa24e"`, patches[0].ifMatch)
	})

	t.Run("ETag matching disabled", func(t *testing.T) {
		var patches []serialInterfacePatch
		client := newSerialInterfaceClient(t, newSerialInterfaceMux(t, &patches, http.StatusOK, `W/"3c9e"`))
		client.disableEtagMatch = true

		require.NoError(t, client.UpdateManagerSerialInterface(context.Background(), "1", update))
		require.Len(t, patches, 1)
		assert.Empty(t, patches[0].ifMatch)
	})
}

// A rejection carries both the bmclib error and the gofish one, with the status and the BMC's
// message.
func TestUpdateManagerSerialInterfaceRejected(t *testing.T) {
	var patches []serialInterfacePatch
	client := newSerialInterfaceClient(t, newSerialInterfaceMux(t, &patches, http.StatusBadRequest, ""))

	err := client.UpdateManagerSerialInterface(context.Background(), "1", bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate230400)})
	assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfaceSet)
	assert.ErrorContains(t, err, "The value is not valid for the property")

	var redfishErr *schemas.Error
	require.ErrorAs(t, err, &redfishErr)
	assert.Equal(t, http.StatusBadRequest, redfishErr.HTTPReturnedStatusCode)
}

// A write goes to the BMC that manages the selected system, wherever it stands in the manager
// collection, and is refused when there is none.
func TestUpdateManagerSerialInterfaceManagerSelection(t *testing.T) {
	update := bmc.ManagerSerialInterfaceUpdate{BitRate: ptr(bmc.ManagerSerialBitRate57600)}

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
			members: map[string][]string{"CMC": {"1"}, "BMC": {"1"}},
			want:    "/redfish/v1/Managers/BMC/SerialInterfaces/1",
		},
		{
			name:     "single BMC without ManagerForServers",
			managers: []mockupManager{{id: "1", managerType: "BMC"}},
			members:  map[string][]string{"1": {"1"}},
			want:     "/redfish/v1/Managers/1/SerialInterfaces/1",
		},
		{
			name:     "single manager that is not a BMC",
			managers: []mockupManager{{id: "CMC", managerType: "EnclosureManager", forServers: []string{"1"}}},
			members:  map[string][]string{"CMC": {"1"}},
			errIs:    bmclibErrs.ErrManagerSerialInterfacesNotFound,
		},
		{
			name: "the BMC does not manage the system",
			managers: []mockupManager{
				{id: "CMC", managerType: "EnclosureManager", forServers: []string{"1"}},
				{id: "BMC", managerType: "BMC"},
			},
			members: map[string][]string{"CMC": {"1"}, "BMC": {"1"}},
			errIs:   bmclibErrs.ErrManagerSerialInterfacesNotFound,
		},
		{
			name:     "BMC without the collection",
			managers: []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}},
			errIs:    bmclibErrs.ErrManagerSerialInterfacesNotFound,
		},
		{
			name:     "BMC with an empty collection",
			managers: []mockupManager{{id: "BMC", managerType: "BMC", forServers: []string{"1"}}},
			members:  map[string][]string{"BMC": {}},
			errIs:    bmclibErrs.ErrManagerSerialInterfacesNotFound,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			client, mockup := newMockupClient(t, serialManagersMockup(t, tt.managers, tt.members))

			err := client.UpdateManagerSerialInterface(context.Background(), "1", update)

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
			assert.JSONEq(t, `{"BitRate":"57600"}`, writes[0].Body)
		})
	}
}
