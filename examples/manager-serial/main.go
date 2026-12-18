// Package main demonstrates reading the serial interfaces of the BMC with bmclib.
//
// With -interface and -set-enabled, -bit-rate, -data-bits, -parity, -stop-bits or -flow-control it
// first changes that serial interface; given together, the settings are sent in one update:
//
//	manager-serial -host ... -interface 1 -bit-rate 57600
//	manager-serial -host ... -interface 1 -bit-rate 115200 -data-bits 8 -parity None -stop-bits 1 -flow-control None
//	manager-serial -host ... -interface 1 -set-enabled=false
//
// A setting the other end of the line does not share cuts the serial console, and Serial Over LAN
// with it, until the two agree again.
package main

import (
	"context"
	"flag"
	"fmt"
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
	iface := flag.String("interface", "", "ID of the manager serial interface to change with the flags below, e.g. 1")
	enabled := flag.Bool("set-enabled", true, "Enable (-set-enabled=true) or disable (-set-enabled=false) the interface given with -interface")
	bitRate := flag.String("bit-rate", "", "Bit rate to set: 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200 or 230400")
	dataBits := flag.String("data-bits", "", "Data bits to set: 5, 6, 7 or 8")
	parity := flag.String("parity", "", "Parity to set: None, Even, Odd, Mark or Space")
	stopBits := flag.String("stop-bits", "", "Stop bits to set: 1 or 2")
	flowControl := flag.String("flow-control", "", "Flow control to set: None, Software or Hardware")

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

	// -set-enabled=false is a request too, so the flag being given matters, not its value
	setEnabled := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "set-enabled" {
			setEnabled = true
		}
	})

	// The update carries only what was asked for: a nil field is left as it is on the BMC. The
	// values are typed; one that is none of the constants is refused before the BMC is contacted.
	var update bmc.ManagerSerialInterfaceUpdate
	if setEnabled {
		update.Enabled = enabled
	}
	if *bitRate != "" {
		v := bmc.ManagerSerialBitRate(*bitRate)
		update.BitRate = &v
	}
	if *dataBits != "" {
		v := bmc.ManagerSerialDataBits(*dataBits)
		update.DataBits = &v
	}
	if *parity != "" {
		v := bmc.ManagerSerialParity(*parity)
		update.Parity = &v
	}
	if *stopBits != "" {
		v := bmc.ManagerSerialStopBits(*stopBits)
		update.StopBits = &v
	}
	if *flowControl != "" {
		v := bmc.ManagerSerialFlowControl(*flowControl)
		update.FlowControl = &v
	}

	updateInterface := update != (bmc.ManagerSerialInterfaceUpdate{})
	if updateInterface && *iface == "" {
		l.Fatal("-set-enabled, -bit-rate, -data-bits, -parity, -stop-bits and -flow-control require -interface")
	}

	// Filter to providers that can read, and when asked change, the manager serial interfaces
	features := []registrar.Feature{providers.FeatureGetManagerSerialInterfaces}
	if updateInterface {
		features = append(features, providers.FeatureUpdateManagerSerialInterface)
	}
	client.Registry.Drivers = client.Registry.Supports(features...)

	err := client.Open(ctx)
	if err != nil {
		l.Fatal(err, "bmc login failed")
	}

	defer func() { _ = client.Close(ctx) }()

	if updateInterface {
		// Everything set in the update goes to the BMC in one request
		if err := client.UpdateManagerSerialInterface(ctx, *iface, update); err != nil {
			l.Fatal(err)
		}
		fmt.Printf("Interface %s: update requested\n", *iface)
	}

	// A BMC may apply the change after answering the request, so what is read back below can
	// still show the previous state.
	interfaces, err := client.GetManagerSerialInterfaces(ctx)
	if err != nil {
		l.Fatal(err)
	}

	fmt.Printf("Serial interfaces: %d\n", len(interfaces))
	for i := range interfaces {
		serial := &interfaces[i]
		fmt.Printf("  %s (%s): enabled=%t bit rate=%s data bits=%s parity=%s stop bits=%s flow control=%s signal=%s connector=%s\n",
			serial.ID, serial.Name, serial.Enabled,
			orDash(string(serial.BitRate)), orDash(string(serial.DataBits)), orDash(string(serial.Parity)),
			orDash(string(serial.StopBits)), orDash(string(serial.FlowControl)),
			orDash(serial.SignalType), orDash(serial.ConnectorType))
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}
