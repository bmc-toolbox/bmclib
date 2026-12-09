package bmclib

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jacobweinstock/registrar"
	"gopkg.in/go-playground/assert.v1"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	"github.com/bmc-toolbox/bmclib/v2/logging"
)

func TestBMC(t *testing.T) {
	t.Skip("needs ipmitool and real ipmi server")
	host := "127.0.0.1"
	user := "admin"
	pass := "admin"

	log := logging.DefaultLogger()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl := NewClient(host, user, pass, WithLogger(log), WithPerProviderTimeout(5*time.Second))
	if err := cl.Open(ctx); err != nil {
		t.Logf("%+v", cl.GetMetadata())
		t.Fatal(err)
	}
	defer cl.Close(ctx)
	t.Logf("metadata for Open: %+v", cl.GetMetadata())

	cl.Registry.Drivers = cl.Registry.PreferDriver("non-existent")
	state, err := cl.GetPowerState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(state)
	t.Logf("metadata for GetPowerState: %+v", cl.GetMetadata())

	cl.Registry.Drivers = cl.Registry.PreferDriver("ipmitool")
	state, err = cl.PreferProvider("gofish").GetPowerState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(state)
	t.Logf("metadata for GetPowerState: %+v", cl.GetMetadata())

	users, err := cl.ReadUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(users)
	t.Logf("metadata for ReadUsers: %+v", cl.GetMetadata())

	t.Fatal()
}

func TestWithRedfishVersionsNotCompatible(t *testing.T) {
	host := "127.0.0.1"
	user := "ADMIN"
	pass := "ADMIN"

	tests := []struct {
		name     string
		versions []string
	}{
		{
			"no versions",
			[]string{},
		},
		{
			"with versions",
			[]string{"1.2.3", "4.5.6"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl := NewClient(host, user, pass, WithRedfishVersionsNotCompatible(tt.versions))
			assert.Equal(t, tt.versions, cl.providerConfig.gofish.VersionsNotCompatible)
		})
	}
}

func TestWithRedfishBasicAuth(t *testing.T) {
	host := "127.0.0.1"
	user := "ADMIN"
	pass := "ADMIN"

	tests := []struct {
		name    string
		enabled bool
	}{
		{
			"disabled",
			false,
		},
		{
			"enabled",
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opts []Option
			if tt.enabled {
				opts = append(opts, WithRedfishUseBasicAuth(true))
			}

			cl := NewClient(host, user, pass, opts...)
			assert.Equal(t, tt.enabled, cl.providerConfig.gofish.UseBasicAuth)
		})
	}
}

func TestWithDellRedfishEtagMatchDisabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		cl := NewClient("127.0.0.1", "ADMIN", "ADMIN", WithDellRedfishEtagMatchDisabled(disabled))
		assert.Equal(t, disabled, cl.providerConfig.dell.DisableEtagMatch)
		// the redfish provider is not affected
		assert.Equal(t, false, cl.providerConfig.gofish.DisableEtagMatch)
	}

	// ETag matching is on by default
	cl := NewClient("127.0.0.1", "ADMIN", "ADMIN")
	assert.Equal(t, false, cl.providerConfig.dell.DisableEtagMatch)
}

func TestWithSupermicroEtagMatchDisabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		cl := NewClient("127.0.0.1", "ADMIN", "ADMIN", WithSupermicroEtagMatchDisabled(disabled))
		assert.Equal(t, disabled, cl.providerConfig.supermicro.DisableEtagMatch)
		// the redfish provider is not affected
		assert.Equal(t, false, cl.providerConfig.gofish.DisableEtagMatch)
	}

	// ETag matching is on by default
	cl := NewClient("127.0.0.1", "ADMIN", "ADMIN")
	assert.Equal(t, false, cl.providerConfig.supermicro.DisableEtagMatch)
}

func TestWithLenovoEtagMatchDisabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		cl := NewClient("127.0.0.1", "ADMIN", "ADMIN", WithLenovoEtagMatchDisabled(disabled))
		assert.Equal(t, disabled, cl.providerConfig.lenovo.DisableEtagMatch)
		// the redfish provider is not affected
		assert.Equal(t, false, cl.providerConfig.gofish.DisableEtagMatch)
	}

	// ETag matching is on by default
	cl := NewClient("127.0.0.1", "ADMIN", "ADMIN")
	assert.Equal(t, false, cl.providerConfig.lenovo.DisableEtagMatch)
}

func TestWithConnectionTimeout(t *testing.T) {
	host := "127.0.0.1"
	user := "ADMIN"
	pass := "ADMIN"

	tests := []struct {
		name    string
		timeout time.Duration
	}{
		{
			"no connection timeout",
			0,
		},
		{
			"with timeout",
			5 * time.Second,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl := NewClient(host, user, pass, WithPerProviderTimeout(tt.timeout))
			assert.Equal(t, tt.timeout, cl.perProviderTimeout(nil))
		})
	}
}

func TestDefaultTimeout(t *testing.T) {
	tests := map[string]struct {
		ctx  context.Context
		want func(n int) time.Duration
	}{
		"no per provider timeout": {
			ctx:  context.Background(),
			want: func(_ int) time.Duration { return 30 * time.Second },
		},
		"with per provider timeout": {
			ctx: func() context.Context {
				c, d := context.WithTimeout(context.Background(), 5*time.Second)
				defer d()
				return c
			}(),
			want: func(n int) time.Duration {
				v := (4999 * time.Millisecond / time.Duration(n))
				return v.Round(time.Millisecond)
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c := NewClient("", "", "")
			got := c.defaultTimeout(tt.ctx)
			if !equalWithinErrorMargin(got.Round(time.Millisecond), tt.want(len(c.Registry.Drivers))) {
				diff := cmp.Diff(got.Round(time.Millisecond), tt.want(len(c.Registry.Drivers)))
				t.Errorf("unexpected timeout (-want +got):\n%s", diff)
			}
		})
	}
}

func equalWithinErrorMargin(a, b time.Duration) bool {
	return (a - b) < 10*time.Millisecond
}

type testProvider struct {
	PName        string
	Powerstate   string
	BootdeviceOK bool
	Err          error
}

func (t *testProvider) Name() string {
	if t.PName != "" {
		return t.PName
	}
	return "tester"
}

func (t *testProvider) Open(_ context.Context) error {
	return t.Err
}

func (t *testProvider) Close(_ context.Context) error {
	return t.Err
}

func (t *testProvider) PowerStateGet(_ context.Context) (string, error) {
	return t.Powerstate, t.Err
}

func (t *testProvider) PowerSet(ctx context.Context, state string) error {
	return t.Err
}

func (t *testProvider) BootDeviceSet(ctx context.Context, bootDevice string, setPersistent, efiBoot bool) (ok bool, err error) {
	return t.BootdeviceOK, t.Err
}

func registryNames(r []*registrar.Driver) []string {
	names := make([]string, 0, len(r))
	for _, d := range r {
		names = append(names, d.Name)
	}
	return names
}

func TestOpenFiltered(t *testing.T) {
	registry := registrar.NewRegistry()
	registry.Register("tester1", "tester1", nil, nil, &testProvider{PName: "tester1"})
	registry.Register("tester2", "tester2", nil, nil, &testProvider{PName: "tester2"})
	registry.Register("tester3", "tester3", nil, nil, &testProvider{PName: "tester3"})
	cl := NewClient("", "", "", WithRegistry(registry))
	if err := cl.PreferProvider("tester3").Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer cl.Close(context.Background())
	want := []string{"tester3", "tester1", "tester2"}
	if diff := cmp.Diff(cl.GetMetadata().ProvidersAttempted, want); diff != "" {
		t.Errorf("diff: %s", diff)
	}
	want = []string{"tester1", "tester2", "tester3"}
	if diff := cmp.Diff(registryNames(cl.Registry.Drivers), want); diff != "" {
		t.Errorf("diff: %s", diff)
	}
}

func TestWithSecureTLSRedfishProviders(t *testing.T) {
	// A request reaches the server only after a completed TLS handshake. httptest's
	// certificate is not in the system roots, so with WithSecureTLS(nil) no request may arrive,
	// whereas WithSecureTLS(serverCA) must trust the server's certificate.
	tests := map[string]func(port string) Option{
		"gofish":     WithRedfishPort,
		"lenovo":     WithLenovoPort,
		"supermicro": func(port string) Option { return func(c *Client) { c.providerConfig.supermicro.Port = port } },
	}
	modes := []struct {
		name         string
		withTLS      func(server *httptest.Server) Option
		expectReject bool
	}{
		{
			name:    "insecure",
			withTLS: func(*httptest.Server) Option { return nil },
		},
		{
			name:         "secure_untrusted",
			withTLS:      func(*httptest.Server) Option { return WithSecureTLS(nil) },
			expectReject: true,
		},
		{
			name: "secure_trusted_ca",
			withTLS: func(server *httptest.Server) Option {
				pool := x509.NewCertPool()
				pool.AddCert(server.Certificate())
				return WithSecureTLS(pool)
			},
		},
	}
	for provider, withPort := range tests {
		for _, mode := range modes {
			t.Run(fmt.Sprintf("%s/%s", provider, mode.name), func(t *testing.T) {
				var requests atomic.Int32
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					requests.Add(1)
					w.WriteHeader(http.StatusNotFound)
				}))
				defer server.Close()

				u, err := url.Parse(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				opts := []Option{withPort(u.Port())}
				if tlsOpt := mode.withTLS(server); tlsOpt != nil {
					opts = append(opts, tlsOpt)
				}
				cl := NewClient(u.Hostname(), "", "", opts...)
				cl.Registry.Drivers = cl.Registry.For(provider)

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				err = cl.Open(ctx)

				if !mode.expectReject {
					// Open fails on the 404s, but only after the handshake.
					if requests.Load() == 0 {
						t.Fatalf("expected the handshake to complete (%s), Open error: %v", mode.name, err)
					}
					return
				}
				if requests.Load() != 0 {
					t.Fatalf("%d request(s) completed against an untrusted certificate with WithSecureTLS", requests.Load())
				}
				if err == nil || !strings.Contains(err.Error(), "certificate") {
					t.Fatalf("want a certificate error, got %v", err)
				}
			})
		}
	}
}

func TestGetNormalizedPowerState(t *testing.T) {
	testCases := map[string]struct {
		providers      []*testProvider
		want           bmc.PowerState
		wantSuccessful string
		wantErr        bool
	}{
		"redfish powering off": {
			providers:      []*testProvider{{PName: "redfish", Powerstate: "PoweringOff"}},
			want:           bmc.PowerStatePoweringOff,
			wantSuccessful: "redfish",
		},
		"ipmitool with warning": {
			providers:      []*testProvider{{PName: "ipmitool", Powerstate: "Unable to Get Channel Cipher Suites\nChassis Power is on\n"}},
			want:           bmc.PowerStateOn,
			wantSuccessful: "ipmitool",
		},
		"unknown falls back to next provider": {
			providers:      []*testProvider{{PName: "redfish", Powerstate: ""}, {PName: "ipmitool", Powerstate: "Chassis Power is off"}},
			want:           bmc.PowerStateOff,
			wantSuccessful: "ipmitool",
		},
		"unrecognized": {
			providers: []*testProvider{{PName: "homeassistant", Powerstate: "unavailable"}},
			want:      bmc.PowerStateUnknown,
			wantErr:   true,
		},
		"provider error": {
			providers: []*testProvider{{PName: "redfish", Err: errors.New("boom")}},
			want:      bmc.PowerStateUnknown,
			wantErr:   true,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			registry := registrar.NewRegistry()
			for _, p := range tc.providers {
				registry.Register(p.PName, p.PName, nil, nil, p)
			}
			cl := NewClient("", "", "", WithRegistry(registry))

			got, err := cl.GetNormalizedPowerState(context.Background())
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatal(diff)
			}
			if diff := cmp.Diff(tc.wantSuccessful, cl.GetMetadata().SuccessfulProvider); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}
