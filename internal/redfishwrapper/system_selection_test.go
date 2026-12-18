package redfishwrapper

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newFixtureClient(t *testing.T, routes map[string]http.HandlerFunc, opts ...Option) *Client {
	t.Helper()

	mux := http.NewServeMux()
	for path, handler := range routes {
		mux.HandleFunc(path, handler)
	}

	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	require.NoError(t, err)

	opts = append([]Option{WithBasicAuthEnabled(true)}, opts...)
	client := NewClient(u.Hostname(), u.Port(), "", "", opts...)
	require.NoError(t, client.Open(context.Background()))
	t.Cleanup(func() { _ = client.Close(context.Background()) })

	return client
}

func hgxFixtureRoutes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()

	return map[string]http.HandlerFunc{
		"/redfish/v1/":                             endpointFunc(t, "hgx/serviceroot.json"),
		"/redfish/v1/Systems":                      endpointFunc(t, "hgx/systems.json"),
		"/redfish/v1/Systems/Self":                 endpointFunc(t, "hgx/system_Self.json"),
		"/redfish/v1/Systems/HGX_Baseboard_0":      endpointFunc(t, "hgx/system_HGX_Baseboard_0.json"),
		"/redfish/v1/Managers":                     endpointFunc(t, "hgx/managers.json"),
		"/redfish/v1/Managers/Self":                endpointFunc(t, "hgx/manager_Self.json"),
		"/redfish/v1/Managers/HGX_BMC_0":           endpointFunc(t, "hgx/manager_HGX_BMC_0.json"),
		"/redfish/v1/Managers/HGX_FabricManager_0": endpointFunc(t, "hgx/manager_HGX_FabricManager_0.json"),
	}
}

func TestSystemHGXSelectsHost(t *testing.T) {
	client := newFixtureClient(t, hgxFixtureRoutes(t))

	sys, err := client.System()
	require.NoError(t, err)
	require.NotNil(t, sys)
	assert.Equal(t, "Self", sys.ID)
	assert.Equal(t, "System", sys.Name)

	manager, err := client.bmcManager(context.Background())
	require.NoError(t, err)
	require.NotNil(t, manager)
	assert.Equal(t, "Self", manager.ID)
}

func TestSystemSingleSystemUnchanged(t *testing.T) {
	client := newFixtureClient(t, map[string]http.HandlerFunc{
		"/redfish/v1/":          endpointFunc(t, "serviceroot.json"),
		"/redfish/v1/Systems":   endpointFunc(t, "systems.json"),
		"/redfish/v1/Systems/1": endpointFunc(t, "systems_1.json"),
	})

	sys, err := client.System()
	require.NoError(t, err)
	require.NotNil(t, sys)
	assert.Equal(t, "1", sys.ID)
}

func TestSystemNamedSystemUnchanged(t *testing.T) {
	t.Run("selects named auxiliary system", func(t *testing.T) {
		client := newFixtureClient(t, hgxFixtureRoutes(t), WithSystemName("HGX_Baseboard_0"))

		sys, err := client.System()
		require.NoError(t, err)
		require.NotNil(t, sys)
		assert.Equal(t, "HGX_Baseboard_0", sys.ID)
	})

	t.Run("errors when named system is missing", func(t *testing.T) {
		client := newFixtureClient(t, hgxFixtureRoutes(t), WithSystemName("DoesNotExist"))

		_, err := client.System()
		require.ErrorContains(t, err, "no matching redfish system found for system: DoesNotExist")
	})
}

func TestSystemAmbiguousStillErrors(t *testing.T) {
	systemJSON := func(id, uuid string) string {
		return `{
			"@odata.type": "#ComputerSystem.v1_21_0.ComputerSystem",
			"@odata.id": "/redfish/v1/Systems/` + id + `",
			"Id": "` + id + `",
			"Name": "` + id + `",
			"UUID": "` + uuid + `"
		}`
	}

	client := newFixtureClient(t, map[string]http.HandlerFunc{
		"/redfish/v1/": endpointFunc(t, "hgx/serviceroot.json"),
		"/redfish/v1/Systems": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{
				"@odata.type": "#ComputerSystemCollection.ComputerSystemCollection",
				"@odata.id": "/redfish/v1/Systems",
				"Members": [
					{"@odata.id": "/redfish/v1/Systems/1"},
					{"@odata.id": "/redfish/v1/Systems/2"}
				]
			}`))
		},
		"/redfish/v1/Systems/1": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(systemJSON("1", "00000000-0000-0000-0000-000000000001")))
		},
		"/redfish/v1/Systems/2": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(systemJSON("2", "00000000-0000-0000-0000-000000000002")))
		},
	})

	_, err := client.System()
	require.ErrorContains(t, err, "no matching redfish system found for system: ")
}
