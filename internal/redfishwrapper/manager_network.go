package redfishwrapper

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"

	"github.com/stmcginnis/gofish/schemas"

	"github.com/bmc-toolbox/bmclib/v2/bmc"
	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// GetManagerEthernetInterfaces returns the ethernet interfaces of the first manager whose
// EthernetInterfaces collection has members. Errors raised while collecting, including a collection
// or member the BMC advertises but does not serve, are returned to the caller.
func (c *Client) GetManagerEthernetInterfaces(ctx context.Context) ([]bmc.ManagerEthernetInterface, error) {
	members, _, err := c.managerEthernetInterfaces(ctx)
	if err != nil {
		return nil, err
	}

	interfaces := make([]bmc.ManagerEthernetInterface, 0, len(members))
	for _, member := range members {
		interfaces = append(interfaces, toManagerEthernetInterface(member))
	}

	return interfaces, nil
}

// GetManagerNetworkProtocol returns the network protocol resource of the first manager that links
// one: the BMC host name and the management services it reports. Errors raised while collecting
// are returned to the caller.
func (c *Client) GetManagerNetworkProtocol(ctx context.Context) (*bmc.ManagerNetworkProtocol, error) {
	np, managerID, err := c.managerNetworkProtocol(ctx)
	if err != nil {
		return nil, err
	}

	protocol, err := toManagerNetworkProtocol(np)
	if err != nil {
		return nil, fmt.Errorf("manager %s NetworkProtocol: %w", managerID, err)
	}

	return protocol, nil
}

// SetManagerNetworkService enables or disables a service of the manager network protocol resource
// and, with a non-nil port, sets its port. Only the named service is sent. A service the resource
// does not report is refused rather than written blindly.
func (c *Client) SetManagerNetworkService(ctx context.Context, service bmc.ManagerNetworkServiceName, enabled bool, port *int) error {
	if port != nil && (*port < 1 || *port > 65535) {
		return fmt.Errorf("service %s: port %d is out of range", service, *port)
	}

	np, managerID, err := c.managerNetworkProtocol(ctx)
	if err != nil {
		return err
	}

	present, err := resourceProperties(np.RawData)
	if err != nil {
		return fmt.Errorf("manager %s NetworkProtocol: %w", managerID, err)
	}

	known := false
	for _, s := range managerNetworkServices(np) {
		if s.name == service {
			known = true
			break
		}
	}
	if !known || !present[string(service)] {
		return fmt.Errorf("%w: %s", bmclibErrs.ErrManagerNetworkServiceNotFound, service)
	}

	settings := map[string]any{"ProtocolEnabled": enabled}
	if port != nil {
		settings["Port"] = *port
	}

	return c.patchManagerNetworkProtocol(ctx, np, map[string]any{string(service): settings})
}

// SetManagerNTPServers replaces the NTP server list of the manager network protocol resource. An
// empty list clears it. The enabled state of the NTP service is left as is.
func (c *Client) SetManagerNTPServers(ctx context.Context, servers []string) error {
	np, _, err := c.managerNetworkProtocol(ctx)
	if err != nil {
		return err
	}

	// A nil slice would be sent as null, which a BMC may read as "leave unchanged".
	if servers == nil {
		servers = []string{}
	}

	return c.patchManagerNetworkProtocol(ctx, np, map[string]any{
		"NTP": map[string]any{"NTPServers": servers},
	})
}

// UpdateManagerEthernetInterface applies the update to the ethernet interface with the given
// resource ID of the BMC that manages the selected system. The properties set in the update are
// sent in one PATCH; one the interface already has as requested is left out, and an update that
// changes nothing sends no request. A property the interface does not report is not written: the
// update is refused with ErrManagerEthernetInterfacePropertyNotFound and nothing is sent.
//
// The interface is looked up on the manager of type BMC only (see bmcManager): unlike a read, a
// write is refused rather than sent to a manager picked by its position in the collection.
func (c *Client) UpdateManagerEthernetInterface(ctx context.Context, id string, update bmc.ManagerEthernetInterfaceUpdate) error {
	// Checked before any request; bmc.UpdateManagerEthernetInterfaceFromInterfaces does the same
	// for a client, this covers a provider called directly.
	if id == "" {
		return fmt.Errorf("%w: ID is empty", bmclibErrs.ErrManagerEthernetInterfaceNotFound)
	}
	if err := update.Validate(); err != nil {
		return fmt.Errorf("interface %s: %w", id, err)
	}

	eth, err := c.bmcEthernetInterface(ctx, id)
	if err != nil {
		return err
	}

	if update.HostName != nil {
		eth.HostName = *update.HostName
	}

	if update.StaticNameServers != nil {
		// Never nil: a nil slice would be sent as null, which a BMC may read as "leave unchanged".
		nameServers := make([]string, 0, len(*update.StaticNameServers))
		for _, server := range *update.StaticNameServers {
			nameServers = append(nameServers, server.Unmap().String())
		}

		// gofish compares the property with reflect.DeepEqual, for which a list the BMC omits or
		// reports as null differs from an empty one. Clearing a list that is already empty must
		// send nothing: a BMC without the property may answer 400 to it.
		if len(eth.StaticNameServers) > 0 || len(nameServers) > 0 {
			eth.StaticNameServers = nameServers
		}
	}

	if update.DHCPv4Enabled != nil {
		if err := requireEthernetInterfaceProperty(eth, "DHCPv4"); err != nil {
			return err
		}
		eth.DHCPv4.DHCPEnabled = *update.DHCPv4Enabled
	}

	if update.VLANEnabled != nil || update.VLANID != nil {
		if err := requireEthernetInterfaceProperty(eth, "VLAN"); err != nil {
			return err
		}
		if update.VLANEnabled != nil {
			eth.VLAN.VLANEnable = *update.VLANEnabled
		}
		if update.VLANID != nil {
			// Validate has checked the range.
			eth.VLAN.VLANID = uint16(*update.VLANID)
		}
	}

	if update.IPv4StaticAddresses != nil {
		addresses := toIPv4StaticAddresses(*update.IPv4StaticAddresses)

		// A BMC without the property takes static addresses some other way; clearing what it does
		// not report is nothing to do.
		if len(addresses) > 0 {
			if err := requireEthernetInterfaceProperty(eth, "IPv4StaticAddresses"); err != nil {
				return err
			}
		}

		// gofish compares the property with reflect.DeepEqual. The entries a BMC reports may carry
		// AddressOrigin or Oem and spell "no gateway" as 0.0.0.0, so the same addresses would
		// differ and be written again; they are compared by value here.
		if !sameIPv4StaticAddresses(eth.IPv4StaticAddresses, addresses) {
			eth.IPv4StaticAddresses = addresses
		}
	}

	return c.updateManagerEthernetInterface(eth)
}

// toIPv4StaticAddresses renders the static addresses as Redfish entries with Address, SubnetMask
// and, when one is given, Gateway. The result is never nil: a nil slice would be sent as null.
func toIPv4StaticAddresses(addresses []bmc.ManagerIPv4StaticAddress) []schemas.IPv4Address {
	out := make([]schemas.IPv4Address, 0, len(addresses))
	for _, a := range addresses {
		// Validate has checked that the address is IPv4.
		entry := schemas.IPv4Address{
			Address:    a.Address.Addr().String(),
			SubnetMask: net.IP(net.CIDRMask(a.Address.Bits(), 32)).String(),
		}
		if a.Gateway.IsValid() {
			entry.Gateway = a.Gateway.Unmap().String()
		}
		out = append(out, entry)
	}

	return out
}

// sameIPv4StaticAddresses reports whether the entries the BMC reports configure the same
// addresses, subnet masks and gateways, in the same order, as the wanted ones. An entry the BMC
// reports with a value that is not an address never matches.
func sameIPv4StaticAddresses(reported, wanted []schemas.IPv4Address) bool {
	if len(reported) != len(wanted) {
		return false
	}

	for i := range reported {
		if !sameIPv4Value(reported[i].Address, wanted[i].Address, false) ||
			!sameIPv4Value(reported[i].SubnetMask, wanted[i].SubnetMask, false) ||
			!sameIPv4Value(reported[i].Gateway, wanted[i].Gateway, true) {
			return false
		}
	}

	return true
}

// sameIPv4Value compares two IPv4 addresses in text form by value. With optional set, an empty or
// unspecified (0.0.0.0) value stands for "none" on either side.
func sameIPv4Value(reported, wanted string, optional bool) bool {
	parse := func(s string) (netip.Addr, bool) {
		if optional && s == "" {
			return netip.Addr{}, true
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return netip.Addr{}, false
		}
		if optional && addr.IsUnspecified() {
			return netip.Addr{}, true
		}

		return addr.Unmap(), true
	}

	a, ok := parse(reported)
	if !ok {
		return false
	}
	b, ok := parse(wanted)

	return ok && a == b
}

// managerEthernetInterfaces returns the EthernetInterface resources of the first manager whose
// EthernetInterfaces collection has members, with the ID of that manager. A manager without the
// link, or with an empty collection, is skipped; an error raised while collecting is returned.
func (c *Client) managerEthernetInterfaces(ctx context.Context) ([]*schemas.EthernetInterface, string, error) {
	managers, err := c.Managers(ctx)
	if err != nil {
		return nil, "", err
	}

	for _, m := range managers {
		if m == nil {
			continue
		}

		members, err := m.EthernetInterfaces()
		if err != nil {
			return nil, "", fmt.Errorf("manager %s EthernetInterfaces: %w", m.ID, err)
		}

		interfaces := make([]*schemas.EthernetInterface, 0, len(members))
		for _, member := range members {
			if member == nil {
				continue
			}
			interfaces = append(interfaces, member)
		}
		if len(interfaces) == 0 {
			continue
		}

		return interfaces, m.ID, nil
	}

	return nil, "", bmclibErrs.ErrManagerEthernetInterfacesNotFound
}

// bmcEthernetInterface returns the EthernetInterface resource with the given ID of the BMC that
// manages the selected system.
func (c *Client) bmcEthernetInterface(ctx context.Context, id string) (*schemas.EthernetInterface, error) {
	manager, err := c.bmcManager(ctx)
	if err != nil {
		return nil, err
	}
	if manager == nil {
		return nil, fmt.Errorf("%w: no manager of type BMC manages the selected system", bmclibErrs.ErrManagerEthernetInterfacesNotFound)
	}

	members, err := manager.EthernetInterfaces()
	if err != nil {
		return nil, fmt.Errorf("manager %s EthernetInterfaces: %w", manager.ID, err)
	}

	found := false
	for _, eth := range members {
		if eth == nil {
			continue
		}
		if eth.ID == id {
			return eth, nil
		}
		found = true
	}
	if !found {
		return nil, fmt.Errorf("%w: manager %s", bmclibErrs.ErrManagerEthernetInterfacesNotFound, manager.ID)
	}

	return nil, fmt.Errorf("%w: manager %s, ID %q", bmclibErrs.ErrManagerEthernetInterfaceNotFound, manager.ID, id)
}

// requireEthernetInterfaceProperty returns ErrManagerEthernetInterfacePropertyNotFound when the
// resource document of eth does not carry the property.
//
// gofish decodes an absent property into a zero value, so without this check a request for that
// zero value (DHCP off, VLAN off) would send nothing and report success.
func requireEthernetInterfaceProperty(eth *schemas.EthernetInterface, property string) error {
	present, err := resourceProperties(eth.RawData)
	if err != nil {
		return fmt.Errorf("interface %s: %w", eth.ID, err)
	}
	if !present[property] {
		return fmt.Errorf("%w: interface %s, %s", bmclibErrs.ErrManagerEthernetInterfacePropertyNotFound, eth.ID, property)
	}

	return nil
}

// updateManagerEthernetInterface writes the properties changed on eth since it was read. gofish
// PATCHes only those and sends the resource ETag in If-Match unless ETag matching is disabled for
// the client; it returns an error for any non-2xx response, carrying the BMC's error body.
func (c *Client) updateManagerEthernetInterface(eth *schemas.EthernetInterface) error {
	eth.DisableEtagMatch(c.disableEtagMatch)

	if err := eth.Update(); err != nil {
		return fmt.Errorf("%w: interface %s: %w", bmclibErrs.ErrManagerEthernetInterfaceSet, eth.ID, err)
	}

	return nil
}

// managerNetworkProtocol returns the NetworkProtocol resource of the first manager that links one,
// with the ID of that manager. A manager without the link, or whose link answers 404, is skipped.
func (c *Client) managerNetworkProtocol(ctx context.Context) (*schemas.ManagerNetworkProtocol, string, error) {
	managers, err := c.Managers(ctx)
	if err != nil {
		return nil, "", err
	}

	for _, m := range managers {
		if m == nil {
			continue
		}

		np, err := m.NetworkProtocol()
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, "", fmt.Errorf("manager %s NetworkProtocol: %w", m.ID, err)
		}
		if np == nil {
			continue
		}

		return np, m.ID, nil
	}

	return nil, "", bmclibErrs.ErrManagerNetworkProtocolNotFound
}

// patchManagerNetworkProtocol PATCHes the given properties of the NetworkProtocol resource.
//
// gofish's ManagerNetworkProtocol.Update() writes IPv6AddressGenerationMode only, so the service
// properties are sent with an explicit PATCH. As Update() does, it sends the resource ETag in
// If-Match unless ETag matching is disabled for the client.
func (c *Client) patchManagerNetworkProtocol(ctx context.Context, np *schemas.ManagerNetworkProtocol, payload map[string]any) error {
	var headers map[string]string
	if np.ODataEtag != "" && !c.disableEtagMatch {
		headers = map[string]string{"If-Match": np.ODataEtag}
	}

	// gofish returns an error for any non-2xx response, carrying the BMC's error body.
	resp, err := c.PatchWithHeaders(ctx, np.ODataID, payload, headers)
	if err != nil {
		return fmt.Errorf("%w: %s", bmclibErrs.ErrManagerNetworkProtocolSet, err.Error())
	}
	_ = resp.Body.Close()

	return nil
}

// toManagerEthernetInterface maps a Redfish EthernetInterface to the bmclib representation.
func toManagerEthernetInterface(eth *schemas.EthernetInterface) bmc.ManagerEthernetInterface {
	out := bmc.ManagerEthernetInterface{
		ID:                  eth.ID,
		Name:                eth.Name,
		MACAddress:          eth.MACAddress,
		PermanentMACAddress: eth.PermanentMACAddress,
		HostName:            eth.HostName,
		FQDN:                eth.FQDN,
		Enabled:             eth.InterfaceEnabled,
		LinkStatus:          string(eth.LinkStatus),
		DHCPv4Enabled:       eth.DHCPv4.DHCPEnabled,
		VLANEnabled:         eth.VLAN.VLANEnable,
		VLANID:              int(eth.VLAN.VLANID),
		Health:              string(eth.Status.Health),
		State:               string(eth.Status.State),
	}
	if eth.SpeedMbps != nil {
		speed := *eth.SpeedMbps
		out.SpeedMbps = &speed
	}
	if eth.MTUSize != nil {
		mtu := *eth.MTUSize
		out.MTUSize = &mtu
	}
	if len(eth.NameServers) > 0 {
		out.NameServers = append([]string(nil), eth.NameServers...)
	}
	if len(eth.StaticNameServers) > 0 {
		out.StaticNameServers = append([]string(nil), eth.StaticNameServers...)
	}
	out.IPv4Addresses = toManagerIPv4Addresses(eth.IPv4Addresses)
	out.IPv4StaticAddresses = toManagerIPv4Addresses(eth.IPv4StaticAddresses)
	for _, a := range eth.IPv6Addresses {
		out.IPv6Addresses = append(out.IPv6Addresses, bmc.ManagerIPv6Address{
			Address:      a.Address,
			PrefixLength: int(a.PrefixLength),
			Origin:       string(a.AddressOrigin),
		})
	}

	return out
}

// toManagerIPv4Addresses maps Redfish IPv4 addresses to the bmclib representation, nil for none.
func toManagerIPv4Addresses(addresses []schemas.IPv4Address) []bmc.ManagerIPv4Address {
	if len(addresses) == 0 {
		return nil
	}

	out := make([]bmc.ManagerIPv4Address, 0, len(addresses))
	for _, a := range addresses {
		out = append(out, bmc.ManagerIPv4Address{
			Address:    a.Address,
			SubnetMask: a.SubnetMask,
			Gateway:    a.Gateway,
			Origin:     string(a.AddressOrigin),
		})
	}

	return out
}

// toManagerNetworkProtocol maps a Redfish ManagerNetworkProtocol to the bmclib representation.
//
// gofish decodes every service into a value struct, so a service the BMC does not report and a
// disabled one look alike; the property names present in the resource document decide which
// services are listed, the values come from gofish.
func toManagerNetworkProtocol(np *schemas.ManagerNetworkProtocol) (*bmc.ManagerNetworkProtocol, error) {
	present, err := resourceProperties(np.RawData)
	if err != nil {
		return nil, err
	}

	out := &bmc.ManagerNetworkProtocol{
		HostName: np.HostName,
		FQDN:     np.FQDN,
	}
	if len(np.NTP.NTPServers) > 0 {
		out.NTPServers = append([]string(nil), np.NTP.NTPServers...)
	}
	for _, s := range managerNetworkServices(np) {
		if !present[string(s.name)] {
			continue
		}
		service := bmc.ManagerNetworkService{Name: s.name, Enabled: s.enabled}
		if s.port != nil {
			port := int(*s.port)
			service.Port = &port
		}
		out.Services = append(out.Services, service)
	}

	return out, nil
}

// managerNetworkService is a service of the NetworkProtocol resource as gofish decodes it.
type managerNetworkService struct {
	name    bmc.ManagerNetworkServiceName
	enabled bool
	port    *uint
}

// managerNetworkServices lists the services bmclib handles, in the order they are reported.
func managerNetworkServices(np *schemas.ManagerNetworkProtocol) []managerNetworkService {
	return []managerNetworkService{
		{bmc.ServiceHTTP, np.HTTP.ProtocolEnabled, np.HTTP.Port},
		{bmc.ServiceHTTPS, np.HTTPS.ProtocolEnabled, np.HTTPS.Port},
		{bmc.ServiceSSH, np.SSH.ProtocolEnabled, np.SSH.Port},
		{bmc.ServiceTelnet, np.Telnet.ProtocolEnabled, np.Telnet.Port},
		{bmc.ServiceIPMI, np.IPMI.ProtocolEnabled, np.IPMI.Port},
		{bmc.ServiceSNMP, np.SNMP.ProtocolEnabled, np.SNMP.Port},
		{bmc.ServiceNTP, np.NTP.ProtocolEnabled, np.NTP.Port},
		{bmc.ServiceKVMIP, np.KVMIP.ProtocolEnabled, np.KVMIP.Port},
		{bmc.ServiceVirtualMedia, np.VirtualMedia.ProtocolEnabled, np.VirtualMedia.Port},
		{bmc.ServiceSSDP, np.SSDP.ProtocolEnabled, np.SSDP.Port},
	}
}

// resourceProperties reports which properties a resource document carries with a non-null value.
func resourceProperties(raw []byte) (map[string]bool, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("decoding resource: %w", err)
	}

	present := make(map[string]bool, len(document))
	for name, value := range document {
		present[name] = string(value) != "null"
	}

	return present, nil
}
