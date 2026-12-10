package supermicro

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithEtagMatchDisabled(t *testing.T) {
	const (
		managerPath         = "/redfish/v1/Managers/1"
		networkProtocolPath = managerPath + "/NetworkProtocol"
		etag                = `W/"7d1a"`
	)

	testCases := []struct {
		name string
		opts []Option
		want string
	}{
		{name: "default sends the resource ETag", want: etag},
		{name: "explicitly enabled sends the resource ETag", opts: []Option{WithEtagMatchDisabled(false)}, want: etag},
		{name: "disabled sends no If-Match", opts: []Option{WithEtagMatchDisabled(true)}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var ifMatch []string

			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Auth-Token", "token")
				w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
				w.WriteHeader(http.StatusCreated)
			})
			mux.HandleFunc("/redfish/v1/", endpointFunc(t, "serviceroot.json"))
			mux.HandleFunc("/redfish/v1/Managers", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"@odata.id":"/redfish/v1/Managers","Members":[{"@odata.id":"` + managerPath + `"}]}`))
			})
			mux.HandleFunc(managerPath, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"@odata.id":"` + managerPath + `","Id":"1","NetworkProtocol":{"@odata.id":"` + networkProtocolPath + `"}}`))
			})
			mux.HandleFunc(networkProtocolPath, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodGet:
					w.Header().Set("ETag", etag)
					_, _ = w.Write([]byte(`{"@odata.id":"` + networkProtocolPath + `","Id":"NetworkProtocol","NTP":{"ProtocolEnabled":true,"NTPServers":[]}}`))
				case http.MethodPatch:
					ifMatch = append(ifMatch, r.Header.Get("If-Match"))
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			require.NoError(t, err)

			opts := append([]Option{WithPort(parsedURL.Port())}, tc.opts...)
			client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), opts...)

			// the redfish session is opened the way Open does it, without the web UI login
			ctx := context.Background()
			require.NoError(t, client.serviceClient.redfishSession(ctx))
			defer func() { _ = client.serviceClient.redfish.Close(ctx) }()

			require.NoError(t, client.SetManagerNTPServers(ctx, []string{"10.0.0.1"}))
			require.Len(t, ifMatch, 1)
			assert.Equal(t, tc.want, ifMatch[0])
		})
	}
}
