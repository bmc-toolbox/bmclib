package bmc

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

type mockManagerSerialInterfacesGetter struct {
	interfaces []ManagerSerialInterface
	err        error
}

func (m *mockManagerSerialInterfacesGetter) GetManagerSerialInterfaces(ctx context.Context) ([]ManagerSerialInterface, error) {
	return m.interfaces, m.err
}

func (m *mockManagerSerialInterfacesGetter) Name() string {
	return "mock"
}

func TestGetManagerSerialInterfacesFromInterfaces(t *testing.T) {
	interfaces := []ManagerSerialInterface{{
		ID:          "1",
		Enabled:     true,
		BitRate:     ManagerSerialBitRate115200,
		DataBits:    ManagerSerialDataBits8,
		Parity:      ManagerSerialParityNone,
		StopBits:    ManagerSerialStopBits1,
		FlowControl: ManagerSerialFlowControlNone,
	}}

	testCases := []struct {
		name               string
		generic            []interface{}
		errMsg             string
		expectedInterfaces []ManagerSerialInterface
	}{
		{
			name:               "success",
			generic:            []interface{}{&mockManagerSerialInterfacesGetter{interfaces: interfaces}},
			expectedInterfaces: interfaces,
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerSerialInterfacesGetter implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerSerialInterfacesGetter implementations found",
		},
		{
			name:    "error from getter",
			generic: []interface{}{&mockManagerSerialInterfacesGetter{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			got, metadata, err := GetManagerSerialInterfacesFromInterfaces(context.Background(), tt.generic)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}

			assert.Equal(t, tt.expectedInterfaces, got)
		})
	}
}

type mockManagerSerialInterfaceUpdater struct {
	err   error
	calls int
}

func (m *mockManagerSerialInterfaceUpdater) UpdateManagerSerialInterface(ctx context.Context, _ string, _ ManagerSerialInterfaceUpdate) error {
	m.calls++

	return m.err
}

func (m *mockManagerSerialInterfaceUpdater) Name() string {
	return "mock"
}

func TestManagerSerialInterfaceUpdateValidate(t *testing.T) {
	off := false
	bitRate, dataBits, parity := ManagerSerialBitRate57600, ManagerSerialDataBits7, ManagerSerialParityEven
	stopBits, flowControl := ManagerSerialStopBits2, ManagerSerialFlowControlHardware
	badBitRate, badDataBits, badParity := ManagerSerialBitRate("460800"), ManagerSerialDataBits("9"), ManagerSerialParity("none")
	badStopBits, badFlowControl := ManagerSerialStopBits("1.5"), ManagerSerialFlowControl("")

	testCases := []struct {
		name   string
		update ManagerSerialInterfaceUpdate
		errMsg string
	}{
		{name: "enabled", update: ManagerSerialInterfaceUpdate{Enabled: &off}},
		{name: "bit rate", update: ManagerSerialInterfaceUpdate{BitRate: &bitRate}},
		{
			name: "every setting",
			update: ManagerSerialInterfaceUpdate{
				Enabled: &off, BitRate: &bitRate, DataBits: &dataBits, Parity: &parity, StopBits: &stopBits, FlowControl: &flowControl,
			},
		},
		{name: "nothing set", update: ManagerSerialInterfaceUpdate{}, errMsg: "the update sets no property"},
		{name: "bit rate outside the set", update: ManagerSerialInterfaceUpdate{BitRate: &badBitRate}, errMsg: `bit rate "460800" is not a serial interface bit rate`},
		{name: "data bits outside the set", update: ManagerSerialInterfaceUpdate{DataBits: &badDataBits}, errMsg: `data bits "9" is not a serial interface data bits value`},
		{name: "parity is case sensitive", update: ManagerSerialInterfaceUpdate{Parity: &badParity}, errMsg: `parity "none" is not a serial interface parity`},
		{name: "stop bits outside the set", update: ManagerSerialInterfaceUpdate{StopBits: &badStopBits}, errMsg: `stop bits "1.5" is not a serial interface stop bits value`},
		{name: "empty flow control", update: ManagerSerialInterfaceUpdate{FlowControl: &badFlowControl}, errMsg: `flow control "" is not a serial interface flow control`},
		{name: "a valid setting does not carry a bad one", update: ManagerSerialInterfaceUpdate{BitRate: &bitRate, Parity: &badParity}, errMsg: `parity "none" is not a serial interface parity`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.update.Validate()
			if tt.errMsg == "" {
				assert.NoError(t, err)
				return
			}

			assert.ErrorContains(t, err, tt.errMsg)
		})
	}
}

func TestUpdateManagerSerialInterfaceFromInterfaces(t *testing.T) {
	bitRate := ManagerSerialBitRate57600
	update := ManagerSerialInterfaceUpdate{BitRate: &bitRate}

	testCases := []struct {
		name    string
		generic []interface{}
		errMsg  string
	}{
		{
			name:    "success",
			generic: []interface{}{&mockManagerSerialInterfaceUpdater{}},
		},
		{
			name:    "not an implementation",
			generic: []interface{}{"foo"},
			errMsg:  "no ManagerSerialInterfaceUpdater implementations found",
		},
		{
			name:    "no implementations",
			generic: []interface{}{},
			errMsg:  "no ManagerSerialInterfaceUpdater implementations found",
		},
		{
			name:    "error from updater",
			generic: []interface{}{&mockManagerSerialInterfaceUpdater{err: errors.New("foobar")}},
			errMsg:  "foobar",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			metadata, err := UpdateManagerSerialInterfaceFromInterfaces(context.Background(), tt.generic, "1", update)

			if tt.errMsg == "" {
				assert.NoError(t, err)
				assert.Equal(t, "mock", metadata.SuccessfulProvider)
			} else {
				assert.ErrorContains(t, err, tt.errMsg)
			}
		})
	}
}

// Invalid input is refused once, before any provider is tried.
func TestUpdateManagerSerialInterfaceFromInterfacesInvalidInput(t *testing.T) {
	bitRate, badBitRate := ManagerSerialBitRate57600, ManagerSerialBitRate("460800")

	testCases := []struct {
		name   string
		id     string
		update ManagerSerialInterfaceUpdate
		errIs  error
		errMsg string
	}{
		{name: "empty interface ID", id: "", update: ManagerSerialInterfaceUpdate{BitRate: &bitRate}, errIs: bmclibErrs.ErrManagerSerialInterfaceNotFound},
		{name: "nothing set", id: "1", update: ManagerSerialInterfaceUpdate{}, errMsg: "interface 1: the update sets no property"},
		{name: "bit rate outside the set", id: "1", update: ManagerSerialInterfaceUpdate{BitRate: &badBitRate}, errMsg: `interface 1: bit rate "460800" is not a serial interface bit rate`},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			first, second := &mockManagerSerialInterfaceUpdater{}, &mockManagerSerialInterfaceUpdater{}

			metadata, err := UpdateManagerSerialInterfaceFromInterfaces(context.Background(), []interface{}{first, second}, tt.id, tt.update)
			require.Error(t, err)
			if tt.errIs != nil {
				assert.ErrorIs(t, err, tt.errIs)
			}
			if tt.errMsg != "" {
				assert.ErrorContains(t, err, tt.errMsg)
			}
			assert.Zero(t, first.calls+second.calls, "no provider must be tried with invalid input")
			assert.Empty(t, metadata.ProvidersAttempted)
		})
	}
}
