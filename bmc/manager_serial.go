package bmc

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// ManagerSerialBitRate is the receive and transmit rate of a manager serial interface, in bit/s.
type ManagerSerialBitRate string

// The bit rates Redfish defines for a serial interface.
const (
	ManagerSerialBitRate1200   ManagerSerialBitRate = "1200"
	ManagerSerialBitRate2400   ManagerSerialBitRate = "2400"
	ManagerSerialBitRate4800   ManagerSerialBitRate = "4800"
	ManagerSerialBitRate9600   ManagerSerialBitRate = "9600"
	ManagerSerialBitRate19200  ManagerSerialBitRate = "19200"
	ManagerSerialBitRate38400  ManagerSerialBitRate = "38400"
	ManagerSerialBitRate57600  ManagerSerialBitRate = "57600"
	ManagerSerialBitRate115200 ManagerSerialBitRate = "115200"
	ManagerSerialBitRate230400 ManagerSerialBitRate = "230400"
)

// ManagerSerialDataBits is the number of data bits that follow the start bit.
type ManagerSerialDataBits string

// The data bits Redfish defines for a serial interface.
const (
	ManagerSerialDataBits5 ManagerSerialDataBits = "5"
	ManagerSerialDataBits6 ManagerSerialDataBits = "6"
	ManagerSerialDataBits7 ManagerSerialDataBits = "7"
	ManagerSerialDataBits8 ManagerSerialDataBits = "8"
)

// ManagerSerialParity is the type of the parity bit of a manager serial interface.
type ManagerSerialParity string

// The parity types Redfish defines for a serial interface.
const (
	ManagerSerialParityNone  ManagerSerialParity = "None"
	ManagerSerialParityEven  ManagerSerialParity = "Even"
	ManagerSerialParityOdd   ManagerSerialParity = "Odd"
	ManagerSerialParityMark  ManagerSerialParity = "Mark"
	ManagerSerialParitySpace ManagerSerialParity = "Space"
)

// ManagerSerialStopBits is the number of stop bits that follow the data bits.
type ManagerSerialStopBits string

// The stop bits Redfish defines for a serial interface.
const (
	ManagerSerialStopBits1 ManagerSerialStopBits = "1"
	ManagerSerialStopBits2 ManagerSerialStopBits = "2"
)

// ManagerSerialFlowControl is the type of flow control of a manager serial interface.
type ManagerSerialFlowControl string

// The flow control types Redfish defines for a serial interface.
const (
	ManagerSerialFlowControlNone     ManagerSerialFlowControl = "None"
	ManagerSerialFlowControlSoftware ManagerSerialFlowControl = "Software"
	ManagerSerialFlowControlHardware ManagerSerialFlowControl = "Hardware"
)

// ManagerSerialInterface is a serial interface of the manager (BMC).
type ManagerSerialInterface struct {
	// ID is the resource ID of the interface, e.g. "1".
	ID   string
	Name string
	// Enabled reports whether the interface is enabled.
	Enabled bool
	// BitRate, DataBits, Parity, StopBits and FlowControl are the settings of the interface as
	// the BMC reports them; a BMC may report a value that is none of the constants.
	BitRate     ManagerSerialBitRate
	DataBits    ManagerSerialDataBits
	Parity      ManagerSerialParity
	StopBits    ManagerSerialStopBits
	FlowControl ManagerSerialFlowControl
	// ConnectorType is the type of the connector, e.g. "RJ45"; empty when not reported.
	ConnectorType string
	// SignalType is the type of the signal, e.g. "Rs232"; empty when not reported.
	SignalType string
}

// ManagerSerialInterfacesGetter provides retrieval of the manager (BMC) serial interfaces.
type ManagerSerialInterfacesGetter interface {
	GetManagerSerialInterfaces(ctx context.Context) (interfaces []ManagerSerialInterface, err error)
}

type managerSerialInterfacesGetterProvider struct {
	name string
	ManagerSerialInterfacesGetter
}

func getManagerSerialInterfaces(ctx context.Context, generic []managerSerialInterfacesGetterProvider) (interfaces []ManagerSerialInterface, metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerSerialInterfacesGetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			interfaces, vErr := elem.GetManagerSerialInterfaces(ctx)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return interfaces, metadata, nil
		}
	}

	return nil, metadata, multierror.Append(err, errors.New("failure to get manager serial interfaces"))
}

// GetManagerSerialInterfacesFromInterfaces identifies implementations of the
// ManagerSerialInterfacesGetter interface and passes them to the getManagerSerialInterfaces() wrapper.
func GetManagerSerialInterfacesFromInterfaces(ctx context.Context, generic []interface{}) (interfaces []ManagerSerialInterface, metadata Metadata, err error) {
	implementations := make([]managerSerialInterfacesGetterProvider, 0)
	for _, elem := range generic {
		temp := managerSerialInterfacesGetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerSerialInterfacesGetter:
			temp.ManagerSerialInterfacesGetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerSerialInterfacesGetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return nil, metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerSerialInterfacesGetter implementations found",
			),
		)
	}

	return getManagerSerialInterfaces(ctx, implementations)
}
