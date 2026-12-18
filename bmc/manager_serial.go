package bmc

import (
	"context"
	"fmt"
	"slices"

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

// ManagerSerialInterfaceUpdate is a set of changes to a serial interface of the manager. A nil
// field is left as it is on the BMC; every field that is set is written in one request, so the two
// ends of the line can be kept in step.
//
// A setting the other end of the line does not share cuts the serial console, and Serial Over LAN
// with it, until the two agree again.
type ManagerSerialInterfaceUpdate struct {
	// Enabled turns the interface on or off.
	Enabled *bool
	// BitRate, DataBits, Parity, StopBits and FlowControl set the line settings; each takes one of
	// the constants of its type. Which of them a BMC supports is up to the BMC.
	BitRate     *ManagerSerialBitRate
	DataBits    *ManagerSerialDataBits
	Parity      *ManagerSerialParity
	StopBits    *ManagerSerialStopBits
	FlowControl *ManagerSerialFlowControl
}

// The values Redfish defines for each setting; Validate refuses any other.
var (
	managerSerialBitRates = []ManagerSerialBitRate{
		ManagerSerialBitRate1200, ManagerSerialBitRate2400, ManagerSerialBitRate4800,
		ManagerSerialBitRate9600, ManagerSerialBitRate19200, ManagerSerialBitRate38400,
		ManagerSerialBitRate57600, ManagerSerialBitRate115200, ManagerSerialBitRate230400,
	}
	managerSerialDataBits = []ManagerSerialDataBits{
		ManagerSerialDataBits5, ManagerSerialDataBits6, ManagerSerialDataBits7, ManagerSerialDataBits8,
	}
	managerSerialParities = []ManagerSerialParity{
		ManagerSerialParityNone, ManagerSerialParityEven, ManagerSerialParityOdd,
		ManagerSerialParityMark, ManagerSerialParitySpace,
	}
	managerSerialStopBits     = []ManagerSerialStopBits{ManagerSerialStopBits1, ManagerSerialStopBits2}
	managerSerialFlowControls = []ManagerSerialFlowControl{
		ManagerSerialFlowControlNone, ManagerSerialFlowControlSoftware, ManagerSerialFlowControlHardware,
	}
)

// Validate reports why the update cannot be sent to a BMC: nothing is set in it, or a value that
// is set is none of the constants of its type.
func (u ManagerSerialInterfaceUpdate) Validate() error {
	if u.Enabled == nil && u.BitRate == nil && u.DataBits == nil && u.Parity == nil && u.StopBits == nil && u.FlowControl == nil {
		return errors.New("the update sets no property")
	}

	if u.BitRate != nil && !slices.Contains(managerSerialBitRates, *u.BitRate) {
		return fmt.Errorf("bit rate %q is not a serial interface bit rate", *u.BitRate)
	}

	if u.DataBits != nil && !slices.Contains(managerSerialDataBits, *u.DataBits) {
		return fmt.Errorf("data bits %q is not a serial interface data bits value", *u.DataBits)
	}

	if u.Parity != nil && !slices.Contains(managerSerialParities, *u.Parity) {
		return fmt.Errorf("parity %q is not a serial interface parity", *u.Parity)
	}

	if u.StopBits != nil && !slices.Contains(managerSerialStopBits, *u.StopBits) {
		return fmt.Errorf("stop bits %q is not a serial interface stop bits value", *u.StopBits)
	}

	if u.FlowControl != nil && !slices.Contains(managerSerialFlowControls, *u.FlowControl) {
		return fmt.Errorf("flow control %q is not a serial interface flow control", *u.FlowControl)
	}

	return nil
}

// ManagerSerialInterfaceUpdater updates a serial interface of the manager.
type ManagerSerialInterfaceUpdater interface {
	// UpdateManagerSerialInterface applies the update to the manager serial interface with the
	// given resource ID, as reported in ManagerSerialInterface.ID.
	UpdateManagerSerialInterface(ctx context.Context, id string, update ManagerSerialInterfaceUpdate) (err error)
}

type managerSerialInterfaceUpdaterProvider struct {
	name string
	ManagerSerialInterfaceUpdater
}

func updateManagerSerialInterface(ctx context.Context, generic []managerSerialInterfaceUpdaterProvider, id string, update ManagerSerialInterfaceUpdate) (metadata Metadata, err error) {
	metadata = newMetadata()
Loop:
	for _, elem := range generic {
		if elem.ManagerSerialInterfaceUpdater == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())
			break Loop
		default:
			metadata.ProvidersAttempted = append(metadata.ProvidersAttempted, elem.name)
			vErr := elem.UpdateManagerSerialInterface(ctx, id, update)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadata.SuccessfulProvider = elem.name
			return metadata, nil
		}
	}

	return metadata, multierror.Append(err, errors.New("failure to update manager serial interface"))
}

// UpdateManagerSerialInterfaceFromInterfaces identifies implementations of the
// ManagerSerialInterfaceUpdater interface and passes them to the updateManagerSerialInterface()
// wrapper.
//
// An empty ID or an update that does not validate is refused here, before any provider is tried:
// the input is no better for the next provider.
func UpdateManagerSerialInterfaceFromInterfaces(ctx context.Context, generic []interface{}, id string, update ManagerSerialInterfaceUpdate) (metadata Metadata, err error) {
	if id == "" {
		return metadata, fmt.Errorf("%w: ID is empty", bmclibErrs.ErrManagerSerialInterfaceNotFound)
	}
	if err := update.Validate(); err != nil {
		return metadata, errors.WithMessagef(err, "interface %s", id)
	}

	implementations := make([]managerSerialInterfaceUpdaterProvider, 0)
	for _, elem := range generic {
		temp := managerSerialInterfaceUpdaterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ManagerSerialInterfaceUpdater:
			temp.ManagerSerialInterfaceUpdater = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ManagerSerialInterfaceUpdater implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				"no ManagerSerialInterfaceUpdater implementations found",
			),
		)
	}

	return updateManagerSerialInterface(ctx, implementations, id, update)
}
