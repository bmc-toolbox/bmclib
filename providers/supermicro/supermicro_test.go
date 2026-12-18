package supermicro

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bmc-toolbox/bmclib/v2/internal/httpclient"
	"github.com/bmc-toolbox/bmclib/v2/internal/redfishwrapper"
)

const (
	fixturesDir = "./fixtures"
)

func TestParseToken(t *testing.T) {
	testcases := []struct {
		name        string
		body        []byte
		expectToken string
	}{
		{
			"token with key type 1 found",
			[]byte(`<script>SmcCsrfInsert ("CSRF-TOKEN", "A0v9gild518yF36XZ6jqNZNsOUrHiEpkvM+QHKKVTFw");/*SmcCsrfInsert ("CSRF_TOKEN", "A0v9gild518yF36XZ6jqNZNsOUrHiEpkvM+QHKKVTFw");*/</script></body>`),
			"A0v9gild518yF36XZ6jqNZNsOUrHiEpkvM+QHKKVTFw",
		},
		{
			"token with key type 2 found",
			[]byte(`                </td>
            </tr>
        </table>
        </div>
    <script>SmcCsrfInsert ("CSRF_TOKEN", "Te6xHPx3NDhDmL4T21cZ/tXWbzatZQ3JHbQUCF5Hkns");</script></body>
</html>
`),
			"Te6xHPx3NDhDmL4T21cZ/tXWbzatZQ3JHbQUCF5Hkns",
		},
		{
			"token with key type 3 found",
			[]byte(`</script>
			<CSRF_TOKEN>
			<input type="hidden" name="initName" id="initName"/>
			<div id="refreshTag"></div>
			<script>SmcCsrfInsert ("CSRF_TOKEN", "fYQ/Xhd1AvA+kP/bM/tO5mhOzv4eM5evCOH/YSuBN70");</script></body>
			</html>`),
			"fYQ/Xhd1AvA+kP/bM/tO5mhOzv4eM5evCOH/YSuBN70",
		},
		{
			"token with key type 4 found",
			[]byte(`<script>SmcCsrfInsert ("CSRF_TOKEN", "RYjdEjWIhU+PCRFMBP2ZRPPePcQ4n3dM3s+rCgTnBBU");</script></body>`),
			"RYjdEjWIhU+PCRFMBP2ZRPPePcQ4n3dM3s+rCgTnBBU",
		},
		{
			"token with key type 5 found",
			[]byte(`<script>SmcCsrfInsert ("CSRF-TOKEN", "RYjdEjWIhU+PCRFMBP2ZRPPePcQ4n3dM3s+rCgTnBBU");</script></body>`),
			"RYjdEjWIhU+PCRFMBP2ZRPPePcQ4n3dM3s+rCgTnBBU",
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			gotToken := parseToken(tc.body)
			assert.Equal(t, tc.expectToken, gotToken)
		})
	}
}

func mustReadFile(t *testing.T, filename string) []byte {
	t.Helper()

	fixture := fixturesDir + "/" + filename
	fh, err := os.Open(fixture)
	if err != nil {
		log.Fatal(err)
	}

	defer fh.Close()

	b, err := io.ReadAll(fh)
	if err != nil {
		log.Fatal(err)
	}

	return b
}

var endpointFunc = func(t *testing.T, file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// expect either GET or Delete methods
		if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		_, _ = w.Write(mustReadFile(t, file))
	}
}

func TestOpen(t *testing.T) {
	type handlerFuncMap map[string]func(http.ResponseWriter, *http.Request)
	testcases := []struct {
		name           string
		errorContains  string
		user           string
		pass           string
		handlerFuncMap handlerFuncMap
	}{
		{
			"happy path",
			"",
			"foo",
			"bar",
			handlerFuncMap{
				"/": func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusOK)
				},
				"/redfish/v1/": endpointFunc(t, "serviceroot.json"),
				// first request to login
				"/cgi/login.cgi": func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, r.Method, http.MethodPost)
					assert.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))

					b, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}

					assert.Equal(t, `name=Zm9v&pwd=YmFy&check=00`, string(b))

					response := []byte(`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">
				<html xmlns="http://www.w3.org/1999/xhtml">
				<head>
					<META http-equiv="Content-Type" content="text/html; charset=utf-8">
					<META HTTP-EQUIV="Pragma" CONTENT="no_cache">
					<META NAME="ATEN International Co Ltd." CONTENT="(c) ATEN International Co Ltd. 2010">
					<title></title>
					<script language="JavaScript" type="text/javascript">
				<!--
					self.location = "../cgi/url_redirect.cgi?url_name=mainmenu";
				-->
					</script>
				</head>
				<body>
				</body>
				</html>`)
					_, _ = w.Write(response)
				},

				// second request for the csrf token
				"/cgi/url_redirect.cgi": func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, r.Method, http.MethodGet)
					assert.Equal(t, "url_name=topmenu", r.URL.RawQuery)
					_, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}

					response := []byte(`<script>SmcCsrfInsert ("CSRF-TOKEN", "A0v9gild518yF36XZ6jqNZNsOUrHiEpkvM+QHKKVTFw");/*SmcCsrfInsert ("CSRF_TOKEN", "A0v9gild518yF36XZ6jqNZNsOUrHiEpkvM+QHKKVTFw");*/</script></body>`)
					_, _ = w.Write(response)
				},
				// request for model
				"/cgi/ipmi.cgi": func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, r.Method, http.MethodPost)
					assert.Equal(t, "application/x-www-form-urlencoded; charset=UTF-8", r.Header.Get("Content-Type"))

					b, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}

					assert.Equal(t, `op=FRU_INFO.XML&r=(0,0)&_=`, string(b))

					_, _ = w.Write([]byte(`<IPMI>
					<FRU_INFO>
					  <BOARD MFC_NAME="SMC" PART_NUM="X11SCM-F" PROD_NAME="TestProduct" SERIAL_NUM="789012345" />
					</FRU_INFO>
				  </IPMI>`))
				},
			},
		},
		{
			"login error",
			"failed to login",
			"foo",
			"bar",
			handlerFuncMap{
				"/cgi/login.cgi": func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, r.Method, http.MethodPost)
					assert.Equal(t, r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
					response := []byte(`barf`)
					w.WriteHeader(401)
					_, _ = w.Write(response)
				},
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			for endpoint, handler := range tc.handlerFuncMap {
				mux.HandleFunc(endpoint, handler)
			}

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			server.Config.ErrorLog = log.New(os.Stdout, "foo", 3)
			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}

			client := NewClient(parsedURL.Hostname(), tc.user, tc.pass, logr.Discard(), WithPort(parsedURL.Port()))
			client.serviceClient.redfish = redfishwrapper.NewClient(
				parsedURL.Hostname(),
				parsedURL.Port(),
				tc.user,
				tc.pass,
				redfishwrapper.WithHTTPClient(client.serviceClient.client),
			)

			err = client.Open(context.Background())
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)

				return
			}

			assert.Nil(t, err)
		})
	}
}

func TestClose(t *testing.T) {
	testcases := []struct {
		name          string
		errorContains string
		user          string
		pass          string
		endpoint      string
		handler       func(http.ResponseWriter, *http.Request)
	}{
		{
			"happy path",
			"",
			"foo",
			"bar",
			"/cgi/logout.cgi",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, r.Method, http.MethodGet)

				_, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}

				w.WriteHeader(200)
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(tc.endpoint, tc.handler)

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}

			client := NewClient(parsedURL.Hostname(), tc.user, tc.pass, logr.Discard(), WithPort(parsedURL.Port()))
			err = client.Close(context.Background())
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)

				return
			}

			assert.Nil(t, err)
			assert.Nil(t, client.serviceClient.redfish)
		})
	}
}

func TestInitScreenPreview(t *testing.T) {
	testcases := []struct {
		name          string
		errorContains string
		endpoint      string
		handler       func(http.ResponseWriter, *http.Request)
	}{
		{
			"happy path",
			"",
			"/cgi/op.cgi",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, r.Method, http.MethodPost)
				assert.Equal(t, r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")

				b, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}

				assert.Equal(t, `op=sys_preview&_=`, string(b))

				_, _ = w.Write([]byte(`<?xml version="1.0" ?>
				<IPMI>
				</IPMI>`))
			},
		},
		{
			"error returned",
			"400",
			"/cgi/op.cgi",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(400)
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(tc.endpoint, tc.handler)

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}

			client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), WithPort(parsedURL.Port()))
			err = client.initScreenPreview(context.Background())
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)
				return
			}

			assert.Nil(t, err)
		})
	}
}

func TestFetchScreenPreview(t *testing.T) {
	testcases := []struct {
		name          string
		expectImage   []byte
		errorContains string
		endpoint      string
		handler       func(http.ResponseWriter, *http.Request)
	}{
		{
			"happy path",
			[]byte(`fake image is fake`),
			"",
			"/cgi/url_redirect.cgi",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, r.Method, http.MethodGet)
				assert.Equal(t, r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
				assert.Equal(t, "url_name=Snapshot&url_type=img", r.URL.RawQuery)

				_, _ = w.Write([]byte(`fake image is fake`))
			},
		},
		{
			"error returned",
			nil,
			"400",
			"/cgi/url_redirect.cgi",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(400)
			},
		},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(tc.endpoint, tc.handler)

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			parsedURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}

			client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), WithPort(parsedURL.Port()))

			image, err := client.fetchScreenPreview(context.Background())
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)
				return
			}

			assert.Nil(t, err)
			assert.Equal(t, tc.expectImage, image)
		})
	}
}

type trackingRoundTripper struct {
	base           http.RoundTripper
	cgiRequests    atomic.Int32
	redfishRequest atomic.Int32
}

func (tr *trackingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.Path, "/redfish/") {
		tr.redfishRequest.Add(1)
	} else if strings.HasPrefix(req.URL.Path, "/cgi/") {
		tr.cgiRequests.Add(1)
	}
	return tr.base.RoundTrip(req)
}

func newMockSupermicroServer(t *testing.T, tlsConfig *tls.Config) (*httptest.Server, *atomic.Int32, *atomic.Bool) {
	t.Helper()

	var requests atomic.Int32
	var sawSIDCookie atomic.Bool

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		endpointFunc(t, "serviceroot.json")(w, r)
	})
	mux.HandleFunc("/cgi/login.cgi", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test-sid", Path: "/"})
		_, _ = w.Write([]byte(`<html><script>self.location = "../cgi/url_redirect.cgi?url_name=mainmenu";</script></html>`))
	})
	mux.HandleFunc("/cgi/url_redirect.cgi", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if cookie, err := r.Cookie("SID"); err == nil && cookie.Value == "test-sid" {
			sawSIDCookie.Store(true)
		}
		_, _ = w.Write([]byte(`<script>SmcCsrfInsert ("CSRF-TOKEN", "test-csrf");</script>`))
	})
	mux.HandleFunc("/cgi/ipmi.cgi", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`<IPMI><FRU_INFO><BOARD MFC_NAME="SMC" PART_NUM="X11SCM-F" PROD_NAME="TestProduct" SERIAL_NUM="789012345" /></FRU_INFO></IPMI>`))
	})
	mux.HandleFunc("/cgi/logout.cgi", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	})

	server := httptest.NewUnstartedServer(mux)
	server.TLS = tlsConfig
	server.StartTLS()
	t.Cleanup(server.Close)

	return server, &requests, &sawSIDCookie
}

func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "untrusted"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestNewClientWithHttpClientAndTLS(t *testing.T) {
	tests := map[string]struct {
		opts    func(s *httptest.Server, ca *x509.CertPool) []Option
		wantErr bool
	}{
		"WithHttpClient secure untrusted rejects cert": {
			opts: func(_ *httptest.Server, _ *x509.CertPool) []Option {
				return []Option{WithHttpClient(httpclient.Build(httpclient.SecureTLSOption(nil)))}
			},
			wantErr: true,
		},
		"WithHttpClient secure trusted CA connects": {
			opts: func(_ *httptest.Server, ca *x509.CertPool) []Option {
				return []Option{WithHttpClient(httpclient.Build(httpclient.SecureTLSOption(ca)))}
			},
		},
		"WithHttpClient insecure plus WithSecureTLS rejects cert": {
			opts: func(_ *httptest.Server, _ *x509.CertPool) []Option {
				return []Option{
					WithHttpClient(httpclient.Build()),
					WithSecureTLS(nil),
				}
			},
			wantErr: true,
		},
		"WithHttpClient nil TLSClientConfig plus WithSecureTLS trusts CA": {
			opts: func(_ *httptest.Server, ca *x509.CertPool) []Option {
				return []Option{
					WithHttpClient(&http.Client{Transport: &http.Transport{}}),
					WithSecureTLS(ca),
				}
			},
		},
		"WithSecureTLS untrusted without WithHttpClient rejects cert": {
			opts: func(_ *httptest.Server, _ *x509.CertPool) []Option {
				return []Option{WithSecureTLS(nil)}
			},
			wantErr: true,
		},
		"WithSecureTLS trusted CA without WithHttpClient connects": {
			opts: func(_ *httptest.Server, ca *x509.CertPool) []Option {
				return []Option{WithSecureTLS(ca)}
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s, requests, sawSIDCookie := newMockSupermicroServer(t, nil)
			ca := x509.NewCertPool()
			ca.AddCert(s.Certificate())

			parsedURL, err := url.Parse(s.URL)
			require.NoError(t, err)

			opts := append([]Option{WithPort(parsedURL.Port())}, tc.opts(s, ca)...)
			client := NewClient(parsedURL.Hostname(), "foo", "bar", logr.Discard(), opts...)

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			err = client.Open(ctx)
			if tc.wantErr {
				assert.ErrorContains(t, err, "certificate")
				assert.Zero(t, requests.Load(), "a request completed against an untrusted certificate")
				return
			}

			require.NoError(t, err)
			assert.NotZero(t, requests.Load())
			assert.True(t, sawSIDCookie.Load(), "expected SID session cookie to be sent on follow-up requests")
			require.NoError(t, client.Close(ctx))
		})
	}
}

func TestWithHttpClientCustomTransportAndNilJar(t *testing.T) {
	server, _, sawSIDCookie := newMockSupermicroServer(t, nil)
	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	rt := &trackingRoundTripper{base: server.Client().Transport}
	customClient := &http.Client{Transport: rt}

	client := NewClient(
		parsedURL.Hostname(),
		"foo",
		"bar",
		logr.Discard(),
		WithPort(parsedURL.Port()),
		WithHttpClient(customClient),
	)

	// Caller's *http.Client must not be mutated when a jar is provisioned.
	assert.Nil(t, customClient.Jar)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	require.NoError(t, client.Open(ctx))
	assert.NotZero(t, rt.cgiRequests.Load(), "expected CGI requests to use custom HTTP client")
	assert.NotZero(t, rt.redfishRequest.Load(), "expected Redfish requests to use custom HTTP client")
	assert.True(t, sawSIDCookie.Load(), "expected SID session cookie to be persisted when caller provided nil Jar")
	require.NoError(t, client.Close(ctx))
}

func TestWithHttpClientRedfishVerifiesTLS(t *testing.T) {
	// Verify that the Redfish session created during Open honors the TLS config on
	// the HTTP client passed via WithHttpClient (as bmclib.NewClient does).
	// After the CGI endpoints succeed, swap the server's TLS certificate to an
	// untrusted one before the Redfish handshake; Open must fail with a certificate error.
	untrusted := selfSignedCert(t)
	var swapped atomic.Bool

	var redfishRequests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi/login.cgi", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test-sid", Path: "/"})
		_, _ = w.Write([]byte(`<html><script>self.location = "../cgi/url_redirect.cgi?url_name=mainmenu";</script></html>`))
	})
	mux.HandleFunc("/cgi/url_redirect.cgi", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<script>SmcCsrfInsert ("CSRF-TOKEN", "test-csrf");</script>`))
	})
	mux.HandleFunc("/cgi/ipmi.cgi", func(w http.ResponseWriter, _ *http.Request) {
		swapped.Store(true)
		_, _ = w.Write([]byte(`<IPMI><FRU_INFO><BOARD MFC_NAME="SMC" PART_NUM="X11SCM-F" PROD_NAME="TestProduct" SERIAL_NUM="789012345" /></FRU_INFO></IPMI>`))
	})
	mux.HandleFunc("/cgi/logout.cgi", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		redfishRequests.Add(1)
		endpointFunc(t, "serviceroot.json")(w, r)
	})

	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			if swapped.Load() {
				return &tls.Config{Certificates: []tls.Certificate{untrusted}}, nil
			}
			return nil, nil
		},
	}
	server.StartTLS()
	defer server.Close()

	parsedURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	serverCA := x509.NewCertPool()
	serverCA.AddCert(server.Certificate())
	httpClient := httpclient.Build(httpclient.SecureTLSOption(serverCA))

	client := NewClient(
		parsedURL.Hostname(),
		"foo",
		"bar",
		logr.Discard(),
		WithPort(parsedURL.Port()),
		WithHttpClient(httpClient),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = client.Open(ctx)
	assert.ErrorContains(t, err, "certificate")
	assert.Zero(t, redfishRequests.Load(), "Redfish request completed against an untrusted certificate")
}
