// Package supermicro implements a bmclib provider for Supermicro BMCs.
package supermicro

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bmc-toolbox/common"
	"github.com/stmcginnis/gofish/schemas"
	"golang.org/x/net/publicsuffix"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	"github.com/bmc-toolbox/bmclib/v2/constants"
	"github.com/bmc-toolbox/bmclib/v2/internal/httpclient"
	"github.com/bmc-toolbox/bmclib/v2/internal/redfishwrapper"
	"github.com/bmc-toolbox/bmclib/v2/internal/sum"
	"github.com/bmc-toolbox/bmclib/v2/providers"

	"github.com/go-logr/logr"
	"github.com/jacobweinstock/registrar"
	"github.com/pkg/errors"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

const (
	// ProviderName for the provider Supermicro implementation
	ProviderName = "supermicro"
	// ProviderProtocol for the provider supermicro implementation
	ProviderProtocol = "vendorapi"
)

// Features implemented
var Features = registrar.Features{
	providers.FeatureScreenshot,
	providers.FeatureMountFloppyImage,
	providers.FeatureUnmountFloppyImage,
	providers.FeatureFirmwareUpload,
	providers.FeatureFirmwareInstallUploaded,
	providers.FeatureFirmwareTaskStatus,
	providers.FeatureFirmwareInstallSteps,
	providers.FeatureInventoryRead,
	providers.FeaturePowerSet,
	providers.FeaturePowerState,
	providers.FeatureBmcReset,
	providers.FeatureGetBiosConfiguration,
	providers.FeatureSetBiosConfiguration,
	providers.FeatureSetBiosConfigurationFromFile,
	providers.FeatureResetBiosConfiguration,
	providers.FeatureBootProgress,
	providers.FeatureGetSecureBoot,
	providers.FeatureSetSecureBoot,
	providers.FeatureResetSecureBootKeys,
	providers.FeatureResetSecureBootDatabaseKeys,
	providers.FeatureImportSecureBootCertificate,
	providers.FeatureSetHTTPBootURI,
	providers.FeatureSetNetworkBootEnabled,
	providers.FeatureGetChassisPowerMetrics,
	providers.FeatureSetChassisPowerCap,
	providers.FeatureGetChassisFanSpeeds,
	providers.FeatureGetChassisTemperatures,
	providers.FeatureGetManagerHTTPSCertificates,
	providers.FeatureGenerateManagerHTTPSCSR,
	providers.FeatureReplaceManagerHTTPSCertificate,
	providers.FeatureGetTasks,
	providers.FeatureGetJobs,
	providers.FeatureGetManagerEthernetInterfaces,
	providers.FeatureGetManagerNetworkProtocol,
	providers.FeatureSetManagerNetworkService,
	providers.FeatureSetManagerNTPServers,
	providers.FeatureUpdateManagerEthernetInterface,
	providers.FeatureGetManagerSerialInterfaces,
	providers.FeatureUpdateManagerSerialInterface,
}

// supports
//
// product: SYS-5019C-MR, baseboard part number: X11SCM-F
//   - screen capture
//   - bios firmware install
//   - bmc firmware install
//
// product: SYS-510T-MR, baseboard part number: X12STH-SYS, X12SPO-NTF
//   - screen capture
//   - floppy image mount
// product: 6029P-E1CR12L, baseboard part number: X11DPH-T
// . - screen capture
//   - bios firmware install
//   - bmc firmware install
//   - floppy image mount

// Config holds the optional configuration values for a Supermicro client.
type Config struct {
	HttpClient           *http.Client //nolint:revive // exported field kept for backwards compatibility
	Port                 string
	httpClientSetupFuncs []func(*http.Client)
	// DisableEtagMatch stops the resource ETag from being sent in the If-Match header of
	// requests that change a resource.
	DisableEtagMatch bool
}

// Option for setting optional Client values
type Option func(*Config)

// WithHttpClient sets the http client used for the connection.
func WithHttpClient(httpClient *http.Client) Option { //nolint:revive // exported option kept for backwards compatibility
	return func(c *Config) {
		c.HttpClient = httpClient
	}
}

// WithSecureTLS returns an option that enables secure TLS with an optional cert pool.
func WithSecureTLS(rootCAs *x509.CertPool) Option {
	return func(c *Config) {
		c.httpClientSetupFuncs = append(c.httpClientSetupFuncs, httpclient.SecureTLSOption(rootCAs))
	}
}

// WithEtagMatchDisabled stops the resource ETag from being sent in the If-Match header of
// requests that change a resource, for firmware that rejects or mishandles the header.
func WithEtagMatchDisabled(d bool) Option {
	return func(c *Config) {
		c.DisableEtagMatch = d
	}
}

// WithPort sets the port used for the connection.
func WithPort(port string) Option {
	return func(c *Config) {
		c.Port = port
	}
}

// compile-time assertions that the provider implements these interfaces.
var (
	_ bmc.BiosConfigurationGetter         = (*Client)(nil)
	_ bmc.BiosConfigurationSetter         = (*Client)(nil)
	_ bmc.BiosConfigurationFileSetter     = (*Client)(nil)
	_ bmc.HTTPBootURISetter               = (*Client)(nil)
	_ bmc.NetworkBootEnabledSetter        = (*Client)(nil)
	_ bmc.ManagerEthernetInterfaceUpdater = (*Client)(nil)
	_ bmc.ManagerSerialInterfacesGetter   = (*Client)(nil)
	_ bmc.ManagerSerialInterfaceUpdater   = (*Client)(nil)
)

// Client is a Supermicro BMC connection.
type Client struct {
	serviceClient *serviceClient
	bmc           bmcQueryor
	log           logr.Logger
}

type bmcQueryor interface {
	firmwareInstallSteps(component string) ([]constants.FirmwareInstallStep, error)
	firmwareUpload(ctx context.Context, component string, file *os.File) (taskID string, err error)
	firmwareInstallUploaded(ctx context.Context, component, uploadTaskID string) (installTaskID string, err error)
	firmwareTaskStatus(ctx context.Context, component, taskID string) (state constants.TaskState, status string, err error)
	// query device model from the bmc
	queryDeviceModel(ctx context.Context) (model string, err error)
	// returns the device model, that was queried previously with queryDeviceModel
	deviceModel() (model string)
	supportsInstall(component string) error
	getBootProgress() (*schemas.BootProgress, error)
	bootComplete() (bool, error)
}

// NewClient returns a connection with a Supermicro client initialized.
func NewClient(host, user, pass string, log logr.Logger, opts ...Option) *Client {
	defaultConfig := &Config{
		Port: "443",
	}

	for _, opt := range opts {
		opt(defaultConfig)
	}

	httpClient := defaultConfig.HttpClient
	if httpClient == nil {
		httpClient = httpclient.Build(defaultConfig.httpClientSetupFuncs...)
	} else {
		for _, setupFunc := range defaultConfig.httpClientSetupFuncs {
			setupFunc(httpClient)
		}
		if httpClient.Jar == nil {
			// Supermicro's CGI session relies on the SID cookie stored in the jar;
			// copy the client so we don't mutate the caller's *http.Client.
			clientCopy := *httpClient
			jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
			clientCopy.Jar = jar
			httpClient = &clientCopy
		}
	}

	serviceClient := newBmcServiceClient(
		host,
		defaultConfig.Port,
		user,
		pass,
		httpClient,
	)
	serviceClient.disableEtagMatch = defaultConfig.DisableEtagMatch

	return &Client{
		serviceClient: serviceClient,
		log:           log,
	}
}

func (c *Client) login(ctx context.Context, encodeCreds bool) error {
	var user, pass string
	if encodeCreds {
		user = base64.StdEncoding.EncodeToString([]byte(c.serviceClient.user))
		pass = base64.StdEncoding.EncodeToString([]byte(c.serviceClient.pass))
	} else {
		user = c.serviceClient.user
		pass = c.serviceClient.pass
	}

	data := fmt.Sprintf(
		"name=%s&pwd=%s&check=00",
		user,
		pass,
	)

	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	body, status, err := c.serviceClient.query(ctx, "cgi/login.cgi", http.MethodPost, bytes.NewBufferString(data), headers, 0)
	if err != nil {
		return err
	}

	if status != 200 {
		return errors.Wrap(ErrUnexpectedStatusCode, strconv.Itoa(status))
	}

	// Older Supermicro boards return 200 for failed logins
	if !bytes.Contains(body, []byte(`url_redirect.cgi?url_name=mainmenu`)) &&
		!bytes.Contains(body, []byte(`url_redirect.cgi?url_name=topmenu`)) {
		return ErrUnexpectedResponse
	}

	return nil
}

// Open a connection to a Supermicro BMC using the vendor API.
func (c *Client) Open(ctx context.Context) (err error) {
	// called after a session was opened but further login dependencies failed
	closeWithError := func(ctx context.Context, err error) error {
		_ = c.Close(ctx)
		return err
	}

	// first attempt login with base64 encoded user,pass
	if err := c.login(ctx, true); err != nil {
		if !errors.Is(err, ErrUnexpectedResponse) && !errors.Is(err, ErrUnexpectedStatusCode) {
			return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, err.Error()))
		}

		// retry with plain text user, pass
		if err2 := c.login(ctx, false); err2 != nil {
			return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, err2.Error()))
		}
	}

	contentsTopMenu, status, err := c.serviceClient.query(ctx, "cgi/url_redirect.cgi?url_name=topmenu", http.MethodGet, nil, nil, 0)
	if err != nil {
		return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, err.Error()))
	}

	if status != 200 {
		return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, strconv.Itoa(status)))
	}

	// Note: older firmware version on the X11s don't use a CSRF token
	// so here theres no explicit requirement for it to be found.
	//
	// X11DPH-T 01.71.11 10/25/2019
	csrfToken := parseToken(contentsTopMenu)
	c.serviceClient.setCsrfToken(csrfToken)

	c.bmc, err = c.bmcQueryor(ctx)
	if err != nil {
		return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, err.Error()))
	}

	if err := c.serviceClient.redfishSession(ctx); err != nil {
		return closeWithError(ctx, errors.Wrap(bmclibErrs.ErrLoginFailed, err.Error()))
	}

	return nil
}

// PowerStateGet gets the power state of a BMC machine
func (c *Client) PowerStateGet(ctx context.Context) (state string, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return "", errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SystemPowerStatus(ctx)
}

// PowerSet sets the power state of a server
func (c *Client) PowerSet(ctx context.Context, state string) (ok bool, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return false, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.PowerSet(ctx, state)
}

// BmcReset power cycles the BMC
func (c *Client) BmcReset(ctx context.Context, resetType string) (ok bool, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return false, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.BMCReset(ctx, resetType)
}

// Inventory collects hardware inventory and install firmware information
func (c *Client) Inventory(ctx context.Context) (device *common.Device, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	device, err = c.serviceClient.redfish.Inventory(ctx, false)
	if err != nil {
		return device, err
	}

	populateMainboardSerial(ctx, c.serviceClient.redfish, device)

	return device, nil
}

// populateMainboardSerial fills in device.Mainboard.Serial from the Chassis
// resource's Supermicro OEM extension: Chassis.SerialNumber is the case
// serial, while the board's own serial is only available under
// Oem.Supermicro.BoardSerialNumber.
func populateMainboardSerial(ctx context.Context, rf *redfishwrapper.Client, device *common.Device) {
	if rf == nil || device == nil || device.Mainboard == nil || device.Mainboard.Serial != "" {
		return
	}

	chassis, err := rf.Chassis(ctx)
	if err != nil {
		return
	}

	for _, ch := range chassis {
		if ch.ID != device.Mainboard.PhysicalID || len(ch.OEM) == 0 {
			continue
		}

		var v struct {
			Supermicro struct{ BoardSerialNumber string }
		}
		if json.Unmarshal(ch.OEM, &v) == nil {
			device.Mainboard.Serial = v.Supermicro.BoardSerialNumber
		}

		return
	}
}

// GetBiosConfiguration return bios configuration
func (c *Client) GetBiosConfiguration(ctx context.Context) (biosConfig map[string]string, err error) {
	if c.serviceClient == nil || c.serviceClient.sum == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.sum.GetBiosConfiguration(ctx)
}

// SetBiosConfiguration set bios configuration
func (c *Client) SetBiosConfiguration(ctx context.Context, biosConfig map[string]string) (err error) {
	if c.serviceClient == nil || c.serviceClient.sum == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.sum.SetBiosConfiguration(ctx, biosConfig)
}

// SetBiosConfigurationFromFile sets the bios configuration from a raw vendor config file
func (c *Client) SetBiosConfigurationFromFile(ctx context.Context, cfg string) (err error) {
	if c.serviceClient == nil || c.serviceClient.sum == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.sum.SetBiosConfigurationFromFile(ctx, cfg)
}

// ResetBiosConfiguration sets the bios configuration back to "factory" defaults
func (c *Client) ResetBiosConfiguration(ctx context.Context) (err error) {
	if c.serviceClient == nil || c.serviceClient.sum == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.sum.ResetBiosConfiguration(ctx)
}

func (c *Client) bmcQueryor(ctx context.Context) (bmcQueryor, error) {
	x11 := newX11Client(c.serviceClient, c.log)
	x12 := newX12Client(c.serviceClient, c.log)

	var queryor bmcQueryor

	for _, bmc := range []bmcQueryor{x11, x12} {
		var err error

		// Note to maintainers: x12 lacks support for the ipmi.cgi endpoint,
		// which will lead to our graceful handling of ErrXMLAPIUnsupported below.
		_, err = bmc.queryDeviceModel(ctx)
		if err != nil {
			if errors.Is(err, ErrXMLAPIUnsupported) {
				continue
			}

			return nil, errors.Wrap(ErrModelUnknown, err.Error())
		}

		queryor = bmc
		break
	}

	if queryor == nil {
		return nil, errors.Wrap(ErrModelUnknown, "failed to setup query client")
	}

	model := strings.ToLower(queryor.deviceModel())
	if !strings.HasPrefix(model, "x12") && !strings.HasPrefix(model, "x11") {
		return nil, errors.Wrap(ErrModelUnsupported, "expected one of X11* or X12*, got:"+model)
	}

	return queryor, nil
}

func parseToken(body []byte) string {
	var key string
	if bytes.Contains(body, []byte(`CSRF-TOKEN`)) {
		key = "CSRF-TOKEN"
	}

	if bytes.Contains(body, []byte(`CSRF_TOKEN`)) {
		key = "CSRF_TOKEN"
	}

	if key == "" {
		return ""
	}

	re, err := regexp.Compile(fmt.Sprintf(`%q, "(?P<token>.*)"`, key))
	if err != nil {
		return ""
	}

	found := re.FindSubmatch(body)
	if len(found) == 0 {
		return ""
	}

	return string(found[1])
}

// Close a connection to a Supermicro BMC using the vendor API.
func (c *Client) Close(ctx context.Context) error {
	if c.serviceClient.client == nil {
		return nil
	}

	_, status, err := c.serviceClient.query(ctx, "cgi/logout.cgi", http.MethodGet, nil, nil, 0)
	if err != nil {
		return errors.Wrap(bmclibErrs.ErrLogoutFailed, err.Error())
	}

	if status != 200 {
		return errors.Wrap(bmclibErrs.ErrLogoutFailed, strconv.Itoa(status))
	}

	if c.serviceClient.redfish != nil {
		err = c.serviceClient.redfish.Close(ctx)
		if err != nil {
			return errors.Wrap(bmclibErrs.ErrLogoutFailed, err.Error())
		}

		c.serviceClient.redfish = nil
	}

	return nil
}

// Name returns the client provider name.
func (c *Client) Name() string {
	return ProviderName
}

// Screenshot captures a screenshot of the server console and returns the image bytes and file type.
func (c *Client) Screenshot(ctx context.Context) (image []byte, fileType string, err error) {
	fileType = "jpg"

	// request screen preview to be saved
	if err := c.initScreenPreview(ctx); err != nil {
		return nil, "", err
	}

	// give the bmc a few seconds to store the screen preview
	time.Sleep(2 * time.Second)

	// retrieve screen preview
	image, errFetch := c.fetchScreenPreview(ctx)
	if errFetch != nil {
		return nil, "", err
	}

	return image, fileType, nil
}

func (c *Client) fetchScreenPreview(ctx context.Context) ([]byte, error) {
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	endpoint := "cgi/url_redirect.cgi?url_name=Snapshot&url_type=img"
	body, status, err := c.serviceClient.query(ctx, endpoint, http.MethodGet, nil, headers, 0)
	if err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrScreenshot, strconv.Itoa(status))
	}

	if status != 200 {
		return nil, errors.Wrap(bmclibErrs.ErrScreenshot, strconv.Itoa(status))
	}

	return body, nil
}

func (c *Client) initScreenPreview(ctx context.Context) error {
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	data := "op=sys_preview&_="

	body, status, err := c.serviceClient.query(ctx, "cgi/op.cgi", http.MethodPost, bytes.NewBufferString(data), headers, 0)
	if err != nil {
		return errors.Wrap(bmclibErrs.ErrScreenshot, err.Error())
	}

	if status != 200 {
		return errors.Wrap(bmclibErrs.ErrScreenshot, strconv.Itoa(status))
	}

	if !bytes.Contains(body, []byte(`<IPMI>`)) {
		return errors.Wrap(bmclibErrs.ErrScreenshot, "unexpected response: "+string(body))
	}

	return nil
}

type serviceClient struct {
	host      string
	port      string
	user      string
	pass      string
	csrfToken string
	client    *http.Client
	redfish   *redfishwrapper.Client
	sum       *sum.Sum
	// disableEtagMatch is passed to the redfish client each time the session is opened.
	disableEtagMatch bool
}

func newBmcServiceClient(host, port, user, pass string, client *http.Client) *serviceClient {
	sc := &serviceClient{host: host, port: port, user: user, pass: pass, client: client}

	if !strings.HasPrefix(host, "https://") && !strings.HasPrefix(host, "http://") {
		sc.host = "https://" + host
	}

	// sum is only for firmware related operations. Failing the client entirely because of a sum error
	// means all the other functionality is not available. I don't think that is what we want. So, instead
	// of failing the function will just set sc.sum to nil. There are checks in place in this package to
	// handle sc.sum being nil. The tradeoff here is that the reason that sum failed, which from the current
	// code is only if the `sum` binary is not found, is not returned to the caller. So if firmware operations
	// are not working, binary not found is the reason.
	s, err := sum.New(host, user, pass)
	if err != nil {
		sc.sum = nil
	} else {
		sc.sum = s
	}

	return sc
}

func (c *serviceClient) setCsrfToken(t string) {
	c.csrfToken = t
}

func (c *serviceClient) redfishSession(ctx context.Context) (err error) {
	if c.redfish != nil && c.redfish.SessionActive() == nil {
		return nil
	}

	c.redfish = redfishwrapper.NewClient(
		c.host,
		c.port,
		c.user,
		c.pass,
		redfishwrapper.WithHTTPClient(c.client),
		redfishwrapper.WithEtagMatchDisabled(c.disableEtagMatch),
	)
	if err := c.redfish.Open(ctx); err != nil {
		return err
	}

	return nil
}

func (c *serviceClient) supportsFirmwareInstall(model string) error {
	if model == "" {
		return errors.Wrap(ErrModelUnknown, "unable to determine firmware install compatibility")
	}

	for _, s := range supportedModels {
		if strings.EqualFold(s, model) {
			return nil
		}
	}

	return errors.Wrap(ErrModelUnsupported, "firmware install not supported for: "+model)
}

func (c *serviceClient) query(ctx context.Context, endpoint, method string, payload io.Reader, headers map[string]string, contentLength int64) (body []byte, statusCode int, err error) {
	var req *http.Request

	host := c.host

	if c.port != "" {
		host = c.host + ":" + c.port
	}

	hostEndpoint := fmt.Sprintf("%s/%s", host, endpoint)

	req, err = http.NewRequestWithContext(ctx, method, hostEndpoint, payload)
	if err != nil {
		return nil, 0, err
	}

	if c.csrfToken != "" {
		req.Header.Add("Csrf-Token", c.csrfToken)
		// because old firmware
		req.Header.Add("CSRF_TOKEN", c.csrfToken)
	}

	// required on  X11SCM-F with 1.23.06 and older BMC firmware
	// https://go.googlesource.com/go/+/go1.20/src/net/http/request.go#124
	req.Host, err = hostIP(c.host)
	if err != nil {
		return nil, 0, err
	}

	// required on  X11SCM-F with 1.23.06 and older BMC firmware
	req.Header.Add("Referer", c.host)

	for k, v := range headers {
		req.Header.Add(k, v)
	}

	// Content-Length headers are ignored, unless defined in this manner
	// https://go.googlesource.com/go/+/go1.20/src/net/http/request.go#165
	// https://go.googlesource.com/go/+/go1.20/src/net/http/request.go#91
	if contentLength > 0 {
		req.ContentLength = contentLength
	}

	endpointURL, err := url.Parse(hostEndpoint)
	if err != nil {
		return nil, 0, err
	}

	// include session cookie
	if c.client.Jar != nil {
		for _, cookie := range c.client.Jar.Cookies(endpointURL) {
			if cookie.Name == "SID" && cookie.Value != "" {
				req.AddCookie(cookie)
			}
		}
	}

	var reqDump []byte

	if os.Getenv(constants.EnvEnableDebug) == "true" {
		reqDump, _ = httputil.DumpRequestOut(req, true)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return body, 0, err
	}

	// cookies are visible after the request has been made, so we dump the request and cookies here
	// https://github.com/golang/go/issues/22745
	if os.Getenv(constants.EnvEnableDebug) == "true" {
		fmt.Println(string(reqDump))

		for _, v := range req.Cookies() {
			header := "Cookie: " + v.String() + "\r"
			fmt.Println(header)
		}
	}

	// debug dump response
	if os.Getenv(constants.EnvEnableDebug) == "true" {
		respDump, _ := httputil.DumpResponse(resp, true)

		fmt.Println(string(respDump))
	}

	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return body, 0, err
	}

	defer func() { _ = resp.Body.Close() }()

	return body, resp.StatusCode, nil
}

func hostIP(hostURL string) (string, error) {
	hostURLParsed, err := url.Parse(hostURL)
	if err != nil {
		return "", err
	}

	if strings.Contains(hostURLParsed.Host, ":") {
		return strings.Split(hostURLParsed.Host, ":")[0], nil
	}

	return hostURLParsed.Host, nil
}

// SetHTTPBootURI sets the URI UEFI HTTP Boot fetches its boot image from
func (c *Client) SetHTTPBootURI(ctx context.Context, uri string) (ok bool, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return false, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetHTTPBootURI(ctx, uri)
}

// SetNetworkBootEnabled enables/disables UEFI HTTP Boot and/or legacy PXE boot capability
func (c *Client) SetNetworkBootEnabled(ctx context.Context, httpEnabled, pxeEnabled *bool) (ok bool, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return false, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetNetworkBootEnabled(ctx, httpEnabled, pxeEnabled)
}

// GetSecureBoot returns whether UEFI Secure Boot is currently enabled
func (c *Client) GetSecureBoot(ctx context.Context) (enabled bool, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return false, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetSecureBoot(ctx)
}

// SetSecureBoot enables or disables UEFI Secure Boot
func (c *Client) SetSecureBoot(ctx context.Context, enable bool) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetSecureBoot(ctx, enable)
}

// ResetSecureBootKeys resets the UEFI Secure Boot key databases
func (c *Client) ResetSecureBootKeys(ctx context.Context, resetType bmc.ResetSecureBootKeysType) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.ResetSecureBootKeys(ctx, resetType)
}

// ResetSecureBootDatabaseKeys resets a single UEFI Secure Boot key database
func (c *Client) ResetSecureBootDatabaseKeys(ctx context.Context, database bmc.SecureBootDatabase, resetType bmc.ResetSecureBootDatabaseKeysType) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.ResetSecureBootDatabaseKeys(ctx, database, resetType)
}

// ImportSecureBootCertificate enrolls a certificate into a single UEFI Secure Boot key database
func (c *Client) ImportSecureBootCertificate(ctx context.Context, database bmc.SecureBootDatabase, certificatePEM string) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.ImportSecureBootCertificate(ctx, database, certificatePEM)
}

// GetChassisPowerMetrics returns the chassis power readings and the configured power cap
func (c *Client) GetChassisPowerMetrics(ctx context.Context) (metrics bmc.ChassisPowerMetrics, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return metrics, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetChassisPowerMetrics(ctx)
}

// SetChassisPowerCap sets the chassis power cap in watts; a nil limitWatts clears the cap
func (c *Client) SetChassisPowerCap(ctx context.Context, limitWatts *float64) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetChassisPowerCap(ctx, limitWatts)
}

// GetChassisFanSpeeds returns the chassis fan readings
func (c *Client) GetChassisFanSpeeds(ctx context.Context) (fans []bmc.ChassisFan, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetChassisFanSpeeds(ctx)
}

// GetChassisTemperatures returns the chassis temperature sensor readings
func (c *Client) GetChassisTemperatures(ctx context.Context) (temperatures []bmc.ChassisTemperature, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetChassisTemperatures(ctx)
}

// SendNMI tells the BMC to issue an NMI to the device
func (c *Client) SendNMI(ctx context.Context) error {
	return c.serviceClient.redfish.SendNMI(ctx)
}

// GetBootProgress allows a caller to follow along as the system goes through its boot sequence
func (c *Client) GetBootProgress() (*schemas.BootProgress, error) {
	return c.bmc.getBootProgress()
}

// BootComplete checks if this system has reached the last state for boot
func (c *Client) BootComplete() (bool, error) {
	return c.bmc.bootComplete()
}

// GetManagerHTTPSCertificates returns the certificates installed for the manager HTTPS endpoint
func (c *Client) GetManagerHTTPSCertificates(ctx context.Context) (certificates []bmc.Certificate, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetManagerHTTPSCertificates(ctx)
}

// GenerateManagerHTTPSCSR generates a certificate signing request for the manager HTTPS endpoint
func (c *Client) GenerateManagerHTTPSCSR(ctx context.Context, req *bmc.CSRRequest) (csrPEM string, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return "", errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GenerateManagerHTTPSCSR(ctx, req)
}

// ReplaceManagerHTTPSCertificate replaces the certificate installed for the manager HTTPS endpoint
func (c *Client) ReplaceManagerHTTPSCertificate(ctx context.Context, certificatePEM string) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.ReplaceManagerHTTPSCertificate(ctx, certificatePEM)
}

// GetTasks returns the BMC task collection
func (c *Client) GetTasks(ctx context.Context) (tasks []bmc.Task, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetTasks(ctx)
}

// GetJobs returns the BMC job collection
func (c *Client) GetJobs(ctx context.Context) (jobs []bmc.Job, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetJobs(ctx)
}

// GetManagerEthernetInterfaces returns the manager (BMC) ethernet interfaces
func (c *Client) GetManagerEthernetInterfaces(ctx context.Context) (interfaces []bmc.ManagerEthernetInterface, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetManagerEthernetInterfaces(ctx)
}

// GetManagerNetworkProtocol returns the manager network protocol resource: the BMC host name and management services
func (c *Client) GetManagerNetworkProtocol(ctx context.Context) (protocol *bmc.ManagerNetworkProtocol, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetManagerNetworkProtocol(ctx)
}

// SetManagerNetworkService enables or disables a manager network service; a non-nil port also sets its port
func (c *Client) SetManagerNetworkService(ctx context.Context, service bmc.ManagerNetworkServiceName, enabled bool, port *int) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetManagerNetworkService(ctx, service, enabled, port)
}

// SetManagerNTPServers replaces the NTP server list of the manager; an empty list clears it
func (c *Client) SetManagerNTPServers(ctx context.Context, servers []string) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.SetManagerNTPServers(ctx, servers)
}

// UpdateManagerEthernetInterface applies the update to the manager ethernet interface with the given ID
func (c *Client) UpdateManagerEthernetInterface(ctx context.Context, id string, update bmc.ManagerEthernetInterfaceUpdate) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.UpdateManagerEthernetInterface(ctx, id, update)
}

// GetManagerSerialInterfaces returns the manager (BMC) serial interfaces
func (c *Client) GetManagerSerialInterfaces(ctx context.Context) (interfaces []bmc.ManagerSerialInterface, err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return nil, errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.GetManagerSerialInterfaces(ctx)
}

// UpdateManagerSerialInterface applies the update to the manager serial interface with the given ID
func (c *Client) UpdateManagerSerialInterface(ctx context.Context, id string, update bmc.ManagerSerialInterfaceUpdate) (err error) {
	if c.serviceClient == nil || c.serviceClient.redfish == nil {
		return errors.Wrap(bmclibErrs.ErrLoginFailed, "client not initialized")
	}

	return c.serviceClient.redfish.UpdateManagerSerialInterface(ctx, id, update)
}
