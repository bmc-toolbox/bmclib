package supermicro

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
	"github.com/bmc-toolbox/bmclib/v2/internal/redfishwrapper"
)

// The resources are minimal documents written for the test, not a Supermicro response: the test
// covers the wiring of the provider, the redfishwrapper tests cover what it does.
func TestManagerSerialInterface(t *testing.T) {
	const (
		managerPath   = "/redfish/v1/Managers/1"
		interfacePath = managerPath + "/SerialInterfaces/1"
	)

	resources := map[string]string{
		"/redfish/v1/":                    `{"@odata.id": "/redfish/v1/", "RedfishVersion": "1.14.0", "Managers": {"@odata.id": "/redfish/v1/Managers"}}`,
		"/redfish/v1/Managers":            `{"@odata.id": "/redfish/v1/Managers", "Members": [{"@odata.id": "` + managerPath + `"}]}`,
		managerPath:                       `{"@odata.id": "` + managerPath + `", "Id": "1", "ManagerType": "BMC", "SerialInterfaces": {"@odata.id": "` + managerPath + `/SerialInterfaces"}}`,
		managerPath + "/SerialInterfaces": `{"@odata.id": "` + managerPath + `/SerialInterfaces", "Members": [{"@odata.id": "` + interfacePath + `"}]}`,
		interfacePath:                     `{"@odata.id": "` + interfacePath + `", "Id": "1", "InterfaceEnabled": true, "BitRate": "115200"}`,
	}

	var patched []string
	mux := http.NewServeMux()
	for p, body := range resources {
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPatch {
				b, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				patched = append(patched, r.URL.Path+" "+string(b))

				return
			}
			_, _ = w.Write([]byte(body))
		})
	}

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	bitRate := bmc.ManagerSerialBitRate57600
	update := bmc.ManagerSerialInterfaceUpdate{BitRate: &bitRate}

	client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), WithPort(parsedURL.Port()))

	t.Run("client not initialized", func(t *testing.T) {
		_, err := client.GetManagerSerialInterfaces(context.Background())
		assert.ErrorIs(t, err, bmclibErrs.ErrLoginFailed)

		err = client.UpdateManagerSerialInterface(context.Background(), "1", update)
		assert.ErrorIs(t, err, bmclibErrs.ErrLoginFailed)

		uninitialized := &Client{}
		_, err = uninitialized.GetManagerSerialInterfaces(context.Background())
		assert.ErrorIs(t, err, bmclibErrs.ErrLoginFailed)

		err = uninitialized.UpdateManagerSerialInterface(context.Background(), "1", update)
		assert.ErrorIs(t, err, bmclibErrs.ErrLoginFailed)

		assert.Empty(t, patched)
	})

	t.Run("passed to the redfish client", func(t *testing.T) {
		client.serviceClient.redfish = redfishwrapper.NewClient(
			parsedURL.Hostname(),
			parsedURL.Port(),
			"foo",
			"bar",
			redfishwrapper.WithHTTPClient(client.serviceClient.client),
			redfishwrapper.WithBasicAuthEnabled(true),
		)
		require.NoError(t, client.serviceClient.redfish.Open(context.Background()))
		defer func() { _ = client.serviceClient.redfish.Close(context.Background()) }()

		interfaces, err := client.GetManagerSerialInterfaces(context.Background())
		require.NoError(t, err)
		require.Len(t, interfaces, 1)
		assert.Equal(t, bmc.ManagerSerialInterface{ID: "1", Enabled: true, BitRate: bmc.ManagerSerialBitRate115200}, interfaces[0])

		require.NoError(t, client.UpdateManagerSerialInterface(context.Background(), "1", update))
		require.Len(t, patched, 1)
		assert.Equal(t, interfacePath+` {"BitRate":"57600"}`, patched[0])

		err = client.UpdateManagerSerialInterface(context.Background(), "7", update)
		assert.ErrorIs(t, err, bmclibErrs.ErrManagerSerialInterfaceNotFound)
		assert.Len(t, patched, 1)
	})
}
