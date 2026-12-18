// Package main demonstrates reading the BMC network configuration with bmclib: the manager
// ethernet interfaces and the management services (protocols) the BMC reports.
//
// With -set-service or -ntp-servers it first changes the manager network protocol resource:
//
//	manager-network -host ... -set-service IPMI -enabled=false
//	manager-network -host ... -set-service SSH -enabled=true -port 2222
//	manager-network -host ... -ntp-servers 10.0.0.1,10.0.0.2
//
// With -interface and -set-hostname, -set-name-servers, -set-dhcpv4, -set-vlan, -vlan-id or
// -set-ipv4 it changes that manager ethernet interface; given together, the properties are sent
// in one update:
//
//	manager-network -host ... -interface NIC.1 -set-hostname bmc-r12-u07
//	manager-network -host ... -interface NIC.1 -set-name-servers 10.0.0.2,2001:db8::53
//	manager-network -host ... -interface NIC.1 -set-hostname bmc-r12-u07 -set-name-servers 10.0.0.2
//	manager-network -host ... -interface NIC.1 -set-dhcpv4=true
//	manager-network -host ... -interface NIC.1 -set-vlan=true -vlan-id 285
//	manager-network -host ... -interface NIC.1 -set-vlan=false
//	manager-network -host ... -interface NIC.1 -set-dhcpv4=false -set-ipv4 10.0.0.5/24 -ipv4-gateway 10.0.0.1
//
// Disabling the service this example connects through (HTTPS) cuts it off from the BMC, and so
// can a DHCPv4, VLAN or static address change on the interface it connects to.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/netip"
	"strings"
	"time"

	logrusr "github.com/bombsimon/logrusr/v2"
	"github.com/jacobweinstock/registrar"
	"github.com/sirupsen/logrus"

	bmclib "github.com/bmc-toolbox/bmclib/v2"
	"github.com/bmc-toolbox/bmclib/v2/bmc"
	"github.com/bmc-toolbox/bmclib/v2/providers"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Command line option flag parsing
	user := flag.String("user", "", "Username to login with")
	pass := flag.String("password", "", "Password to login with")
	host := flag.String("host", "", "BMC hostname to connect to")
	setService := flag.String("set-service", "", "Service to enable or disable (HTTP, HTTPS, SSH, Telnet, IPMI, SNMP, NTP, KVMIP, VirtualMedia, SSDP)")
	enabled := flag.Bool("enabled", true, "With -set-service: the enabled state to set")
	port := flag.Int("port", 0, "With -set-service: the port to set; 0 leaves the port as is")
	ntpServers := flag.String("ntp-servers", "", "Comma separated NTP servers to set; an empty value clears the list")
	iface := flag.String("interface", "", "ID of the manager ethernet interface to change with the -set-* flags and -vlan-id, e.g. NIC.1 or eth0")
	setHostName := flag.String("set-hostname", "", "Host name to set on the manager ethernet interface given with -interface")
	nameServers := flag.String("set-name-servers", "", "Comma separated static DNS server addresses to set on the interface given with -interface; an empty value clears the list")
	dhcpv4Enabled := flag.Bool("set-dhcpv4", false, "Enable (-set-dhcpv4=true) or disable (-set-dhcpv4=false) DHCPv4 on the interface given with -interface")
	vlanEnabled := flag.Bool("set-vlan", false, "Enable (-set-vlan=true) or disable (-set-vlan=false) the VLAN of the interface given with -interface")
	vlanID := flag.Int("vlan-id", 0, "VLAN ID, 1 to 4094, to set on the interface given with -interface")
	staticIPv4 := flag.String("set-ipv4", "", "Static IPv4 address with its prefix length, e.g. 10.0.0.5/24, to set on the interface given with -interface; an empty value clears the static addresses")
	ipv4Gateway := flag.String("ipv4-gateway", "", "With -set-ipv4: the IPv4 default gateway; empty sets no gateway")

	flag.Parse()

	// Logger configuration
	l := logrus.New()
	l.Level = logrus.DebugLevel
	logger := logrusr.New(l)

	// Validate required parameters
	if *host == "" || *user == "" || *pass == "" {
		l.Fatal("required host/user/pass parameters not defined")
	}

	// bmclib client abstraction
	clientOpts := []bmclib.Option{bmclib.WithLogger(logger)}
	client := bmclib.NewClient(*host, *user, *pass, clientOpts...)

	// -ntp-servers "", -set-name-servers "" and -set-ipv4 "" clear the list, and -set-dhcpv4=false
	// and -set-vlan=false are requests too, so the flag being given matters, not its value
	setNTPServers, setNameServers, setDHCPv4, setVLAN, setVLANID, setStaticIPv4 := false, false, false, false, false, false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "ntp-servers":
			setNTPServers = true
		case "set-name-servers":
			setNameServers = true
		case "set-dhcpv4":
			setDHCPv4 = true
		case "set-vlan":
			setVLAN = true
		case "vlan-id":
			setVLANID = true
		case "set-ipv4":
			setStaticIPv4 = true
		}
	})

	if (*setHostName != "" || setNameServers || setDHCPv4 || setVLAN || setVLANID || setStaticIPv4) && *iface == "" {
		l.Fatal("-set-hostname, -set-name-servers, -set-dhcpv4, -set-vlan, -vlan-id and -set-ipv4 require -interface")
	}
	if *ipv4Gateway != "" && *staticIPv4 == "" {
		l.Fatal("-ipv4-gateway requires -set-ipv4 with an address")
	}

	// The update carries only what was asked for: a nil field is left as it is on the BMC
	var update bmc.ManagerEthernetInterfaceUpdate
	if *setHostName != "" {
		update.HostName = setHostName
	}
	if setNameServers {
		// The name servers are typed addresses, so a host name is refused here, before the BMC is
		// contacted. A pointer to an empty list clears the list.
		staticNameServers := []netip.Addr{}
		if *nameServers != "" {
			for _, server := range strings.Split(*nameServers, ",") {
				addr, err := netip.ParseAddr(strings.TrimSpace(server))
				if err != nil {
					l.Fatal(err)
				}
				staticNameServers = append(staticNameServers, addr)
			}
		}
		update.StaticNameServers = &staticNameServers
	}
	if setDHCPv4 {
		update.DHCPv4Enabled = dhcpv4Enabled
	}
	if setVLAN {
		update.VLANEnabled = vlanEnabled
	}
	if setVLANID {
		update.VLANID = vlanID
	}
	if setStaticIPv4 {
		// The list replaces the static addresses of the interface; a pointer to an empty list
		// clears them. The prefix carries the host address and the length of its subnet mask.
		staticAddresses := []bmc.ManagerIPv4StaticAddress{}
		if *staticIPv4 != "" {
			address, err := netip.ParsePrefix(*staticIPv4)
			if err != nil {
				l.Fatal(err)
			}
			static := bmc.ManagerIPv4StaticAddress{Address: address}
			if *ipv4Gateway != "" {
				if static.Gateway, err = netip.ParseAddr(*ipv4Gateway); err != nil {
					l.Fatal(err)
				}
			}
			staticAddresses = append(staticAddresses, static)
		}
		update.IPv4StaticAddresses = &staticAddresses
	}
	updateInterface := *iface != "" && update != (bmc.ManagerEthernetInterfaceUpdate{})

	// Filter to providers that can read, and when asked change, the manager network configuration
	features := []registrar.Feature{
		providers.FeatureGetManagerEthernetInterfaces,
		providers.FeatureGetManagerNetworkProtocol,
	}
	if *setService != "" {
		features = append(features, providers.FeatureSetManagerNetworkService)
	}
	if setNTPServers {
		features = append(features, providers.FeatureSetManagerNTPServers)
	}
	if updateInterface {
		features = append(features, providers.FeatureUpdateManagerEthernetInterface)
	}
	client.Registry.Drivers = client.Registry.Supports(features...)

	err := client.Open(ctx)
	if err != nil {
		l.Fatal(err, "bmc login failed")
	}

	defer func() { _ = client.Close(ctx) }()

	if *setService != "" {
		var servicePort *int
		if *port != 0 {
			servicePort = port
		}
		if err := client.SetManagerNetworkService(ctx, bmc.ManagerNetworkServiceName(*setService), *enabled, servicePort); err != nil {
			l.Fatal(err)
		}
		fmt.Printf("Service %s: enabled=%t port=%s requested\n", *setService, *enabled, intOrDash(servicePort))
	}

	if setNTPServers {
		var servers []string
		if *ntpServers != "" {
			servers = strings.Split(*ntpServers, ",")
		}
		if err := client.SetManagerNTPServers(ctx, servers); err != nil {
			l.Fatal(err)
		}
		fmt.Printf("NTP servers: %s requested\n", strings.Join(servers, ", "))
	}

	if updateInterface {
		// Everything set in the update goes to the BMC in one request
		if err := client.UpdateManagerEthernetInterface(ctx, *iface, update); err != nil {
			l.Fatal(err)
		}
		if update.HostName != nil {
			fmt.Printf("Interface %s: host name %s requested\n", *iface, *update.HostName)
		}
		if update.StaticNameServers != nil {
			fmt.Printf("Interface %s: name servers %v requested\n", *iface, *update.StaticNameServers)
		}
		if update.DHCPv4Enabled != nil {
			fmt.Printf("Interface %s: DHCPv4 enabled=%t requested\n", *iface, *update.DHCPv4Enabled)
		}
		if update.VLANEnabled != nil {
			fmt.Printf("Interface %s: VLAN enabled=%t requested\n", *iface, *update.VLANEnabled)
		}
		if update.VLANID != nil {
			fmt.Printf("Interface %s: VLAN ID %d requested\n", *iface, *update.VLANID)
		}
	}

	// A BMC may apply the change after answering the request, so what is read back below can
	// still show the previous state.
	interfaces, err := client.GetManagerEthernetInterfaces(ctx)
	if err != nil {
		l.Fatal(err)
	}

	fmt.Println("Manager ethernet interfaces:")
	for i := range interfaces {
		eth := &interfaces[i]
		fmt.Printf("  %-8s hostname=%s mac=%s enabled=%t link=%s speed=%s mtu=%s dhcpv4=%t vlan=%s\n",
			eth.ID, eth.HostName, eth.MACAddress, eth.Enabled, eth.LinkStatus, intOrDash(eth.SpeedMbps), intOrDash(eth.MTUSize), eth.DHCPv4Enabled, vlan(eth))
		for _, a := range eth.IPv4Addresses {
			fmt.Printf("           ipv4 %s/%s gw=%s (%s)\n", a.Address, a.SubnetMask, a.Gateway, a.Origin)
		}
		for _, a := range eth.IPv4StaticAddresses {
			fmt.Printf("           ipv4 %s/%s gw=%s (static configuration)\n", a.Address, a.SubnetMask, a.Gateway)
		}
		for _, a := range eth.IPv6Addresses {
			fmt.Printf("           ipv6 %s/%d (%s)\n", a.Address, a.PrefixLength, a.Origin)
		}
		if len(eth.NameServers) > 0 {
			fmt.Printf("           dns  %s\n", strings.Join(eth.NameServers, ", "))
		}
		if len(eth.StaticNameServers) > 0 {
			fmt.Printf("           dns  %s (static)\n", strings.Join(eth.StaticNameServers, ", "))
		}
	}

	protocol, err := client.GetManagerNetworkProtocol(ctx)
	if err != nil {
		l.Fatal(err)
	}

	fmt.Printf("Manager network protocol: hostname=%s fqdn=%s ntp=%s\n", protocol.HostName, protocol.FQDN, strings.Join(protocol.NTPServers, ", "))
	for _, s := range protocol.Services {
		fmt.Printf("  %-13s enabled=%-5t port=%s\n", s.Name, s.Enabled, intOrDash(s.Port))
	}
}

func intOrDash(v *int) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprint(*v)
}

func vlan(eth *bmc.ManagerEthernetInterface) string {
	if !eth.VLANEnabled {
		return "off"
	}
	return fmt.Sprint(eth.VLANID)
}
