// Package bmclib client.go is intended to be the main public API.
// Its purpose is to make interacting with bmclib as friendly as possible.
package bmclib

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"dario.cat/mergo"
	"github.com/bmc-toolbox/common"
	"github.com/go-logr/logr"
	"github.com/jacobweinstock/registrar"
	"go.opentelemetry.io/otel/attribute"
	oteltrace "go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	"github.com/bmc-toolbox/bmclib/v2/constants"
	"github.com/bmc-toolbox/bmclib/v2/internal/httpclient"
	"github.com/bmc-toolbox/bmclib/v2/providers/asrockrack"
	"github.com/bmc-toolbox/bmclib/v2/providers/compal"
	"github.com/bmc-toolbox/bmclib/v2/providers/dell"
	"github.com/bmc-toolbox/bmclib/v2/providers/homeassistant"
	"github.com/bmc-toolbox/bmclib/v2/providers/intelamt"
	"github.com/bmc-toolbox/bmclib/v2/providers/ipmi"
	"github.com/bmc-toolbox/bmclib/v2/providers/ipmitool"
	"github.com/bmc-toolbox/bmclib/v2/providers/lenovo"
	"github.com/bmc-toolbox/bmclib/v2/providers/openbmc"
	"github.com/bmc-toolbox/bmclib/v2/providers/redfish"
	"github.com/bmc-toolbox/bmclib/v2/providers/rpc"
	"github.com/bmc-toolbox/bmclib/v2/providers/supermicro"
)

const (
	// default connection timeout
	defaultConnectTimeout = 30 * time.Second
	pkgName               = "github.com/bmc-toolbox/bmclib"
)

// Client for BMC interactions
type Client struct {
	Auth     Auth
	Logger   logr.Logger
	Registry *registrar.Registry

	httpClient             *http.Client
	httpClientSetupFuncs   []func(*http.Client)
	mdLock                 *sync.Mutex
	metadata               *bmc.Metadata
	perProviderTimeout     func(context.Context) time.Duration
	oneTimeRegistry        *registrar.Registry
	oneTimeRegistryEnabled bool
	providerConfig         providerConfig
	providers              []string
	traceprovider          oteltrace.TracerProvider
}

// Auth details for connecting to a BMC
type Auth struct {
	Host string
	User string
	Pass string
}

// providerConfig contains per provider specific configuration.
type providerConfig struct {
	ipmi          ipmi.Config
	ipmitool      ipmitool.Config
	asrock        asrockrack.Config
	gofish        redfish.Config
	intelamt      intelamt.Config
	dell          dell.Config
	lenovo        lenovo.Config
	compal        compal.Config
	supermicro    supermicro.Config
	rpc           rpc.Provider
	openbmc       openbmc.Config
	homeassistant homeassistant.Config
}

// NewClient returns a new Client struct
func NewClient(host, user, pass string, opts ...Option) *Client {
	defaultClient := &Client{
		Logger:                 logr.Discard(),
		Registry:               registrar.NewRegistry(),
		oneTimeRegistryEnabled: false,
		oneTimeRegistry:        registrar.NewRegistry(),
		httpClient:             httpclient.Build(),
		traceprovider:          tracenoop.NewTracerProvider(),
		providerConfig: providerConfig{
			ipmi: ipmi.Config{
				Port: "623",
			},
			ipmitool: ipmitool.Config{
				Port: "623",
			},
			asrock: asrockrack.Config{
				Port: "443",
			},
			gofish: redfish.Config{
				Port:                  "443",
				VersionsNotCompatible: []string{},
			},
			intelamt: intelamt.Config{
				HostScheme: "http",
				Port:       16992,
			},
			dell: dell.Config{
				Port:                  "443",
				VersionsNotCompatible: []string{},
			},
			lenovo: lenovo.Config{
				Port:                  "443",
				VersionsNotCompatible: []string{},
			},
			compal: compal.Config{
				Port:                  "443",
				VersionsNotCompatible: []string{},
			},
			supermicro: supermicro.Config{
				Port: "443",
			},
			rpc: rpc.Provider{},
			openbmc: openbmc.Config{
				Port: "443",
			},
			homeassistant: homeassistant.Config{},
		},
	}

	for _, opt := range opts {
		opt(defaultClient)
	}
	for _, setupFunc := range defaultClient.httpClientSetupFuncs {
		setupFunc(defaultClient.httpClient)
	}

	defaultClient.Registry.Logger = defaultClient.Logger
	defaultClient.Auth.Host = host
	defaultClient.Auth.User = user
	defaultClient.Auth.Pass = pass
	// len of 0 means that no Registry, with any registered providers, was passed in.
	if len(defaultClient.Registry.Drivers) == 0 {
		defaultClient.registerProviders()
	}
	defaultClient.mdLock = &sync.Mutex{}
	if defaultClient.perProviderTimeout == nil {
		defaultClient.perProviderTimeout = defaultClient.defaultTimeout
	}

	return defaultClient
}

func (c *Client) defaultTimeout(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return defaultConnectTimeout
	}

	l := len(c.registry().Drivers)
	if l == 0 {
		return time.Until(deadline)
	}
	return time.Until(deadline) / time.Duration(l)
}

func (c *Client) registerHomeAssistantProvider() error {
	driverHA := homeassistant.New(c.Auth.Host, c.Auth.Pass)
	c.providerConfig.homeassistant.Logger = c.Logger
	httpClient := *c.httpClient
	httpClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	c.providerConfig.homeassistant.HTTPClient = &httpClient

	if err := mergo.Merge(driverHA, c.providerConfig.homeassistant, mergo.WithOverride); err != nil {
		return fmt.Errorf("failed to merge user specified homeassistant config with the config defaults, homeassistant provider not available: %w", err)
	}
	c.Registry.Register(homeassistant.ProviderName, homeassistant.ProviderProtocol, homeassistant.Features, nil, driverHA)

	return nil
}

func (c *Client) registerRPCProvider() error {
	driverRPC := rpc.New(c.providerConfig.rpc.ConsumerURL, c.Auth.Host, c.providerConfig.rpc.Opts.HMAC.Secrets)
	c.providerConfig.rpc.Logger = c.Logger
	httpClient := *c.httpClient
	httpClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	c.providerConfig.rpc.HTTPClient = &httpClient
	if err := mergo.Merge(driverRPC, c.providerConfig.rpc, mergo.WithOverride, mergo.WithTransformers(&rpc.Provider{})); err != nil {
		return fmt.Errorf("failed to merge user specified rpc config with the config defaults, rpc provider not available: %w", err)
	}
	c.Registry.Register(rpc.ProviderName, rpc.ProviderProtocol, rpc.Features, nil, driverRPC)

	return nil
}

// register ipmi provider (pure-go, go-ipmi based)
func (c *Client) registerIPMIProvider() error {
	ipmiOpts := []ipmi.Option{
		ipmi.WithLogger(c.Logger),
		ipmi.WithPort(c.providerConfig.ipmi.Port),
		ipmi.WithCipherSuite(c.providerConfig.ipmi.CipherSuite),
	}

	driverIpmi, err := ipmi.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, ipmiOpts...)
	if err != nil {
		return err
	}

	c.Registry.Register(ipmi.ProviderName, ipmi.ProviderProtocol, ipmi.Features, nil, driverIpmi)

	return nil
}

// register ipmitool provider (ipmitool binary based)
func (c *Client) registerIpmitoolProvider() error {
	ipmiOpts := []ipmitool.Option{
		ipmitool.WithLogger(c.Logger),
		ipmitool.WithPort(c.providerConfig.ipmitool.Port),
		ipmitool.WithCipherSuite(c.providerConfig.ipmitool.CipherSuite),
		ipmitool.WithIpmitoolPath(c.providerConfig.ipmitool.IpmitoolPath),
	}

	driverIpmitool, err := ipmitool.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, ipmiOpts...)
	if err != nil {
		return err
	}

	c.Registry.Register(ipmitool.ProviderName, ipmitool.ProviderProtocol, ipmitool.Features, nil, driverIpmitool)

	return nil
}

// register ASRR vendorapi provider
func (c *Client) registerASRRProvider() {
	asrHTTPClient := *c.httpClient
	asrHTTPClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	driverAsrockrack := asrockrack.NewWithOptions(c.Auth.Host+":"+c.providerConfig.asrock.Port, c.Auth.User, c.Auth.Pass, c.Logger, asrockrack.WithHTTPClient(&asrHTTPClient))
	c.Registry.Register(asrockrack.ProviderName, asrockrack.ProviderProtocol, asrockrack.Features, nil, driverAsrockrack)
}

// register gofish provider
func (c *Client) registerGofishProvider() {
	gfHTTPClient := *c.httpClient
	gfHTTPClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	gofishOpts := []redfish.Option{
		redfish.WithHttpClient(&gfHTTPClient),
		redfish.WithVersionsNotCompatible(c.providerConfig.gofish.VersionsNotCompatible),
		redfish.WithUseBasicAuth(c.providerConfig.gofish.UseBasicAuth),
		redfish.WithPort(c.providerConfig.gofish.Port),
		redfish.WithEtagMatchDisabled(c.providerConfig.gofish.DisableEtagMatch),
		redfish.WithSystemName(c.providerConfig.gofish.SystemName),
	}

	driverGoFish := redfish.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, c.Logger, gofishOpts...)
	c.Registry.Register(redfish.ProviderName, redfish.ProviderProtocol, redfish.Features, nil, driverGoFish)
}

// register Intel AMT provider
func (c *Client) registerIntelAMTProvider() {
	iamtOpts := []intelamt.Option{
		intelamt.WithLogger(c.Logger),
		intelamt.WithHostScheme(c.providerConfig.intelamt.HostScheme),
		intelamt.WithPort(c.providerConfig.intelamt.Port),
	}
	driverAMT := intelamt.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, iamtOpts...)
	c.Registry.Register(intelamt.ProviderName, intelamt.ProviderProtocol, intelamt.Features, nil, driverAMT)
}

// register Dell gofish provider
func (c *Client) registerDellProvider() {
	dellGofishHTTPClient := *c.httpClient
	dellGofishOpts := []dell.Option{
		dell.WithHttpClient(&dellGofishHTTPClient),
		dell.WithVersionsNotCompatible(c.providerConfig.dell.VersionsNotCompatible),
		dell.WithUseBasicAuth(c.providerConfig.dell.UseBasicAuth),
		dell.WithPort(c.providerConfig.dell.Port),
		dell.WithEtagMatchDisabled(c.providerConfig.dell.DisableEtagMatch),
	}
	driverGoFishDell := dell.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, c.Logger, dellGofishOpts...)
	c.Registry.Register(dell.ProviderName, redfish.ProviderProtocol, dell.Features, nil, driverGoFishDell)
}

// register Lenovo XCC gofish provider
func (c *Client) registerLenovoProvider() {
	lenovoHTTPClient := *c.httpClient
	lenovoHTTPClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	lenovoOpts := []lenovo.Option{
		lenovo.WithHTTPClient(&lenovoHTTPClient),
		lenovo.WithVersionsNotCompatible(c.providerConfig.lenovo.VersionsNotCompatible),
		lenovo.WithUseBasicAuth(c.providerConfig.lenovo.UseBasicAuth),
		lenovo.WithPort(c.providerConfig.lenovo.Port),
		lenovo.WithEtagMatchDisabled(c.providerConfig.lenovo.DisableEtagMatch),
		lenovo.WithSystemName(c.providerConfig.lenovo.SystemName),
	}
	driverLenovo := lenovo.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, c.Logger, lenovoOpts...)
	c.Registry.Register(lenovo.ProviderName, lenovo.ProviderProtocol, lenovo.Features, nil, driverLenovo)
}

// register Compal gofish provider
func (c *Client) registerCompalProvider() {
	compalHTTPClient := *c.httpClient
	compalHTTPClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	compalOpts := []compal.Option{
		compal.WithHTTPClient(&compalHTTPClient),
		compal.WithVersionsNotCompatible(c.providerConfig.compal.VersionsNotCompatible),
		compal.WithUseBasicAuth(c.providerConfig.compal.UseBasicAuth),
		compal.WithPort(c.providerConfig.compal.Port),
	}
	driverCompal := compal.New(c.Auth.Host, c.Auth.User, c.Auth.Pass, c.Logger, compalOpts...)
	c.Registry.Register(compal.ProviderName, compal.ProviderProtocol, compal.Features, nil, driverCompal)
}

// register supermicro vendorapi provider
func (c *Client) registerSupermicroProvider() {
	smcHTTPClient := *c.httpClient
	smcHTTPClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	driverSupermicro := supermicro.NewClient(
		c.Auth.Host,
		c.Auth.User,
		c.Auth.Pass,
		c.Logger,
		supermicro.WithHttpClient(&smcHTTPClient),
		supermicro.WithPort(c.providerConfig.supermicro.Port),
		supermicro.WithEtagMatchDisabled(c.providerConfig.supermicro.DisableEtagMatch),
	)

	c.Registry.Register(supermicro.ProviderName, supermicro.ProviderProtocol, supermicro.Features, nil, driverSupermicro)
}

func (c *Client) registerOpenBMCProvider() {
	httpClient := *c.httpClient
	httpClient.Transport = c.httpClient.Transport.(*http.Transport).Clone()
	driver := openbmc.New(
		c.Auth.Host,
		c.Auth.User,
		c.Auth.Pass,
		c.Logger,
		openbmc.WithHttpClient(&httpClient),
		openbmc.WithPort(c.providerConfig.openbmc.Port),
	)

	c.Registry.Register(openbmc.ProviderName, openbmc.ProviderProtocol, openbmc.Features, nil, driver)
}

func (c *Client) registerProviders() {
	// register the homeassistant provider, if options for it were provided
	if c.providerConfig.homeassistant.SwitchEntityID != "" {
		// when the homeassistant provider is to be used, we won't register any other providers.
		err := c.registerHomeAssistantProvider()
		if err == nil {
			c.Logger.Info("note: with the homeassistant provider registered, no other providers will be registered and available")
			return
		}
		c.Logger.Info("failed to register homeassistant provider, falling back to registering all other providers", "error", err.Error())
	}

	// register the rpc provider
	// without the consumer URL there is no way to send RPC requests.
	if c.providerConfig.rpc.ConsumerURL != "" {
		// when the rpc provider is to be used, we won't register any other providers.
		err := c.registerRPCProvider()
		if err == nil {
			c.Logger.Info("note: with the rpc provider registered, no other providers will be registered and available")
			return
		}
		c.Logger.Info("failed to register rpc provider, falling back to registering all other providers", "error", err.Error())
	}

	if unknown := c.unknownProviders(); len(unknown) > 0 {
		c.Logger.Info("One or more providers requested via WithProviders are not recognized and will be ignored", "unsupported", unknown, "valid", ProviderNames())
	}

	for _, p := range defaultProviderList {
		if !c.providerAllowed(p.name) {
			continue
		}
		if err := p.register(c); err != nil {
			c.Logger.Info(p.name+" provider not available", "error", err.Error())
		}
	}
}

// GetMetadata returns the metadata that is populated after each BMC function/method call
func (c *Client) GetMetadata() bmc.Metadata {
	if c.metadata != nil {
		return *c.metadata
	}
	return bmc.Metadata{}
}

// setMetadata wraps setting metadata with a mutex for cases where users are
// making calls to multiple *Client.X functions/methods across goroutines
func (c *Client) setMetadata(metadata bmc.Metadata) { //nolint:gocritic // metadata is passed by value; the deferred caller relies on value-copy semantics
	// a mutex is created with the NewClient func, in the case
	// where a user doesn't call NewClient we handle by checking if
	// the mutex is nil
	if c.mdLock != nil {
		c.mdLock.Lock()
		defer c.mdLock.Unlock()
	}
	c.metadata = &metadata
}

// registry will return the oneTimeRegistry if the oneTimeRegistryEnabled is true.
func (c *Client) registry() *registrar.Registry {
	if c.oneTimeRegistryEnabled {
		c.oneTimeRegistryEnabled = false
		return c.oneTimeRegistry
	}

	return c.Registry
}

// RegisterSpanAttributes sets host and provider metadata as attributes on the given trace span.
func (c *Client) RegisterSpanAttributes(m bmc.Metadata, span oteltrace.Span) { //nolint:gocritic // metadata is passed by value to match the bmc.Metadata API
	span.SetAttributes(attribute.String("host", c.Auth.Host))

	span.SetAttributes(attribute.String("successful-provider", m.SuccessfulProvider))

	span.SetAttributes(
		attribute.String("successful-open-conns", strings.Join(m.SuccessfulOpenConns, ",")),
	)

	span.SetAttributes(
		attribute.String("successful-close-conns", strings.Join(m.SuccessfulCloseConns, ",")),
	)

	span.SetAttributes(
		attribute.String("attempted-providers", strings.Join(m.ProvidersAttempted, ",")),
	)

	for p, e := range m.FailedProviderDetail {
		span.SetAttributes(
			attribute.String("provider-errs-"+p, e),
		)
	}
}

// Open calls the OpenConnectionFromInterfaces library function
// Any providers/drivers that do not successfully connect are removed
// from the client.Registry.Drivers. If client.Registry.Drivers ends up
// being empty then we error.
func (c *Client) Open(ctx context.Context) error {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "Open")
	defer span.End()

	ifs, metadata, err := bmc.OpenConnectionFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	metadata.RegisterSpanAttributes(c.Auth.Host, span)
	defer c.setMetadata(metadata)
	if err != nil {
		return err
	}
	var reg registrar.Drivers
	for _, elem := range c.Registry.Drivers {
		for _, em := range ifs {
			if em == elem.DriverInterface {
				elem.DriverInterface = em
				reg = append(reg, elem)
			}
		}
	}
	c.Registry.Drivers = reg

	return nil
}

// Close pass through to library function
func (c *Client) Close(ctx context.Context) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "Close")
	defer span.End()

	// Generally, we always want the close function to run.
	// We don't want a context timeout or cancellation to prevent this.
	// But because the current model is to pass just a single context to all
	// functions, we need to create a new context here allowing closing connections.
	// This is a short term solution, and we should consider a better/more holistic model.
	if err := ctx.Err(); err != nil {
		var done context.CancelFunc
		ctx, done = context.WithTimeout(context.Background(), defaultConnectTimeout)
		defer done()
	}
	metadata, err := bmc.CloseConnectionFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// FilterForCompatible removes any drivers/providers that are not compatible. It wraps the
// Client.Registry.FilterForCompatible func in order to provide a per provider timeout.
func (c *Client) FilterForCompatible(ctx context.Context) {
	perProviderTimeout, cancel := context.WithTimeout(ctx, c.perProviderTimeout(ctx))
	defer cancel()

	reg := c.registry().FilterForCompatible(perProviderTimeout)
	c.Registry.Drivers = reg
}

// GetPowerState pass through to library function
func (c *Client) GetPowerState(ctx context.Context) (state string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetPowerState")
	defer span.End()

	state, metadata, err := bmc.GetPowerStateFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return state, err
}

// GetNormalizedPowerState returns the power state of the machine normalized
// with bmc.ParsePowerState. Providers whose raw state is not recognized count
// as failed, so the next provider is tried; the raw values are recorded in the
// metadata FailedProviderDetail. Use GetPowerState to get the raw value.
func (c *Client) GetNormalizedPowerState(ctx context.Context) (state bmc.PowerState, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetNormalizedPowerState")
	defer span.End()

	state, metadata, err := bmc.GetNormalizedPowerStateFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return state, err
}

// SetPowerState pass through to library function
func (c *Client) SetPowerState(ctx context.Context, state string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetPowerState")
	defer span.End()

	ok, metadata, err := bmc.SetPowerStateFromInterfaces(ctx, c.perProviderTimeout(ctx), state, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// CreateUser pass through to library function
func (c *Client) CreateUser(ctx context.Context, user, pass, role string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "CreateUser")
	defer span.End()

	ok, metadata, err := bmc.CreateUserFromInterfaces(ctx, c.perProviderTimeout(ctx), user, pass, role, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// UpdateUser pass through to library function
func (c *Client) UpdateUser(ctx context.Context, user, pass, role string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "UpdateUser")
	defer span.End()

	ok, metadata, err := bmc.UpdateUserFromInterfaces(ctx, c.perProviderTimeout(ctx), user, pass, role, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// DeleteUser pass through to library function
func (c *Client) DeleteUser(ctx context.Context, user string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "DeleteUser")
	defer span.End()

	ok, metadata, err := bmc.DeleteUserFromInterfaces(ctx, c.perProviderTimeout(ctx), user, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// ReadUsers pass through to library function
func (c *Client) ReadUsers(ctx context.Context) (users []map[string]string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ReadUsers")
	defer span.End()

	users, metadata, err := bmc.ReadUsersFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return users, err
}

// GetBootDeviceOverride pass through to library function
func (c *Client) GetBootDeviceOverride(ctx context.Context) (override bmc.BootDeviceOverride, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetBootDeviceOverride")
	defer span.End()

	override, metadata, err := bmc.GetBootDeviceOverrideFromInterface(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)

	return override, err
}

// SetBootDevice pass through to library function
func (c *Client) SetBootDevice(ctx context.Context, bootDevice string, setPersistent, efiBoot bool) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetBootDevice")
	defer span.End()

	ok, metadata, err := bmc.SetBootDeviceFromInterfaces(ctx, c.perProviderTimeout(ctx), bootDevice, setPersistent, efiBoot, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// SetVirtualMedia controls the virtual media simulated by the BMC as being connected to the
// server. Specifically, the method ejects any currently attached virtual media, and then if
// mediaURL isn't empty, attaches a virtual media device of type kind whose contents are
// streamed from the indicated URL.
func (c *Client) SetVirtualMedia(ctx context.Context, kind, mediaURL string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetVirtualMedia")
	defer span.End()

	ok, metadata, err := bmc.SetVirtualMediaFromInterfaces(ctx, kind, mediaURL, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// EjectVirtualMedia ejects the virtual media of type kind from every slot that has it attached.
func (c *Client) EjectVirtualMedia(ctx context.Context, kind string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "EjectVirtualMedia")
	defer span.End()

	ok, metadata, err := bmc.EjectVirtualMediaFromInterfaces(ctx, kind, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// SetHTTPBootURI sets the URI UEFI HTTP Boot fetches its boot image from.
func (c *Client) SetHTTPBootURI(ctx context.Context, uri string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetHTTPBootURI")
	defer span.End()

	ok, metadata, err := bmc.SetHTTPBootURIFromInterfaces(ctx, uri, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// SetNetworkBootEnabled enables/disables UEFI HTTP Boot and/or legacy PXE boot capability.
func (c *Client) SetNetworkBootEnabled(ctx context.Context, httpEnabled, pxeEnabled *bool) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetNetworkBootEnabled")
	defer span.End()

	ok, metadata, err := bmc.SetNetworkBootEnabledFromInterfaces(ctx, httpEnabled, pxeEnabled, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// SetHTTPBootTLSMode sets the TLS authentication mode UEFI HTTP Boot uses to connect to the HTTP boot server.
func (c *Client) SetHTTPBootTLSMode(ctx context.Context, mode bmc.HTTPBootTLSMode) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetHTTPBootTLSMode")
	defer span.End()

	ok, metadata, err := bmc.SetHTTPBootTLSModeFromInterfaces(ctx, mode, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// ResetBMC pass through to library function
func (c *Client) ResetBMC(ctx context.Context, resetType string) (ok bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ResetBMC")
	defer span.End()

	ok, metadata, err := bmc.ResetBMCFromInterfaces(ctx, c.perProviderTimeout(ctx), resetType, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return ok, err
}

// DeactivateSOL pass through library function to deactivate active SOL sessions
func (c *Client) DeactivateSOL(ctx context.Context) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "DeactivateSOL")
	defer span.End()
	metadata, err := bmc.DeactivateSOLFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	return err
}

// Inventory pass through library function to collect hardware and firmware inventory
func (c *Client) Inventory(ctx context.Context) (device *common.Device, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "Inventory")
	defer span.End()

	device, metadata, err := bmc.GetInventoryFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	return device, err
}

// GetBiosConfiguration returns the BIOS configuration of the host as a map of setting names to values.
func (c *Client) GetBiosConfiguration(ctx context.Context) (biosConfig map[string]string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetBiosConfiguration")
	defer span.End()

	biosConfig, metadata, err := bmc.GetBiosConfigurationInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return biosConfig, err
}

// SetBiosConfiguration applies the given BIOS configuration on the host.
func (c *Client) SetBiosConfiguration(ctx context.Context, biosConfig map[string]string) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetBiosConfiguration")
	defer span.End()

	metadata, err := bmc.SetBiosConfigurationInterfaces(ctx, c.registry().GetDriverInterfaces(), biosConfig)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// SetBiosConfigurationFromFile applies the BIOS configuration from the given config file contents on the host.
func (c *Client) SetBiosConfigurationFromFile(ctx context.Context, cfg string) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetBiosConfigurationFromFile")
	defer span.End()

	metadata, err := bmc.SetBiosConfigurationFromFileInterfaces(ctx, c.registry().GetDriverInterfaces(), cfg)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// ResetBiosConfiguration resets the host's BIOS configuration to its defaults.
func (c *Client) ResetBiosConfiguration(ctx context.Context) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ResetBiosConfiguration")
	defer span.End()

	metadata, err := bmc.ResetBiosConfigurationInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// GetSecureBoot returns whether UEFI Secure Boot is currently enabled.
func (c *Client) GetSecureBoot(ctx context.Context) (enabled bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetSecureBoot")
	defer span.End()

	enabled, metadata, err := bmc.GetSecureBootStateFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return enabled, err
}

// SetSecureBoot enables or disables UEFI Secure Boot.
func (c *Client) SetSecureBoot(ctx context.Context, enable bool) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetSecureBoot")
	defer span.End()

	metadata, err := bmc.SetSecureBootFromInterfaces(ctx, c.registry().GetDriverInterfaces(), enable)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// ResetSecureBootKeys resets the UEFI Secure Boot key databases.
func (c *Client) ResetSecureBootKeys(ctx context.Context, resetType bmc.ResetSecureBootKeysType) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ResetSecureBootKeys")
	defer span.End()

	metadata, err := bmc.ResetSecureBootKeysFromInterfaces(ctx, c.registry().GetDriverInterfaces(), resetType)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// ResetSecureBootDatabaseKeys resets a single UEFI Secure Boot key database,
// leaving every other database - including PK - untouched.
func (c *Client) ResetSecureBootDatabaseKeys(ctx context.Context, database bmc.SecureBootDatabase, resetType bmc.ResetSecureBootDatabaseKeysType) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ResetSecureBootDatabaseKeys")
	defer span.End()

	metadata, err := bmc.ResetSecureBootDatabaseKeysFromInterfaces(ctx, c.registry().GetDriverInterfaces(), database, resetType)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// ImportSecureBootCertificate enrolls a PEM-encoded certificate into a single
// UEFI Secure Boot key database without disturbing any certificate already present.
func (c *Client) ImportSecureBootCertificate(ctx context.Context, database bmc.SecureBootDatabase, certificatePEM string) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ImportSecureBootCertificate")
	defer span.End()

	metadata, err := bmc.ImportSecureBootCertificateFromInterfaces(ctx, c.registry().GetDriverInterfaces(), database, certificatePEM)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// AllowCustomSecureBootKeys enables or disables the platform's out-of-band acceptance
// of custom UEFI Secure Boot keys. rebootRequired reports that the change is staged and
// takes effect only after a power cycle.
func (c *Client) AllowCustomSecureBootKeys(ctx context.Context, enable bool) (rebootRequired bool, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "AllowCustomSecureBootKeys")
	defer span.End()

	rebootRequired, metadata, err := bmc.AllowCustomSecureBootKeysFromInterfaces(ctx, c.registry().GetDriverInterfaces(), enable)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return rebootRequired, err
}

// GetChassisPowerMetrics returns the chassis power readings and the configured power cap.
func (c *Client) GetChassisPowerMetrics(ctx context.Context) (metrics bmc.ChassisPowerMetrics, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetChassisPowerMetrics")
	defer span.End()

	metrics, metadata, err := bmc.GetChassisPowerMetricsFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return metrics, err
}

// SetChassisPowerCap sets the chassis power cap in watts. A nil limitWatts clears the cap.
func (c *Client) SetChassisPowerCap(ctx context.Context, limitWatts *float64) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetChassisPowerCap")
	defer span.End()

	metadata, err := bmc.SetChassisPowerCapFromInterfaces(ctx, c.registry().GetDriverInterfaces(), limitWatts)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// GetChassisFanSpeeds returns the chassis fan readings.
func (c *Client) GetChassisFanSpeeds(ctx context.Context) (fans []bmc.ChassisFan, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetChassisFanSpeeds")
	defer span.End()

	fans, metadata, err := bmc.GetChassisFanSpeedsFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return fans, err
}

// GetChassisTemperatures returns the chassis temperature sensor readings.
func (c *Client) GetChassisTemperatures(ctx context.Context) (temperatures []bmc.ChassisTemperature, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetChassisTemperatures")
	defer span.End()

	temperatures, metadata, err := bmc.GetChassisTemperaturesFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return temperatures, err
}

// GetManagerHTTPSCertificates returns the certificates installed for the manager HTTPS endpoint.
func (c *Client) GetManagerHTTPSCertificates(ctx context.Context) (certificates []bmc.Certificate, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetManagerHTTPSCertificates")
	defer span.End()

	certificates, metadata, err := bmc.GetManagerHTTPSCertificatesFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return certificates, err
}

// GenerateManagerHTTPSCSR generates a certificate signing request for the manager HTTPS endpoint
// and returns it PEM-encoded; the BMC keeps the private key.
func (c *Client) GenerateManagerHTTPSCSR(ctx context.Context, req *bmc.CSRRequest) (csrPEM string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GenerateManagerHTTPSCSR")
	defer span.End()

	csrPEM, metadata, err := bmc.GenerateManagerHTTPSCSRFromInterfaces(ctx, req, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return csrPEM, err
}

// ReplaceManagerHTTPSCertificate replaces the certificate installed for the manager HTTPS endpoint
// with the given PEM-encoded certificate.
func (c *Client) ReplaceManagerHTTPSCertificate(ctx context.Context, certificatePEM string) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ReplaceManagerHTTPSCertificate")
	defer span.End()

	metadata, err := bmc.ReplaceManagerHTTPSCertificateFromInterfaces(ctx, certificatePEM, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// GetTasks returns the BMC task collection (TaskService/Tasks).
func (c *Client) GetTasks(ctx context.Context) (tasks []bmc.Task, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetTasks")
	defer span.End()

	tasks, metadata, err := bmc.GetTasksFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return tasks, err
}

// GetJobs returns the BMC job collection (JobService/Jobs).
func (c *Client) GetJobs(ctx context.Context) (jobs []bmc.Job, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetJobs")
	defer span.End()

	jobs, metadata, err := bmc.GetJobsFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return jobs, err
}

// GetManagerEthernetInterfaces returns the manager (BMC) ethernet interfaces: MAC, addresses,
// VLAN and link state.
func (c *Client) GetManagerEthernetInterfaces(ctx context.Context) (interfaces []bmc.ManagerEthernetInterface, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetManagerEthernetInterfaces")
	defer span.End()

	interfaces, metadata, err := bmc.GetManagerEthernetInterfacesFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return interfaces, err
}

// GetManagerNetworkProtocol returns the manager network protocol resource: the BMC host name and
// the management services it reports, with their enabled state and port.
func (c *Client) GetManagerNetworkProtocol(ctx context.Context) (protocol *bmc.ManagerNetworkProtocol, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetManagerNetworkProtocol")
	defer span.End()

	protocol, metadata, err := bmc.GetManagerNetworkProtocolFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return protocol, err
}

// SetManagerNetworkService enables or disables a management service of the BMC, e.g.
// bmc.ServiceIPMI or bmc.ServiceSSH. A non-nil port also changes the service port.
func (c *Client) SetManagerNetworkService(ctx context.Context, service bmc.ManagerNetworkServiceName, enabled bool, port *int) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetManagerNetworkService")
	defer span.End()

	metadata, err := bmc.SetManagerNetworkServiceFromInterfaces(ctx, c.registry().GetDriverInterfaces(), service, enabled, port)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// SetManagerNTPServers replaces the NTP server list of the BMC; an empty list clears it. It does
// not enable the NTP service, see SetManagerNetworkService.
func (c *Client) SetManagerNTPServers(ctx context.Context, servers []string) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SetManagerNTPServers")
	defer span.End()

	metadata, err := bmc.SetManagerNTPServersFromInterfaces(ctx, c.registry().GetDriverInterfaces(), servers)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// UpdateManagerEthernetInterface applies the update to the BMC ethernet interface with the given ID
// (as reported by GetManagerEthernetInterfaces, e.g. "NIC.1" or "eth0"). Fields of the update that
// are nil are left as they are; the ones that are set are written in one request.
func (c *Client) UpdateManagerEthernetInterface(ctx context.Context, id string, update bmc.ManagerEthernetInterfaceUpdate) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "UpdateManagerEthernetInterface")
	defer span.End()

	metadata, err := bmc.UpdateManagerEthernetInterfaceFromInterfaces(ctx, c.registry().GetDriverInterfaces(), id, update)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// GetManagerSerialInterfaces returns the manager (BMC) serial interfaces: whether each is enabled
// and its bit rate, data bits, parity, stop bits and flow control.
func (c *Client) GetManagerSerialInterfaces(ctx context.Context) (interfaces []bmc.ManagerSerialInterface, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetManagerSerialInterfaces")
	defer span.End()

	interfaces, metadata, err := bmc.GetManagerSerialInterfacesFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return interfaces, err
}

// UpdateManagerSerialInterface applies the update to the BMC serial interface with the given ID (as
// reported by GetManagerSerialInterfaces, e.g. "1"). Fields of the update that are nil are left as
// they are; the ones that are set are written in one request.
func (c *Client) UpdateManagerSerialInterface(ctx context.Context, id string, update bmc.ManagerSerialInterfaceUpdate) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "UpdateManagerSerialInterface")
	defer span.End()

	metadata, err := bmc.UpdateManagerSerialInterfaceFromInterfaces(ctx, c.registry().GetDriverInterfaces(), id, update)
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// FirmwareInstall pass through library function to upload firmware and install firmware
func (c *Client) FirmwareInstall(ctx context.Context, component, operationApplyTime string, forceInstall bool, reader io.Reader) (taskID string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareInstall")
	defer span.End()

	taskID, metadata, err := bmc.FirmwareInstallFromInterfaces(ctx, component, operationApplyTime, forceInstall, reader, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return taskID, err
}

// FirmwareInstallStatus pass through library function to check firmware install status
//
// Note: this interface is to be deprecated in favor of a more generic FirmwareTaskStatus.
func (c *Client) FirmwareInstallStatus(ctx context.Context, installVersion, component, taskID string) (status string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareInstallStatus")
	defer span.End()

	status, metadata, err := bmc.FirmwareInstallStatusFromInterfaces(ctx, installVersion, component, taskID, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return status, err
}

// PostCode pass through library function to return the BIOS/UEFI POST code
func (c *Client) PostCode(ctx context.Context) (status string, code int, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "PostCode")
	defer span.End()

	status, code, metadata, err := bmc.GetPostCodeInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return status, code, err
}

// Screenshot captures and returns a screenshot of the host's console along with its image file type.
func (c *Client) Screenshot(ctx context.Context) (image []byte, fileType string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "Screenshot")
	defer span.End()

	image, fileType, metadata, err := bmc.ScreenshotFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return image, fileType, err
}

// ClearSystemEventLog clears the host's System Event Log (SEL).
func (c *Client) ClearSystemEventLog(ctx context.Context) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "ClearSystemEventLog")
	defer span.End()

	metadata, err := bmc.ClearSystemEventLogFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// MountFloppyImage mounts the given floppy image on the host.
func (c *Client) MountFloppyImage(ctx context.Context, image io.Reader) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "MountFloppyImage")
	defer span.End()

	metadata, err := bmc.MountFloppyImageFromInterfaces(ctx, image, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// UnmountFloppyImage unmounts a previously mounted floppy image from the host.
func (c *Client) UnmountFloppyImage(ctx context.Context) (err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "UnmountFloppyImage")
	defer span.End()

	metadata, err := bmc.UnmountFloppyImageFromInterfaces(ctx, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return err
}

// FirmwareInstallSteps return the order of actions required install firmware for a component.
func (c *Client) FirmwareInstallSteps(ctx context.Context, component string) (actions []constants.FirmwareInstallStep, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareInstallSteps")
	defer span.End()

	status, metadata, err := bmc.FirmwareInstallStepsFromInterfaces(ctx, component, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return status, err
}

// FirmwareUpload just uploads the firmware for install, it returns a task ID to verify the upload status.
func (c *Client) FirmwareUpload(ctx context.Context, component string, file *os.File) (uploadVerifyTaskID string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareUpload")
	defer span.End()

	uploadVerifyTaskID, metadata, err := bmc.FirmwareUploadFromInterfaces(ctx, component, file, c.Registry.GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return uploadVerifyTaskID, err
}

// FirmwareTaskStatus pass through library function to check firmware task statuses
func (c *Client) FirmwareTaskStatus(ctx context.Context, kind constants.FirmwareInstallStep, component, taskID, installVersion string) (state constants.TaskState, status string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareTaskStatus")
	defer span.End()

	state, status, metadata, err := bmc.FirmwareTaskStatusFromInterfaces(ctx, kind, component, taskID, installVersion, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return state, status, err
}

// FirmwareInstallUploaded kicks off firmware install for a firmware uploaded with FirmwareUpload.
func (c *Client) FirmwareInstallUploaded(ctx context.Context, component, uploadVerifyTaskID string) (installTaskID string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareInstallUploaded")
	defer span.End()

	installTaskID, metadata, err := bmc.FirmwareInstallerUploadedFromInterfaces(ctx, component, uploadVerifyTaskID, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return installTaskID, err
}

// FirmwareInstallUploadAndInitiate uploads the firmware from file and initiates its install, returning a task ID to track progress.
func (c *Client) FirmwareInstallUploadAndInitiate(ctx context.Context, component string, file *os.File) (taskID string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "FirmwareInstallUploadAndInitiate")
	defer span.End()

	taskID, metadata, err := bmc.FirmwareInstallUploadAndInitiateFromInterfaces(ctx, component, file, c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	metadata.RegisterSpanAttributes(c.Auth.Host, span)

	return taskID, err
}

// GetSystemEventLog queries for the SEL and returns the entries in an opinionated format.
func (c *Client) GetSystemEventLog(ctx context.Context) (entries bmc.SystemEventLogEntries, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetSystemEventLog")
	defer span.End()

	entries, metadata, err := bmc.GetSystemEventLogFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	return entries, err
}

// GetSystemEventLogRaw queries for the SEL and returns the raw response.
func (c *Client) GetSystemEventLogRaw(ctx context.Context) (eventlog string, err error) {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "GetSystemEventLogRaw")
	defer span.End()

	eventlog, metadata, err := bmc.GetSystemEventLogRawFromInterfaces(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)
	return eventlog, err
}

// SendNMI tells the BMC to issue an NMI to the device
func (c *Client) SendNMI(ctx context.Context) error {
	ctx, span := c.traceprovider.Tracer(pkgName).Start(ctx, "SendNMI")
	defer span.End()

	metadata, err := bmc.SendNMIFromInterface(ctx, c.perProviderTimeout(ctx), c.registry().GetDriverInterfaces())
	c.setMetadata(metadata)

	return err
}
