package bmc

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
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
