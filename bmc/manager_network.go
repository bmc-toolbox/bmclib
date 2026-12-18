package bmc

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// ManagerIPv4Address is an IPv4 address configured on a manager ethernet interface.
type ManagerIPv4Address struct {
	Address    string
	SubnetMask string
	Gateway    string
	// Origin is the Redfish AddressOrigin, e.g. "Static", "DHCP".
	Origin string
}

// ManagerIPv6Address is an IPv6 address configured on a manager ethernet interface.
type ManagerIPv6Address struct {
	Address      string
	PrefixLength int
	// Origin is the Redfish AddressOrigin, e.g. "Static", "DHCPv6", "LinkLocal", "SLAAC".
	Origin string
}

// ManagerEthernetInterface describes an ethernet interface of the manager (the BMC's own NIC).
type ManagerEthernetInterface struct {
	// ID is the Redfish EthernetInterface resource ID, e.g. "NIC.1" or "eth0".
	ID   string
	Name string
	// MACAddress is the currently configured MAC address, PermanentMACAddress the factory one.
	MACAddress          string
	PermanentMACAddress string
	HostName            string
	FQDN                string
	// Enabled is the Redfish InterfaceEnabled flag.
	Enabled bool
	// LinkStatus is the Redfish LinkStatus, e.g. "LinkUp", "LinkDown", "NoLink"; empty when not reported.
	LinkStatus string
	// SpeedMbps and MTUSize are nil when the BMC does not report them.
	SpeedMbps *int
	MTUSize   *int
	// IPv4Addresses and IPv6Addresses are the addresses currently assigned to the interface.
	IPv4Addresses []ManagerIPv4Address
	IPv6Addresses []ManagerIPv6Address
	// IPv4StaticAddresses are the statically configured IPv4 addresses, as the BMC reports them;
	// with DHCP enabled they may differ from the addresses in use. Empty when none are configured
	// or the BMC does not report the property.
	IPv4StaticAddresses []ManagerIPv4Address
	// DHCPv4Enabled reports whether IPv4 addressing is obtained through DHCP.
	DHCPv4Enabled bool
	// VLANEnabled and VLANID describe the VLAN tag of the interface; VLANID is 0 when untagged.
	VLANEnabled bool
	VLANID      int
	// NameServers are the DNS servers in use by the interface, whatever their source.
	NameServers []string
	// StaticNameServers are the statically configured DNS servers, as the BMC reports them, apart
	// from the ones it obtains through DHCP. Empty when none are configured or the BMC does not
	// report the property.
	StaticNameServers []string
	// Health and State are the Redfish Status fields.
	Health string
	State  string
}

// ManagerNetworkServiceName names a management service (protocol) of the manager network protocol
// resource. The value is the Redfish property name of the service.
type ManagerNetworkServiceName string

// The management services of the manager network protocol resource bmclib handles.
const (
	ServiceHTTP         ManagerNetworkServiceName = "HTTP"
	ServiceHTTPS        ManagerNetworkServiceName = "HTTPS"
	ServiceSSH          ManagerNetworkServiceName = "SSH"
	ServiceTelnet       ManagerNetworkServiceName = "Telnet"
	ServiceIPMI         ManagerNetworkServiceName = "IPMI"
	ServiceSNMP         ManagerNetworkServiceName = "SNMP"
	ServiceNTP          ManagerNetworkServiceName = "NTP"
	ServiceKVMIP        ManagerNetworkServiceName = "KVMIP"
	ServiceVirtualMedia ManagerNetworkServiceName = "VirtualMedia"
	ServiceSSDP         ManagerNetworkServiceName = "SSDP"
)

// ManagerNetworkService is one management service (protocol) of the manager network protocol
// resource.
type ManagerNetworkService struct {
	// Name is one of the Service* constants, e.g. ServiceHTTPS.
	Name ManagerNetworkServiceName
	// Enabled is the Redfish ProtocolEnabled flag.
	Enabled bool
	// Port is the service port; nil when the BMC does not report one.
	Port *int
}

// ManagerNetworkProtocol describes the manager network protocol resource: the host name of the
// BMC and the management services it exposes.
type ManagerNetworkProtocol struct {
	HostName string
	FQDN     string
	// NTPServers are the NTP servers configured on the BMC.
	NTPServers []string
	// Services lists only the services the BMC reports; a service absent from the resource is not
	// listed, a disabled one is listed with Enabled false.
	Services []ManagerNetworkService
}

// ManagerEthernetInterfacesGetter provides retrieval of the manager (BMC) ethernet interfaces.
type ManagerEthernetInterfacesGetter interface {
	GetManagerEthernetInterfaces(ctx context.Context) (interfaces []ManagerEthernetInterface, err error)
}

// ManagerNetworkProtocolGetter provides retrieval of the manager network protocol resource.
type ManagerNetworkProtocolGetter interface {
	GetManagerNetworkProtocol(ctx context.Context) (protocol *ManagerNetworkProtocol, err error)
}

type managerEthernetInterfacesGetterProvider struct {
	name string
	ManagerEthernetInterfacesGetter
}

type managerNetworkProtocolGetterProvider struct {
	name string
	ManagerNetworkProtocolGetter
}

func getManagerEthernetInterfaces(ctx context.Context, generic []managerEthernetInterfacesGetterProvider) (interfaces []ManagerEthernetInterface, metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerEthernetInterfacesGetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			interfaces, vErr := elem.GetManagerEthernetInterfaces(ctx)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return interfaces, metadata, nil
		}
	}

	return nil, metadata, multierror.Append(err, errors.New("failure to get manager ethernet interfaces"))
}

func getManagerNetworkProtocol(ctx context.Context, generic []managerNetworkProtocolGetterProvider) (protocol *ManagerNetworkProtocol, metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerNetworkProtocolGetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			protocol, vErr := elem.GetManagerNetworkProtocol(ctx)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return protocol, metadata, nil
		}
	}

	return nil, metadata, multierror.Append(err, errors.New("failure to get manager network protocol"))
}

// GetManagerEthernetInterfacesFromInterfaces identifies implementations of the
// ManagerEthernetInterfacesGetter interface and passes them to the getManagerEthernetInterfaces() wrapper.
func GetManagerEthernetInterfacesFromInterfaces(ctx context.Context, generic []interface{}) (interfaces []ManagerEthernetInterface, metadata Metadata, err error) {
	implementations := make([]managerEthernetInterfacesGetterProvider, 0)
	for _, elem := range generic {
		temp := managerEthernetInterfacesGetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerEthernetInterfacesGetter:
			temp.ManagerEthernetInterfacesGetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerEthernetInterfacesGetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return nil, metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerEthernetInterfacesGetter implementations found",
			),
		)
	}

	return getManagerEthernetInterfaces(ctx, implementations)
}

// GetManagerNetworkProtocolFromInterfaces identifies implementations of the
// ManagerNetworkProtocolGetter interface and passes them to the getManagerNetworkProtocol() wrapper.
func GetManagerNetworkProtocolFromInterfaces(ctx context.Context, generic []interface{}) (protocol *ManagerNetworkProtocol, metadata Metadata, err error) {
	implementations := make([]managerNetworkProtocolGetterProvider, 0)
	for _, elem := range generic {
		temp := managerNetworkProtocolGetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerNetworkProtocolGetter:
			temp.ManagerNetworkProtocolGetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerNetworkProtocolGetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return nil, metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerNetworkProtocolGetter implementations found",
			),
		)
	}

	return getManagerNetworkProtocol(ctx, implementations)
}

// ManagerNetworkServiceSetter enables or disables a management service of the manager and
// optionally changes its port.
type ManagerNetworkServiceSetter interface {
	// SetManagerNetworkService sets the enabled state of the named service, e.g. ServiceIPMI. A
	// non-nil port also changes the service port, a nil port leaves it as is.
	//
	// Disabling the service the caller is connected through (e.g. HTTPS) cuts the caller off.
	SetManagerNetworkService(ctx context.Context, service ManagerNetworkServiceName, enabled bool, port *int) (err error)
}

type managerNetworkServiceSetterProvider struct {
	name string
	ManagerNetworkServiceSetter
}

func setManagerNetworkService(ctx context.Context, generic []managerNetworkServiceSetterProvider, service ManagerNetworkServiceName, enabled bool, port *int) (metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerNetworkServiceSetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			vErr := elem.SetManagerNetworkService(ctx, service, enabled, port)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return metadata, nil
		}
	}

	return metadata, multierror.Append(err, errors.New("failure to set manager network service"))
}

// SetManagerNetworkServiceFromInterfaces identifies implementations of the
// ManagerNetworkServiceSetter interface and passes them to the setManagerNetworkService() wrapper.
func SetManagerNetworkServiceFromInterfaces(ctx context.Context, generic []interface{}, service ManagerNetworkServiceName, enabled bool, port *int) (metadata Metadata, err error) {
	implementations := make([]managerNetworkServiceSetterProvider, 0)
	for _, elem := range generic {
		temp := managerNetworkServiceSetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerNetworkServiceSetter:
			temp.ManagerNetworkServiceSetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerNetworkServiceSetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerNetworkServiceSetter implementations found",
			),
		)
	}

	return setManagerNetworkService(ctx, implementations, service, enabled, port)
}

// ManagerNTPServersSetter sets the NTP servers of the manager.
type ManagerNTPServersSetter interface {
	// SetManagerNTPServers replaces the NTP server list of the manager; an empty list clears it.
	// It does not enable or disable the NTP service, see ManagerNetworkServiceSetter.
	SetManagerNTPServers(ctx context.Context, servers []string) (err error)
}

type managerNTPServersSetterProvider struct {
	name string
	ManagerNTPServersSetter
}

func setManagerNTPServers(ctx context.Context, generic []managerNTPServersSetterProvider, servers []string) (metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerNTPServersSetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			vErr := elem.SetManagerNTPServers(ctx, servers)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return metadata, nil
		}
	}

	return metadata, multierror.Append(err, errors.New("failure to set manager NTP servers"))
}

// SetManagerNTPServersFromInterfaces identifies implementations of the ManagerNTPServersSetter
// interface and passes them to the setManagerNTPServers() wrapper.
func SetManagerNTPServersFromInterfaces(ctx context.Context, generic []interface{}, servers []string) (metadata Metadata, err error) {
	implementations := make([]managerNTPServersSetterProvider, 0)
	for _, elem := range generic {
		temp := managerNTPServersSetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerNTPServersSetter:
			temp.ManagerNTPServersSetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerNTPServersSetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerNTPServersSetter implementations found",
			),
		)
	}

	return setManagerNTPServers(ctx, implementations, servers)
}

// ManagerEthernetInterfaceUpdate is a set of changes to an ethernet interface of the manager. A
// nil field is left as it is on the BMC; every field that is set is written in one request, so
// properties that depend on each other change together.
type ManagerEthernetInterfaceUpdate struct {
	// HostName is the host name of the interface. It must not be empty.
	//
	// The BMC may announce the new name through DHCP and DNS; a certificate issued for the old
	// name stops matching.
	HostName *string
	// StaticNameServers replaces the static name server list, in the given order; a pointer to an
	// empty list clears it. Name servers the BMC obtains through DHCP are not affected. An address
	// must be specified and carry no zone; an IPv4-mapped IPv6 address is written as IPv4.
	StaticNameServers *[]netip.Addr
	// DHCPv4Enabled turns obtaining the IPv4 configuration of the interface through DHCP on or
	// off. An interface that does not report DHCPv4 is refused.
	//
	// Changing it on the interface the client connects through can cut the client off the BMC.
	DHCPv4Enabled *bool
	// VLANEnabled turns the VLAN tag of the interface on or off, and VLANID sets the tag, 1 to
	// 4094. Either can be set without the other: enabling keeps the configured ID, and an ID can
	// be set while the VLAN is off. An interface that does not report VLAN is refused.
	//
	// Changing them on the interface the client connects through can cut the client off the BMC.
	VLANEnabled *bool
	VLANID      *int
	// IPv4StaticAddresses replaces the static IPv4 addresses of the interface, in the given order;
	// a pointer to an empty list clears them. Addresses the BMC obtains through DHCP are not
	// affected, and whether the static ones are in use while DHCPv4 is on is up to the BMC. An
	// interface that does not report IPv4StaticAddresses is refused.
	//
	// Changing them on the interface the client connects through can cut the client off the BMC.
	IPv4StaticAddresses *[]ManagerIPv4StaticAddress
}

// ManagerIPv4StaticAddress is a static IPv4 address to configure on a manager ethernet interface.
type ManagerIPv4StaticAddress struct {
	// Address is the address of the interface with the prefix length of its subnet, e.g.
	// 10.0.0.5/24: the host address is written as given, the subnet mask is derived from the
	// prefix length, 1 to 32. It must be a specified IPv4 address.
	Address netip.Prefix
	// Gateway is the IPv4 default gateway. The zero value leaves the gateway out of the entry;
	// Redfish allows a gateway on one address of an interface only.
	Gateway netip.Addr
}

// Validate reports why the update cannot be sent to a BMC: nothing is set in it, or a value that
// is set is not usable.
func (u ManagerEthernetInterfaceUpdate) Validate() error {
	if u.HostName == nil && u.StaticNameServers == nil && u.DHCPv4Enabled == nil && u.VLANEnabled == nil && u.VLANID == nil && u.IPv4StaticAddresses == nil {
		return errors.New("the update sets no property")
	}

	if u.HostName != nil && *u.HostName == "" {
		return errors.New("host name is empty")
	}

	if u.StaticNameServers != nil {
		for i, server := range *u.StaticNameServers {
			if !server.IsValid() || server.Zone() != "" || server.Unmap().IsUnspecified() {
				return fmt.Errorf("name server %d is not a valid address", i)
			}
		}
	}

	// 0 and 4095 are reserved by IEEE 802.1Q.
	if u.VLANID != nil && (*u.VLANID < 1 || *u.VLANID > 4094) {
		return fmt.Errorf("VLAN ID %d is out of range", *u.VLANID)
	}

	if u.IPv4StaticAddresses != nil {
		for i, static := range *u.IPv4StaticAddresses {
			// A prefix length of 0 is no subnet; an IPv4-mapped IPv6 address is refused as well,
			// its prefix length counts IPv6 bits.
			addr := static.Address.Addr()
			if !static.Address.IsValid() || !addr.Is4() || addr.IsUnspecified() || static.Address.Bits() == 0 {
				return fmt.Errorf("IPv4 static address %d is not a valid IPv4 address with a prefix length", i)
			}

			if gateway := static.Gateway; gateway.IsValid() && (!gateway.Unmap().Is4() || gateway.Unmap().IsUnspecified()) {
				return fmt.Errorf("gateway of IPv4 static address %d is not a valid IPv4 address", i)
			}
		}
	}

	return nil
}

// ManagerEthernetInterfaceUpdater updates an ethernet interface of the manager.
type ManagerEthernetInterfaceUpdater interface {
	// UpdateManagerEthernetInterface applies the update to the manager ethernet interface with the
	// given resource ID, as reported in ManagerEthernetInterface.ID.
	UpdateManagerEthernetInterface(ctx context.Context, id string, update ManagerEthernetInterfaceUpdate) (err error)
}

type managerEthernetInterfaceUpdaterProvider struct {
	name string
	ManagerEthernetInterfaceUpdater
}

func updateManagerEthernetInterface(ctx context.Context, generic []managerEthernetInterfaceUpdaterProvider, id string, update ManagerEthernetInterfaceUpdate) (metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerEthernetInterfaceUpdater == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			vErr := elem.UpdateManagerEthernetInterface(ctx, id, update)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return metadata, nil
		}
	}

	return metadata, multierror.Append(err, errors.New("failure to update manager ethernet interface"))
}

// UpdateManagerEthernetInterfaceFromInterfaces identifies implementations of the
// ManagerEthernetInterfaceUpdater interface and passes them to the
// updateManagerEthernetInterface() wrapper.
//
// An empty ID or an update that does not validate is refused here, before any provider is tried:
// the input is no better for the next provider.
func UpdateManagerEthernetInterfaceFromInterfaces(ctx context.Context, generic []interface{}, id string, update ManagerEthernetInterfaceUpdate) (metadata Metadata, err error) {
	if id == "" {
		return metadata, fmt.Errorf("%w: ID is empty", bmclibErrs.ErrManagerEthernetInterfaceNotFound)
	}
	if err := update.Validate(); err != nil {
		return metadata, errors.WithMessagef(err, "interface %s", id)
	}

	implementations := make([]managerEthernetInterfaceUpdaterProvider, 0)
	for _, elem := range generic {
		temp := managerEthernetInterfaceUpdaterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerEthernetInterfaceUpdater:
			temp.ManagerEthernetInterfaceUpdater = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerEthernetInterfaceUpdater implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerEthernetInterfaceUpdater implementations found",
			),
		)
	}

	return updateManagerEthernetInterface(ctx, implementations, id, update)
}
