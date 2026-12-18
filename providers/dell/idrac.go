package dell

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bmc-toolbox/common"
	"github.com/go-logr/logr"
	"github.com/jacobweinstock/registrar"
	"github.com/pkg/errors"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	"github.com/bmc-toolbox/bmclib/v2/internal/httpclient"
	"github.com/bmc-toolbox/bmclib/v2/internal/redfishwrapper"
	"github.com/bmc-toolbox/bmclib/v2/providers"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

const (
	// ProviderName for the provider Dell implementation
	ProviderName = "dell"
	// ProviderProtocol for the provider Dell implementation
	ProviderProtocol = "redfish"

	redfishV1Prefix           = "/redfish/v1"
	screenshotEndpoint        = "/Dell/Managers/iDRAC.Embedded.1/DellLCService/Actions/DellLCService.ExportServerScreenShot"
	managerAttributesEndpoint = "/Managers/iDRAC.Embedded.1/Attributes"
)

var (
	// Features implemented by dell redfish
	Features = registrar.Features{
		providers.FeatureScreenshot,
		providers.FeaturePowerState,
		providers.FeaturePowerSet,
		providers.FeatureBootDeviceSet,
		providers.FeatureSetHTTPBootURI,
		providers.FeatureSetNetworkBootEnabled,
		providers.FeatureSetHTTPBootTLSMode,
		providers.FeatureFirmwareInstallSteps,
		providers.FeatureFirmwareUploadInitiateInstall,
		providers.FeatureFirmwareTaskStatus,
		providers.FeatureInventoryRead,
		providers.FeatureBmcReset,
		providers.FeatureGetBiosConfiguration,
		providers.FeatureSetBiosConfiguration,
		providers.FeatureResetBiosConfiguration,
		providers.FeatureGetSecureBoot,
		providers.FeatureSetSecureBoot,
		providers.FeatureResetSecureBootKeys,
		providers.FeatureResetSecureBootDatabaseKeys,
		providers.FeatureImportSecureBootCertificate,
		providers.FeatureAllowCustomSecureBootKeys,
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

	errManufacturerUnknown = errors.New("error identifying device manufacturer")
)

// Config holds the optional configuration values for a Dell iDRAC connection.
type Config struct {
	HttpClient            *http.Client //nolint:revive // exported field kept for backwards compatibility
	Port                  string
	VersionsNotCompatible []string
	RootCAs               *x509.CertPool
	UseBasicAuth          bool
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

// WithPort sets the port used for the connection.
func WithPort(port string) Option {
	return func(c *Config) {
		c.Port = port
	}
}

// WithVersionsNotCompatible sets the list of Redfish versions considered incompatible.
func WithVersionsNotCompatible(versionsNotCompatible []string) Option {
	return func(c *Config) {
		c.VersionsNotCompatible = versionsNotCompatible
	}
}

// WithRootCAs sets the root CA certificate pool used to verify the connection.
func WithRootCAs(rootCAs *x509.CertPool) Option {
	return func(c *Config) {
		c.RootCAs = rootCAs
	}
}

// WithUseBasicAuth enables HTTP basic authentication for the connection.
func WithUseBasicAuth(useBasicAuth bool) Option {
	return func(c *Config) {
		c.UseBasicAuth = useBasicAuth
	}
}

// WithEtagMatchDisabled stops the resource ETag from being sent in the If-Match header of
// requests that change a resource, for firmware that rejects or mishandles the header.
func WithEtagMatchDisabled(d bool) Option {
	return func(c *Config) {
		c.DisableEtagMatch = d
	}
}

// compile-time assertions that the provider implements these interfaces.
var (
	_ bmc.BiosConfigurationGetter         = (*Conn)(nil)
	_ bmc.BiosConfigurationSetter         = (*Conn)(nil)
	_ bmc.HTTPBootURISetter               = (*Conn)(nil)
	_ bmc.NetworkBootEnabledSetter        = (*Conn)(nil)
	_ bmc.CustomSecureBootKeysAllower     = (*Conn)(nil)
	_ bmc.HTTPBootTLSModeSetter           = (*Conn)(nil)
	_ bmc.ManagerEthernetInterfaceUpdater = (*Conn)(nil)
	_ bmc.ManagerSerialInterfacesGetter   = (*Conn)(nil)
	_ bmc.ManagerSerialInterfaceUpdater   = (*Conn)(nil)
)

// Conn details for redfish client
type Conn struct {
	// redfishwrapper wraps the generic redfishwrapper.Client so that SetBiosConfiguration copes
	// with iDRAC's one-pending-job-at-a-time limit - see recoveringRedfishClient. Every other
	// redfishwrapper.Client method is promoted unchanged.
	redfishwrapper *recoveringRedfishClient
	Log            logr.Logger
}

// New returns connection with a redfish client initialized
func New(host, user, pass string, log logr.Logger, opts ...Option) *Conn {
	defaultConfig := &Config{
		HttpClient:            httpclient.Build(),
		Port:                  "443",
		VersionsNotCompatible: []string{},
	}

	for _, opt := range opts {
		opt(defaultConfig)
	}

	rfOpts := []redfishwrapper.Option{
		redfishwrapper.WithHTTPClient(defaultConfig.HttpClient),
		redfishwrapper.WithVersionsNotCompatible(defaultConfig.VersionsNotCompatible),
		redfishwrapper.WithEtagMatchDisabled(defaultConfig.DisableEtagMatch),
		redfishwrapper.WithBasicAuthEnabled(defaultConfig.UseBasicAuth),
	}

	if defaultConfig.RootCAs != nil {
		rfOpts = append(rfOpts, redfishwrapper.WithSecureTLS(defaultConfig.RootCAs))
	}

	return &Conn{
		Log: log,
		redfishwrapper: &recoveringRedfishClient{
			Client: redfishwrapper.NewClient(host, defaultConfig.Port, user, pass, rfOpts...),
			log:    log,
		},
	}
}

// Open a connection to a BMC via redfish
func (c *Conn) Open(ctx context.Context) (err error) {
	if err := c.redfishwrapper.Open(ctx); err != nil {
		return err
	}

	// because this uses the redfish interface and the redfish interface
	// is available across various BMC vendors, we verify the device we're connected to is dell.
	if err := c.deviceSupported(ctx); err != nil {
		if er := c.redfishwrapper.Close(ctx); er != nil {
			return fmt.Errorf("%v: %w", err, er)
		}

		return err
	}

	return nil
}

func (c *Conn) deviceSupported(ctx context.Context) error {
	manufacturer, err := c.deviceManufacturer(ctx)
	if err != nil {
		return err
	}

	m := strings.ToLower(manufacturer)
	if !strings.Contains(m, common.VendorDell) {
		return errors.Wrap(bmclibErrs.ErrIncompatibleProvider, m)
	}

	return nil
}

// Close a connection to a BMC via redfish
func (c *Conn) Close(ctx context.Context) error {
	return c.redfishwrapper.Close(ctx)
}

// Name returns the client provider name.
func (c *Conn) Name() string {
	return ProviderName
}

// Compatible tests whether a BMC is compatible with the gofish provider
func (c *Conn) Compatible(ctx context.Context) bool {
	err := c.Open(ctx)
	if err != nil {
		c.Log.V(2).WithValues(
			"provider",
			c.Name(),
		).Info("warn", bmclibErrs.ErrCompatibilityCheck.Error(), err.Error())

		return false
	}
	defer func() { _ = c.Close(ctx) }()

	if !c.redfishwrapper.VersionCompatible() {
		c.Log.V(2).WithValues(
			"provider",
			c.Name(),
		).Info("info", bmclibErrs.ErrCompatibilityCheck.Error(), "incompatible redfish version")

		return false
	}

	_, err = c.PowerStateGet(ctx)
	if err != nil {
		c.Log.V(2).WithValues(
			"provider",
			c.Name(),
		).Info("warn", bmclibErrs.ErrCompatibilityCheck.Error(), err.Error())
	}

	return err == nil
}

// PowerStateGet gets the power state of a BMC machine
func (c *Conn) PowerStateGet(ctx context.Context) (state string, err error) {
	return c.redfishwrapper.SystemPowerStatus(ctx)
}

// PowerSet sets the power state of a server
func (c *Conn) PowerSet(ctx context.Context, state string) (ok bool, err error) {
	return c.redfishwrapper.PowerSet(ctx, state)
}

// Inventory collects hardware inventory and install firmware information
func (c *Conn) Inventory(ctx context.Context) (device *common.Device, err error) {
	return c.redfishwrapper.Inventory(ctx, false)
}

// BmcReset power cycles the BMC
func (c *Conn) BmcReset(ctx context.Context, resetType string) (ok bool, err error) {
	return c.redfishwrapper.BMCReset(ctx, resetType)
}

// GetBiosConfiguration returns the BIOS configuration settings via the BMC
func (c *Conn) GetBiosConfiguration(ctx context.Context) (biosConfig map[string]string, err error) {
	return c.redfishwrapper.GetBiosConfiguration(ctx)
}

// SetBiosConfiguration sets the BIOS configuration settings via the BMC
func (c *Conn) SetBiosConfiguration(ctx context.Context, biosConfig map[string]string) (err error) {
	return c.redfishwrapper.SetBiosConfiguration(ctx, biosConfig)
}

// ResetBiosConfiguration resets the BIOS configuration settings back to 'factory defaults' via the BMC
func (c *Conn) ResetBiosConfiguration(ctx context.Context) (err error) {
	return c.redfishwrapper.ResetBiosConfiguration(ctx)
}

// GetSecureBoot returns whether UEFI Secure Boot is currently enabled
func (c *Conn) GetSecureBoot(ctx context.Context) (enabled bool, err error) {
	return c.redfishwrapper.GetSecureBoot(ctx)
}

// ResetSecureBootKeys resets the UEFI Secure Boot key databases
func (c *Conn) ResetSecureBootKeys(ctx context.Context, resetType bmc.ResetSecureBootKeysType) (err error) {
	return c.redfishwrapper.ResetSecureBootKeys(ctx, resetType)
}

// ResetSecureBootDatabaseKeys resets a single UEFI Secure Boot key database
func (c *Conn) ResetSecureBootDatabaseKeys(ctx context.Context, database bmc.SecureBootDatabase, resetType bmc.ResetSecureBootDatabaseKeysType) (err error) {
	return c.redfishwrapper.ResetSecureBootDatabaseKeys(ctx, database, resetType)
}

// ImportSecureBootCertificate enrolls a certificate into a single UEFI Secure Boot key database
func (c *Conn) ImportSecureBootCertificate(ctx context.Context, database bmc.SecureBootDatabase, certificatePEM string) (err error) {
	return c.redfishwrapper.ImportSecureBootCertificate(ctx, database, certificatePEM)
}

// GetChassisPowerMetrics returns the chassis power readings and the configured power cap
func (c *Conn) GetChassisPowerMetrics(ctx context.Context) (metrics bmc.ChassisPowerMetrics, err error) {
	return c.redfishwrapper.GetChassisPowerMetrics(ctx)
}

// SetChassisPowerCap sets the chassis power cap in watts; a nil limitWatts clears the cap
func (c *Conn) SetChassisPowerCap(ctx context.Context, limitWatts *float64) (err error) {
	return c.redfishwrapper.SetChassisPowerCap(ctx, limitWatts)
}

// GetChassisFanSpeeds returns the chassis fan readings
func (c *Conn) GetChassisFanSpeeds(ctx context.Context) (fans []bmc.ChassisFan, err error) {
	return c.redfishwrapper.GetChassisFanSpeeds(ctx)
}

// GetChassisTemperatures returns the chassis temperature sensor readings
func (c *Conn) GetChassisTemperatures(ctx context.Context) (temperatures []bmc.ChassisTemperature, err error) {
	return c.redfishwrapper.GetChassisTemperatures(ctx)
}

// SendNMI tells the BMC to issue an NMI to the device
func (c *Conn) SendNMI(ctx context.Context) error {
	return c.redfishwrapper.SendNMI(ctx)
}

// deviceManufacturer returns the device manufacturer and model attributes
func (c *Conn) deviceManufacturer(ctx context.Context) (vendor string, err error) {
	sys, err := c.redfishwrapper.System()
	if err != nil {
		return "", errors.Wrap(errManufacturerUnknown, err.Error())
	}

	if sys.Manufacturer != "" {
		return sys.Manufacturer, nil
	}

	return "", errManufacturerUnknown
}

// Screenshot captures a screenshot of the server console and returns the image bytes and file type.
func (c *Conn) Screenshot(ctx context.Context) (image []byte, fileType string, err error) {
	fileType = "png"

	resp, err := c.redfishwrapper.PostWithHeaders(
		ctx,
		redfishV1Prefix+screenshotEndpoint,
		// other FileType parameters are LastCrashScreenshot, Preview
		json.RawMessage(`{"FileType":"ServerScreenShot"}`),
		map[string]string{"Content-Type": "application/json"},
	)
	if err != nil {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, err.Error())
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, err.Error())
	}

	if resp.StatusCode != 200 {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, resp.Status)
	}

	data := &struct {
		B64encoded string `json:"ServerScreenshotFile"`
	}{}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, err.Error())
	}

	if data.B64encoded == "" {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, "no screencapture data in response")
	}

	image, err = base64.StdEncoding.DecodeString(data.B64encoded)
	if err != nil {
		return nil, "", errors.Wrap(bmclibErrs.ErrScreenshot, err.Error())
	}

	return image, fileType, nil
}

// GetManagerHTTPSCertificates returns the certificates installed for the manager HTTPS endpoint
func (c *Conn) GetManagerHTTPSCertificates(ctx context.Context) (certificates []bmc.Certificate, err error) {
	return c.redfishwrapper.GetManagerHTTPSCertificates(ctx)
}

// GenerateManagerHTTPSCSR generates a certificate signing request for the manager HTTPS endpoint
func (c *Conn) GenerateManagerHTTPSCSR(ctx context.Context, req *bmc.CSRRequest) (csrPEM string, err error) {
	return c.redfishwrapper.GenerateManagerHTTPSCSR(ctx, req)
}

// ReplaceManagerHTTPSCertificate replaces the certificate installed for the manager HTTPS endpoint
func (c *Conn) ReplaceManagerHTTPSCertificate(ctx context.Context, certificatePEM string) (err error) {
	return c.redfishwrapper.ReplaceManagerHTTPSCertificate(ctx, certificatePEM)
}

// GetTasks returns the BMC task collection
func (c *Conn) GetTasks(ctx context.Context) (tasks []bmc.Task, err error) {
	return c.redfishwrapper.GetTasks(ctx)
}

// GetJobs returns the BMC job collection
func (c *Conn) GetJobs(ctx context.Context) (jobs []bmc.Job, err error) {
	return c.redfishwrapper.GetJobs(ctx)
}

// GetManagerEthernetInterfaces returns the manager (BMC) ethernet interfaces
func (c *Conn) GetManagerEthernetInterfaces(ctx context.Context) (interfaces []bmc.ManagerEthernetInterface, err error) {
	return c.redfishwrapper.GetManagerEthernetInterfaces(ctx)
}

// GetManagerNetworkProtocol returns the manager network protocol resource: the BMC host name and management services
func (c *Conn) GetManagerNetworkProtocol(ctx context.Context) (protocol *bmc.ManagerNetworkProtocol, err error) {
	return c.redfishwrapper.GetManagerNetworkProtocol(ctx)
}

// SetManagerNetworkService enables or disables a manager network service; a non-nil port also sets its port
func (c *Conn) SetManagerNetworkService(ctx context.Context, service bmc.ManagerNetworkServiceName, enabled bool, port *int) (err error) {
	return c.redfishwrapper.SetManagerNetworkService(ctx, service, enabled, port)
}

// SetManagerNTPServers replaces the NTP server list of the manager; an empty list clears it
func (c *Conn) SetManagerNTPServers(ctx context.Context, servers []string) (err error) {
	return c.redfishwrapper.SetManagerNTPServers(ctx, servers)
}

// UpdateManagerEthernetInterface applies the update to the manager ethernet interface with the given ID
func (c *Conn) UpdateManagerEthernetInterface(ctx context.Context, id string, update bmc.ManagerEthernetInterfaceUpdate) (err error) {
	return c.redfishwrapper.UpdateManagerEthernetInterface(ctx, id, update)
}

// GetManagerSerialInterfaces returns the manager (BMC) serial interfaces
func (c *Conn) GetManagerSerialInterfaces(ctx context.Context) (interfaces []bmc.ManagerSerialInterface, err error) {
	return c.redfishwrapper.GetManagerSerialInterfaces(ctx)
}

// UpdateManagerSerialInterface applies the update to the manager serial interface with the given ID
func (c *Conn) UpdateManagerSerialInterface(ctx context.Context, id string, update bmc.ManagerSerialInterfaceUpdate) (err error) {
	return c.redfishwrapper.UpdateManagerSerialInterface(ctx, id, update)
}
