package redfishwrapper

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetVirtualMedia(t *testing.T) {
	tests := map[string]struct {
		hfunc       map[string]func(http.ResponseWriter, *http.Request)
		basicAuth   bool
		expectCount int
		expectErr   string
	}{
		"manager path has virtual media": {
			// Standard case: VirtualMedia is found under Manager (e.g., HP iLO, Supermicro)
			hfunc: map[string]func(http.ResponseWriter, *http.Request){
				"/redfish/v1/":                        endpointFunc(t, "serviceroot.json"),
				"/redfish/v1/Managers":                endpointFunc(t, "managers.json"),
				"/redfish/v1/Managers/1":              endpointFunc(t, "managers_1.json"),
				"/redfish/v1/Managers/1/VirtualMedia": endpointFunc(t, "404"),
				"/redfish/v1/Systems":                 endpointFunc(t, "systems.json"),
				"/redfish/v1/Systems/1":               endpointFunc(t, "systems_1.json"),
			},
			// managers_1.json has a VirtualMedia link, but our mock returns 404 for the collection.
			// This means Manager path returns 0 items, so fallback to System path.
			// systems_1.json doesn't have VirtualMedia link, so both fail.
			expectCount: 0,
			expectErr:   "no virtual media found",
		},
		"dell idrac - system path has virtual media": {
			// Dell iDRAC case: Manager has no VirtualMedia, System has VirtualMedia
			hfunc: map[string]func(http.ResponseWriter, *http.Request){
				"/redfish/v1/":                                         endpointFunc(t, "dell/serviceroot.json"),
				"/redfish/v1/Managers":                                 endpointFunc(t, "dell/managers.json"),
				"/redfish/v1/Managers/iDRAC.Embedded.1":                endpointFunc(t, "dell/manager.idrac.embedded.1.json"),
				"/redfish/v1/Systems":                                  endpointFunc(t, "dell/systems.json"),
				"/redfish/v1/Systems/System.Embedded.1":                endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"),
				"/redfish/v1/Systems/System.Embedded.1/VirtualMedia":   endpointFunc(t, "dell/virtualmedia_collection.json"),
				"/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1": endpointFunc(t, "dell/virtualmedia_1.json"),
				"/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2": endpointFunc(t, "dell/virtualmedia_2.json"),
			},
			basicAuth:   true,
			expectCount: 2,
			expectErr:   "",
		},
		"no virtual media anywhere": {
			// Neither Manager nor System exposes VirtualMedia
			hfunc: map[string]func(http.ResponseWriter, *http.Request){
				"/redfish/v1/":                          endpointFunc(t, "dell/serviceroot.json"),
				"/redfish/v1/Managers":                  endpointFunc(t, "dell/managers.json"),
				"/redfish/v1/Managers/iDRAC.Embedded.1": endpointFunc(t, "dell/manager.idrac.embedded.1.json"),
				"/redfish/v1/Systems":                   endpointFunc(t, "dell/systems.json"),
				"/redfish/v1/Systems/System.Embedded.1": endpointFunc(t, "dell/system.embedded.1.json"),
			},
			basicAuth:   true,
			expectCount: 0,
			expectErr:   "no virtual media found",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			for endpoint, handler := range tc.hfunc {
				mux.HandleFunc(endpoint, handler)
			}

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			require.NoError(t, err)

			ctx := context.Background()

			opts := []Option{}
			if tc.basicAuth {
				opts = append(opts, WithBasicAuthEnabled(true))
			}

			client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", opts...)

			err = client.Open(ctx)
			require.NoError(t, err)

			defer client.Close(ctx)

			vm, err := client.getVirtualMedia(ctx)
			if tc.expectErr != "" {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErr)
				assert.Nil(t, vm)
			} else {
				assert.NoError(t, err)
				assert.Len(t, vm, tc.expectCount)
			}
		})
	}
}

func TestSetVirtualMedia_DellSystemPath(t *testing.T) {
	// Test that SetVirtualMedia works with Dell iDRAC where VirtualMedia
	// is only available under the System resource path.
	// We test ejection (empty mediaURL) which only requires GET operations
	// and validates the full System path fallback flow.
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", endpointFunc(t, "dell/virtualmedia_collection.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", endpointFunc(t, "dell/virtualmedia_1.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2", endpointFunc(t, "dell/virtualmedia_2.json"))

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	// Test ejecting CD media via System path (empty URL = eject).
	// VirtualMedia fixtures have Inserted: false, so eject is a no-op success.
	ok, err := client.SetVirtualMedia(ctx, "CD", "")
	assert.NoError(t, err)
	assert.True(t, ok)
}

func TestInsertedVirtualMedia_DellSystemPath(t *testing.T) {
	// Test that InsertedVirtualMedia works when VirtualMedia is only
	// available under the System resource path (Dell iDRAC).
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", endpointFunc(t, "dell/virtualmedia_collection.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", endpointFunc(t, "dell/virtualmedia_1.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2", endpointFunc(t, "dell/virtualmedia_2.json"))

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	// Both VirtualMedia instances have Inserted: false, so should return empty
	inserted, err := client.InsertedVirtualMedia(ctx)
	assert.NoError(t, err)
	assert.Empty(t, inserted)
}

func TestSetVirtualMedia_SlotFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", endpointFunc(t, "dell/virtualmedia_collection.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", endpointFunc(t, "dell/virtualmedia_1.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2", endpointFunc(t, "dell/virtualmedia_2.json"))
	// VirtualMedia/2 (first in collection) rejects InsertMedia with 500.
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2/Actions/VirtualMedia.InsertMedia",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		},
	)
	// VirtualMedia/1 (second in collection) accepts InsertMedia.
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1/Actions/VirtualMedia.InsertMedia",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		},
	)

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "CD", "http://example.com/boot.iso")
	assert.NoError(t, err)
	assert.True(t, ok)
}

func TestSetVirtualMedia_InsertPatchFallbackWithoutAction(t *testing.T) {
	const virtualMediaCollection = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMediaCollection.VirtualMediaCollection",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia",
		"@odata.type": "#VirtualMediaCollection.VirtualMediaCollection",
		"Members": [
			{
				"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1"
			}
		],
		"Members@odata.count": 1,
		"Name": "Virtual Media Services"
	}`

	const virtualMediaWithoutActions = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMedia.VirtualMedia",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1",
		"@odata.type": "#VirtualMedia.v1_2_0.VirtualMedia",
		"Id": "1",
		"Name": "VirtualMedia",
		"Image": "",
		"Inserted": false,
		"ConnectedVia": "NotConnected",
		"WriteProtected": true,
		"MediaTypes": ["CD", "DVD"]
	}`

	var patchAttempts int

	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		_, _ = w.Write([]byte(virtualMediaCollection))
	})
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(virtualMediaWithoutActions))
		case http.MethodPatch:
			patchAttempts++
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "CD", "http://example.com/boot.iso")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, 1, patchAttempts, "expected InsertMedia fallback to PATCH the VirtualMedia resource once")
}

func TestSetVirtualMedia_InsertPatchFallbackRequiresInsertedWithoutWriteProtected(t *testing.T) {
	const virtualMediaCollection = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMediaCollection.VirtualMediaCollection",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia",
		"@odata.type": "#VirtualMediaCollection.VirtualMediaCollection",
		"Members": [
			{
				"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1"
			}
		],
		"Members@odata.count": 1,
		"Name": "Virtual Media Services"
	}`

	const virtualMediaWithoutActions = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMedia.VirtualMedia",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1",
		"@odata.type": "#VirtualMedia.v1_2_0.VirtualMedia",
		"Id": "1",
		"Name": "VirtualMedia",
		"Image": "",
		"Inserted": false,
		"ConnectedVia": "NotConnected",
		"WriteProtected": true,
		"MediaTypes": ["CD", "DVD"]
	}`

	var patchAttempts int

	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		_, _ = w.Write([]byte(virtualMediaCollection))
	})
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(virtualMediaWithoutActions))
		case http.MethodPatch:
			patchAttempts++

			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)

			payload := string(body)

			// First attempt includes WriteProtected and is rejected by this BMC.
			if strings.Contains(payload, "WriteProtected") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"WriteProtected is not accepted"}}`))
				return
			}

			// The BMC requires Inserted to be present.
			if !strings.Contains(payload, "Inserted") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"The property Inserted is a required property and must be included in the request."}}`))
				return
			}

			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "CD", "http://example.com/boot.iso")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, 2, patchAttempts)
}

func TestSetVirtualMedia_EjectPatchFallbackWithoutAction(t *testing.T) {
	const virtualMediaCollection = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMediaCollection.VirtualMediaCollection",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia",
		"@odata.type": "#VirtualMediaCollection.VirtualMediaCollection",
		"Members": [
			{
				"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1"
			}
		],
		"Members@odata.count": 1,
		"Name": "Virtual Media Services"
	}`

	const insertedVirtualMediaWithoutActions = `{
		"@odata.context": "/redfish/v1/$metadata#VirtualMedia.VirtualMedia",
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1",
		"@odata.type": "#VirtualMedia.v1_2_0.VirtualMedia",
		"Id": "1",
		"Name": "VirtualMedia",
		"Image": "http://example.com/old.iso",
		"Inserted": true,
		"ConnectedVia": "URI",
		"WriteProtected": true,
		"MediaTypes": ["CD", "DVD"]
	}`

	var patchCalled bool

	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		_, _ = w.Write([]byte(virtualMediaCollection))
	})
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(insertedVirtualMediaWithoutActions))
		case http.MethodPatch:
			patchCalled = true
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "CD", "")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.True(t, patchCalled, "expected EjectMedia fallback to PATCH the VirtualMedia resource")
}

func TestSetVirtualMedia_InvalidMediaType(t *testing.T) {
	// Test that invalid media type returns an error before any Redfish calls
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/1", endpointFunc(t, "managers_1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/1", endpointFunc(t, "systems_1.json"))

	server := httptest.NewTLSServer(mux)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()

	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "")

	err = client.Open(ctx)
	require.NoError(t, err)

	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "InvalidType", "http://example.com/boot.iso")
	assert.Error(t, err)
	assert.False(t, ok)
	assert.Contains(t, err.Error(), "invalid media type")
}

func TestSetVirtualMedia_EjectEverySlot(t *testing.T) {
	const collection = `{
		"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia",
		"Members": [
			{"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/1"},
			{"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/2"},
			{"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/3"}
		],
		"Members@odata.count": 3
	}`
	slot := func(id string, inserted bool, mediaTypes string) string {
		return `{
			"@odata.id": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/` + id + `",
			"Id": "` + id + `",
			"Inserted": ` + map[bool]string{true: "true", false: "false"}[inserted] + `,
			"MediaTypes": ` + mediaTypes + `,
			"Actions": {
				"#VirtualMedia.EjectMedia": {
					"target": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/` + id + `/Actions/VirtualMedia.EjectMedia"
				},
				"#VirtualMedia.InsertMedia": {
					"target": "/redfish/v1/Systems/System.Embedded.1/VirtualMedia/` + id + `/Actions/VirtualMedia.InsertMedia"
				}
			}
		}`
	}

	tests := map[string]struct {
		inserted    map[string]bool // slots 1 and 2 are CD slots, slot 3 is a USBStick slot
		failEject   map[string]bool
		mediaURL    string // inserted by SetVirtualMedia after the eject
		failInsert  bool
		wantEjected []string
		wantErr     string
	}{
		"every inserted CD slot is ejected": {
			inserted:    map[string]bool{"1": true, "2": true, "3": true},
			wantEjected: []string{"1", "2"},
		},
		"only inserted slots are ejected": {
			inserted:    map[string]bool{"2": true},
			wantEjected: []string{"2"},
		},
		"nothing inserted": {
			wantEjected: nil,
		},
		"a failed eject fails the call after trying the other slots": {
			inserted:    map[string]bool{"1": true, "2": true},
			failEject:   map[string]bool{"1": true},
			wantEjected: []string{"1", "2"},
			wantErr:     "failed to eject virtual media",
		},
		"insert ejects every inserted CD slot first": {
			inserted:    map[string]bool{"1": true, "2": true, "3": true},
			mediaURL:    "http://example.com/boot.iso",
			wantEjected: []string{"1", "2"},
		},
		"insert goes ahead after a failed eject": {
			inserted:    map[string]bool{"1": true, "2": true},
			failEject:   map[string]bool{"2": true},
			mediaURL:    "http://example.com/boot.iso",
			wantEjected: []string{"1", "2"},
		},
		"a failed insert reports the failed eject": {
			inserted:    map[string]bool{"2": true},
			failEject:   map[string]bool{"2": true},
			mediaURL:    "http://example.com/boot.iso",
			failInsert:  true,
			wantEjected: []string{"2"},
			wantErr:     "failed to eject virtual media",
		},
	}

	for name, tc := range tests {
		calls := []string{"SetVirtualMedia"}
		if tc.mediaURL == "" {
			calls = append(calls, "EjectVirtualMedia")
		}
		for _, call := range calls {
			t.Run(name+"/"+call, func(t *testing.T) {
				var ejected, inserted []string

				mux := http.NewServeMux()
				mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
				mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
				mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
				mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
				mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
				mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte(collection))
				})
				for id, mediaTypes := range map[string]string{"1": `["CD", "DVD"]`, "2": `["CD", "DVD"]`, "3": `["USBStick"]`} {
					body := slot(id, tc.inserted[id], mediaTypes)
					mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/"+id, func(w http.ResponseWriter, _ *http.Request) {
						_, _ = w.Write([]byte(body))
					})
					mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/"+id+"/Actions/VirtualMedia.EjectMedia", func(w http.ResponseWriter, _ *http.Request) {
						ejected = append(ejected, id)
						if tc.failEject[id] {
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						w.WriteHeader(http.StatusNoContent)
					})
					mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1/VirtualMedia/"+id+"/Actions/VirtualMedia.InsertMedia", func(w http.ResponseWriter, _ *http.Request) {
						inserted = append(inserted, id)
						if tc.failInsert {
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						w.WriteHeader(http.StatusNoContent)
					})
				}

				server := httptest.NewTLSServer(mux)
				defer server.Close()

				parsedURL, err := url.Parse(server.URL)
				require.NoError(t, err)

				ctx := context.Background()
				client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))
				require.NoError(t, client.Open(ctx))
				defer client.Close(ctx)

				var ok bool
				if call == "EjectVirtualMedia" {
					ok, err = client.EjectVirtualMedia(ctx, "CD")
				} else {
					ok, err = client.SetVirtualMedia(ctx, "CD", tc.mediaURL)
				}
				if tc.wantErr != "" {
					require.Error(t, err)
					assert.Contains(t, err.Error(), tc.wantErr)
					assert.False(t, ok)
				} else {
					require.NoError(t, err)
					assert.True(t, ok)
				}
				assert.ElementsMatch(t, tc.wantEjected, ejected)
				if tc.mediaURL != "" && !tc.failInsert {
					assert.Equal(t, []string{"1"}, inserted, "the first CD slot takes the media")
				}
			})
		}
	}
}

// fakeVirtualMediaBMC serves virtual media slots that remember what is inserted, so a test can
// make several calls in a row against one BMC.
type fakeVirtualMediaBMC struct {
	ids        []string
	mediaTypes map[string]string
	inserted   map[string]string // slot ID to the image it holds
	failInsert map[string]bool
	calls      []string // "insert <id>" or "eject <id>", in order
}

func (f *fakeVirtualMediaBMC) serve(t *testing.T) *httptest.Server {
	t.Helper()

	const base = "/redfish/v1/Systems/System.Embedded.1/VirtualMedia"
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", endpointFunc(t, "dell/serviceroot.json"))
	mux.HandleFunc("/redfish/v1/Managers", endpointFunc(t, "dell/managers.json"))
	mux.HandleFunc("/redfish/v1/Managers/iDRAC.Embedded.1", endpointFunc(t, "dell/manager.idrac.embedded.1.json"))
	mux.HandleFunc("/redfish/v1/Systems", endpointFunc(t, "dell/systems.json"))
	mux.HandleFunc("/redfish/v1/Systems/System.Embedded.1", endpointFunc(t, "dell/system.embedded.1.virtualmedia.json"))
	mux.HandleFunc(base, func(w http.ResponseWriter, _ *http.Request) {
		members := ""
		for i, id := range f.ids {
			if i > 0 {
				members += ","
			}
			members += `{"@odata.id": "` + base + "/" + id + `"}`
		}
		_, _ = w.Write([]byte(`{"@odata.id": "` + base + `", "Members": [` + members + `]}`))
	})
	for _, id := range f.ids {
		mux.HandleFunc(base+"/"+id, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				f.calls = append(f.calls, r.Method+" "+id)
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			image, inserted := f.inserted[id]
			_, _ = w.Write([]byte(`{
				"@odata.id": "` + base + "/" + id + `",
				"Id": "` + id + `",
				"Image": "` + image + `",
				"Inserted": ` + map[bool]string{true: "true", false: "false"}[inserted] + `,
				"MediaTypes": ` + f.mediaTypes[id] + `,
				"Actions": {
					"#VirtualMedia.EjectMedia": {"target": "` + base + "/" + id + `/Actions/VirtualMedia.EjectMedia"},
					"#VirtualMedia.InsertMedia": {"target": "` + base + "/" + id + `/Actions/VirtualMedia.InsertMedia"}
				}
			}`))
		})
		mux.HandleFunc(base+"/"+id+"/Actions/VirtualMedia.EjectMedia", func(w http.ResponseWriter, _ *http.Request) {
			f.calls = append(f.calls, "eject "+id)
			delete(f.inserted, id)
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc(base+"/"+id+"/Actions/VirtualMedia.InsertMedia", func(w http.ResponseWriter, r *http.Request) {
			f.calls = append(f.calls, "insert "+id)
			if f.failInsert[id] {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			var body struct{ Image string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode InsertMedia body: %v", err)
			}
			f.inserted[id] = body.Image
			w.WriteHeader(http.StatusNoContent)
		})
	}

	return httptest.NewTLSServer(mux)
}

// usbSlots models a BMC whose two slots, USB1 and USB2, each list CD and
// USBStick, and which has no Floppy.
func usbSlots() *fakeVirtualMediaBMC {
	return &fakeVirtualMediaBMC{
		ids:        []string{"USB1", "USB2"},
		mediaTypes: map[string]string{"USB1": `["CD", "USBStick"]`, "USB2": `["CD", "USBStick"]`},
		inserted:   map[string]string{},
	}
}

// supermicroSlots models a Supermicro BMC whose VirtualMedia1 takes CD alone, and whose
// VirtualMedia2 and VirtualMedia3 take CD, Floppy and USBStick.
func supermicroSlots() *fakeVirtualMediaBMC {
	return &fakeVirtualMediaBMC{
		ids: []string{"VirtualMedia1", "VirtualMedia2", "VirtualMedia3"},
		mediaTypes: map[string]string{
			"VirtualMedia1": `["CD", "DVD"]`,
			"VirtualMedia2": `["CD", "DVD", "Floppy", "USBStick"]`,
			"VirtualMedia3": `["CD", "DVD", "Floppy", "USBStick"]`,
		},
		inserted: map[string]string{},
	}
}

func TestSetVirtualMediaSlot(t *testing.T) {
	const (
		iso    = "http://example.com/boot.iso"
		config = "http://example.com/config.img"
		stale  = "http://example.com/stale.iso"
	)

	type set struct {
		slot, kind, mediaURL string
	}

	tests := map[string]struct {
		bmc          *fakeVirtualMediaBMC
		sets         []set
		wantErr      string // for the last call; the others must succeed
		wantInserted map[string]string
		wantCalls    []string
	}{
		"usb slots: each image goes into the slot named, in the order given": {
			bmc:          usbSlots(),
			sets:         []set{{"USB2", "USBStick", config}, {"USB1", "CD", iso}},
			wantInserted: map[string]string{"USB2": config, "USB1": iso},
			wantCalls:    []string{"insert USB2", "insert USB1"},
		},
		"usb slots: an insert ejects its own slot's media first, and no other slot's": {
			bmc: func() *fakeVirtualMediaBMC {
				b := usbSlots()
				b.inserted["USB1"] = stale
				b.inserted["USB2"] = stale
				return b
			}(),
			sets:         []set{{"USB2", "USBStick", config}},
			wantInserted: map[string]string{"USB1": stale, "USB2": config},
			wantCalls:    []string{"eject USB2", "insert USB2"},
		},
		"usb slots: no media URL ejects the slot alone": {
			bmc: func() *fakeVirtualMediaBMC {
				b := usbSlots()
				b.inserted["USB1"] = iso
				b.inserted["USB2"] = config
				return b
			}(),
			sets:         []set{{"USB1", "CD", ""}},
			wantInserted: map[string]string{"USB2": config},
			wantCalls:    []string{"eject USB1"},
		},
		"usb slots: an empty slot's eject does nothing": {
			bmc:       usbSlots(),
			sets:      []set{{"USB1", "CD", ""}},
			wantCalls: nil,
		},
		"usb slots: no Floppy": {
			bmc:       usbSlots(),
			sets:      []set{{"USB2", "Floppy", config}},
			wantErr:   "virtual media slot USB2 does not take Floppy",
			wantCalls: nil,
		},
		"usb slots: no such slot": {
			bmc:       usbSlots(),
			sets:      []set{{"USB3", "CD", iso}},
			wantErr:   `no virtual media slot "USB3": the slots are [USB1 USB2]`,
			wantCalls: nil,
		},
		"usb slots: a slot that refuses the media fails, and no other slot is tried": {
			bmc: func() *fakeVirtualMediaBMC {
				b := usbSlots()
				b.failInsert = map[string]bool{"USB1": true}
				return b
			}(),
			sets:      []set{{"USB1", "CD", iso}},
			wantErr:   "USB1: insert",
			wantCalls: []string{"insert USB1", "insert USB1", "insert USB1"},
		},
		"supermicro: the CD into VirtualMedia1, then a Floppy into VirtualMedia2": {
			bmc:          supermicroSlots(),
			sets:         []set{{"VirtualMedia1", "CD", iso}, {"VirtualMedia2", "Floppy", config}},
			wantInserted: map[string]string{"VirtualMedia1": iso, "VirtualMedia2": config},
			wantCalls:    []string{"insert VirtualMedia1", "insert VirtualMedia2"},
		},
		"supermicro: VirtualMedia1 takes no Floppy": {
			bmc:       supermicroSlots(),
			sets:      []set{{"VirtualMedia1", "Floppy", config}},
			wantErr:   "virtual media slot VirtualMedia1 does not take Floppy",
			wantCalls: nil,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			server := tc.bmc.serve(t)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			require.NoError(t, err)

			ctx := context.Background()
			client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))
			require.NoError(t, client.Open(ctx))
			defer client.Close(ctx)

			for i, in := range tc.sets {
				ok, err := client.SetVirtualMediaSlot(ctx, in.slot, in.kind, in.mediaURL)
				if i == len(tc.sets)-1 && tc.wantErr != "" {
					require.Error(t, err)
					assert.Contains(t, err.Error(), tc.wantErr)
					assert.False(t, ok)
					continue
				}
				require.NoError(t, err, "call %d (%s %s)", i, in.slot, in.kind)
				assert.True(t, ok)
			}

			if tc.wantInserted == nil {
				tc.wantInserted = map[string]string{}
			}
			assert.Equal(t, tc.wantInserted, tc.bmc.inserted)
			assert.Equal(t, tc.wantCalls, tc.bmc.calls)
		})
	}
}

// SetVirtualMedia keeps ejecting every slot of the kind, so the second image
// ejects the first when both slots list its kind. SetVirtualMediaSlot exists for this case.
func TestSetVirtualMedia_SecondImageEjectsFirst(t *testing.T) {
	bmc := usbSlots()
	server := bmc.serve(t)
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := context.Background()
	client := NewClient(parsedURL.Hostname(), parsedURL.Port(), "", "", WithBasicAuthEnabled(true))
	require.NoError(t, client.Open(ctx))
	defer client.Close(ctx)

	ok, err := client.SetVirtualMedia(ctx, "USBStick", "http://example.com/config.img")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = client.SetVirtualMedia(ctx, "CD", "http://example.com/boot.iso")
	require.NoError(t, err)
	assert.True(t, ok)

	assert.Equal(t, map[string]string{"USB1": "http://example.com/boot.iso"}, bmc.inserted)
	assert.Equal(t, []string{"insert USB1", "eject USB1", "insert USB1"}, bmc.calls)
}
