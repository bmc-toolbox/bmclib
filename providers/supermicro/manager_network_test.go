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

func TestUpdateManagerEthernetInterface(t *testing.T) {
	const (
		managerPath   = "/redfish/v1/Managers/1"
		interfacePath = managerPath + "/EthernetInterfaces/1"
	)

	resources := map[string]string{
		"/redfish/v1/":                      `{"@odata.id": "/redfish/v1/", "RedfishVersion": "1.14.0", "Managers": {"@odata.id": "/redfish/v1/Managers"}}`,
		"/redfish/v1/Managers":              `{"@odata.id": "/redfish/v1/Managers", "Members": [{"@odata.id": "` + managerPath + `"}]}`,
		managerPath:                         `{"@odata.id": "` + managerPath + `", "Id": "1", "ManagerType": "BMC", "EthernetInterfaces": {"@odata.id": "` + managerPath + `/EthernetInterfaces"}}`,
		managerPath + "/EthernetInterfaces": `{"@odata.id": "` + managerPath + `/EthernetInterfaces", "Members": [{"@odata.id": "` + interfacePath + `"}]}`,
		interfacePath:                       `{"@odata.id": "` + interfacePath + `", "Id": "1", "HostName": "old-name"}`,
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

	hostName := "bmc-r12-u07"
	update := bmc.ManagerEthernetInterfaceUpdate{HostName: &hostName}

	client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), WithPort(parsedURL.Port()))

	t.Run("client not initialized", func(t *testing.T) {
		err := client.UpdateManagerEthernetInterface(context.Background(), "1", update)
		assert.ErrorIs(t, err, bmclibErrs.ErrLoginFailed)

		uninitialized := &Client{}
		err = uninitialized.UpdateManagerEthernetInterface(context.Background(), "1", update)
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

		require.NoError(t, client.UpdateManagerEthernetInterface(context.Background(), "1", update))
		require.Len(t, patched, 1)
		assert.Equal(t, interfacePath+` {"HostName":"bmc-r12-u07"}`, patched[0])

		err := client.UpdateManagerEthernetInterface(context.Background(), "7", update)
		assert.ErrorIs(t, err, bmclibErrs.ErrManagerEthernetInterfaceNotFound)
		assert.Len(t, patched, 1)
	})
}
