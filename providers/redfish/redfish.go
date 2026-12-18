// Package redfish implements a bmclib provider for Redfish-based BMCs.
package redfish

import (
	"context"
	"crypto/x509"
	"net/http"

	"github.com/bmc-toolbox/common"
	"github.com/go-logr/logr"
	"github.com/jacobweinstock/registrar"

	"github.com/bmc-toolbox/bmclib/v2/internal/httpclient"
	"github.com/bmc-toolbox/bmclib/v2/internal/redfishwrapper"
	"github.com/bmc-toolbox/bmclib/v2/providers"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

const (
	// ProviderName for the provider implementation
	ProviderName = "gofish"
	// ProviderProtocol for the provider implementation
	ProviderProtocol = "redfish"
)

// Features implemented by gofish
var Features = registrar.Features{
	providers.FeaturePowerSet,
	providers.FeaturePowerState,
	providers.FeatureUserCreate,
	providers.FeatureUserUpdate,
	providers.FeatureUserDelete,
	providers.FeatureBootDeviceSet,
	providers.FeatureVirtualMedia,
	providers.FeatureSetHTTPBootURI,
	providers.FeatureSetNetworkBootEnabled,
	providers.FeatureInventoryRead,
	providers.FeatureBmcReset,
	providers.FeatureClearSystemEventLog,
	providers.FeatureGetBiosConfiguration,
	providers.FeatureSetBiosConfiguration,
	providers.FeatureResetBiosConfiguration,
	providers.FeatureGetSecureBoot,
	providers.FeatureSetSecureBoot,
	providers.FeatureResetSecureBootKeys,
	providers.FeatureResetSecureBootDatabaseKeys,
	providers.FeatureImportSecureBootCertificate,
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

// compile-time assertions that the provider implements the BIOS configuration, power cap, thermal, certificate, task, job, manager network and manager serial interfaces.
var (
	_ bmc.BiosConfigurationGetter         = (*Conn)(nil)
	_ bmc.BiosConfigurationSetter         = (*Conn)(nil)
	_ bmc.HTTPBootURISetter               = (*Conn)(nil)
	_ bmc.NetworkBootEnabledSetter        = (*Conn)(nil)
	_ bmc.ChassisPowerMetricsGetter       = (*Conn)(nil)
	_ bmc.ChassisPowerCapSetter           = (*Conn)(nil)
	_ bmc.ChassisFanSpeedsGetter          = (*Conn)(nil)
	_ bmc.ChassisTemperaturesGetter       = (*Conn)(nil)
	_ bmc.ManagerHTTPSCertificatesGetter  = (*Conn)(nil)
	_ bmc.ManagerHTTPSCSRGenerator        = (*Conn)(nil)
	_ bmc.ManagerHTTPSCertificateReplacer = (*Conn)(nil)
	_ bmc.TasksGetter                     = (*Conn)(nil)
	_ bmc.JobsGetter                      = (*Conn)(nil)
	_ bmc.ManagerEthernetInterfacesGetter = (*Conn)(nil)
	_ bmc.ManagerNetworkProtocolGetter    = (*Conn)(nil)
	_ bmc.ManagerNetworkServiceSetter     = (*Conn)(nil)
	_ bmc.ManagerNTPServersSetter         = (*Conn)(nil)
	_ bmc.ManagerEthernetInterfaceUpdater = (*Conn)(nil)
	_ bmc.ManagerSerialInterfacesGetter   = (*Conn)(nil)
	_ bmc.ManagerSerialInterfaceUpdater   = (*Conn)(nil)
)

// Conn details for redfish client
type Conn struct {
	redfishwrapper       *redfishwrapper.Client
	failInventoryOnError bool
	Log                  logr.Logger
}

// Config holds the optional configuration values for a Redfish connection.
type Config struct {
	HttpClient *http.Client //nolint:revive // exported field kept for backwards compatibility
	Port       string
	// VersionsNotCompatible	is the list of incompatible redfish versions.
	//
	// With this option set, The bmclib.Registry.FilterForCompatible(ctx) method will not proceed on
	// devices with the given redfish version(s).
	VersionsNotCompatible []string
	RootCAs               *x509.CertPool
	UseBasicAuth          bool
	// DisableEtagMatch disables the If-Match Etag header from being included by the Gofish driver.
	DisableEtagMatch bool
	SystemName       string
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

// WithSystemName sets the name of the system to operate on.
func WithSystemName(name string) Option {
	return func(c *Config) {
		c.SystemName = name
	}
}

// WithEtagMatchDisabled disables the If-Match Etag header from being included by the Gofish driver.
//
// As of the current implementation this disables the header for POST/PATCH requests to the System entity endpoints.
func WithEtagMatchDisabled(d bool) Option {
	return func(c *Config) {
		c.DisableEtagMatch = d
	}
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
		redfishwrapper.WithSystemName(defaultConfig.SystemName),
	}

	if defaultConfig.RootCAs != nil {
		rfOpts = append(rfOpts, redfishwrapper.WithSecureTLS(defaultConfig.RootCAs))
	}

	return &Conn{
		Log:                  log,
		failInventoryOnError: false,
		redfishwrapper:       redfishwrapper.NewClient(host, defaultConfig.Port, user, pass, rfOpts...),
	}
}

// Open a connection to a BMC via redfish
func (c *Conn) Open(ctx context.Context) (err error) {
	return c.redfishwrapper.Open(ctx)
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

// BmcReset power cycles the BMC
func (c *Conn) BmcReset(ctx context.Context, resetType string) (ok bool, err error) {
	return c.redfishwrapper.BMCReset(ctx, resetType)
}

// PowerStateGet gets the power state of a BMC machine
func (c *Conn) PowerStateGet(ctx context.Context) (state string, err error) {
	return c.redfishwrapper.SystemPowerStatus(ctx)
}

// PowerSet sets the power state of a server
func (c *Conn) PowerSet(ctx context.Context, state string) (ok bool, err error) {
	return c.redfishwrapper.PowerSet(ctx, state)
}

// BootDeviceSet sets the boot device
func (c *Conn) BootDeviceSet(ctx context.Context, bootDevice string, setPersistent, efiBoot bool) (ok bool, err error) {
	return c.redfishwrapper.SystemBootDeviceSet(ctx, bootDevice, setPersistent, efiBoot)
}

// BootDeviceOverrideGet gets the boot override device information
func (c *Conn) BootDeviceOverrideGet(ctx context.Context) (bmc.BootDeviceOverride, error) {
	return c.redfishwrapper.GetBootDeviceOverride(ctx)
}

// SetVirtualMedia sets the virtual media
func (c *Conn) SetVirtualMedia(ctx context.Context, kind, mediaURL string) (ok bool, err error) {
	return c.redfishwrapper.SetVirtualMedia(ctx, kind, mediaURL)
}

// EjectVirtualMedia ejects the virtual media
func (c *Conn) EjectVirtualMedia(ctx context.Context, kind string) (ok bool, err error) {
	return c.redfishwrapper.EjectVirtualMedia(ctx, kind)
}

// SetHTTPBootURI sets the URI UEFI HTTP Boot fetches its boot image from
func (c *Conn) SetHTTPBootURI(ctx context.Context, uri string) (ok bool, err error) {
	return c.redfishwrapper.SetHTTPBootURI(ctx, uri)
}

// SetNetworkBootEnabled enables/disables UEFI HTTP Boot and/or legacy PXE boot capability
func (c *Conn) SetNetworkBootEnabled(ctx context.Context, httpEnabled, pxeEnabled *bool) (ok bool, err error) {
	return c.redfishwrapper.SetNetworkBootEnabled(ctx, httpEnabled, pxeEnabled)
}

// Inventory collects hardware inventory and install firmware information
func (c *Conn) Inventory(ctx context.Context) (device *common.Device, err error) {
	return c.redfishwrapper.Inventory(ctx, c.failInventoryOnError)
}

// GetBiosConfiguration return bios configuration
func (c *Conn) GetBiosConfiguration(ctx context.Context) (biosConfig map[string]string, err error) {
	return c.redfishwrapper.GetBiosConfiguration(ctx)
}

// SetBiosConfiguration set bios configuration
func (c *Conn) SetBiosConfiguration(ctx context.Context, biosConfig map[string]string) (err error) {
	return c.redfishwrapper.SetBiosConfiguration(ctx, biosConfig)
}

// ResetBiosConfiguration set bios configuration
func (c *Conn) ResetBiosConfiguration(ctx context.Context) (err error) {
	return c.redfishwrapper.ResetBiosConfiguration(ctx)
}

// GetSecureBoot returns whether UEFI Secure Boot is currently enabled
func (c *Conn) GetSecureBoot(ctx context.Context) (enabled bool, err error) {
	return c.redfishwrapper.GetSecureBoot(ctx)
}

// SetSecureBoot enables or disables UEFI Secure Boot
func (c *Conn) SetSecureBoot(ctx context.Context, enable bool) (err error) {
	return c.redfishwrapper.SetSecureBoot(ctx, enable)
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
