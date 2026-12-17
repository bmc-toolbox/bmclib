package bmc

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/bmc-toolbox/common"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"
)

// InventoryGetter defines methods to retrieve device hardware and firmware inventory
type InventoryGetter interface {
	Inventory(ctx context.Context) (device *common.Device, err error)
}

// ChassisInventoryGetter defines methods to retrieve the hardware and firmware
// inventory of every system in a chassis
type ChassisInventoryGetter interface {
	ChassisInventory(ctx context.Context) (chassis *common.Chassis, err error)
}

type inventoryGetterProvider struct {
	name string
	InventoryGetter
}

type chassisInventoryGetterProvider struct {
	name string
	ChassisInventoryGetter
}

// inventory returns hardware and firmware inventory
func inventory(ctx context.Context, generic []inventoryGetterProvider) (device *common.Device, metadata Metadata, err error) {
	var metadataLocal Metadata

	for _, elem := range generic {
		if elem.InventoryGetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())

			return device, metadata, err
		default:
			metadataLocal.ProvidersAttempted = append(metadataLocal.ProvidersAttempted, elem.name)
			device, vErr := elem.Inventory(ctx)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				err = multierror.Append(err, vErr)
				continue
			}
			metadataLocal.SuccessfulProvider = elem.name
			return device, metadataLocal, nil
		}
	}

	return device, metadataLocal, multierror.Append(err, errors.New("failure to get device inventory"))
}

// chassisInventory returns the hardware and firmware inventory of every system in a chassis
func chassisInventory(ctx context.Context, generic []chassisInventoryGetterProvider) (chassis *common.Chassis, metadata Metadata, err error) {
	var metadataLocal Metadata

	for _, elem := range generic {
		if elem.ChassisInventoryGetter == nil {
			continue
		}
		select {
		case <-ctx.Done():
			err = multierror.Append(err, ctx.Err())

			return chassis, metadata, err
		default:
			metadataLocal.ProvidersAttempted = append(metadataLocal.ProvidersAttempted, elem.name)
			chassis, vErr := elem.ChassisInventory(ctx)
			if vErr != nil {
				err = multierror.Append(err, errors.WithMessagef(vErr, "provider: %v", elem.name))
				continue
			}
			metadataLocal.SuccessfulProvider = elem.name
			return chassis, metadataLocal, nil
		}
	}

	return chassis, metadataLocal, multierror.Append(err, errors.New("failure to get chassis inventory"))
}

// GetInventoryFromInterfaces identifies implementations of the InventoryGetter interface and passes the found implementations to the inventory() wrapper method
func GetInventoryFromInterfaces(ctx context.Context, generic []interface{}) (device *common.Device, metadata Metadata, err error) {
	metadata = newMetadata()

	implementations := make([]inventoryGetterProvider, 0)
	for _, elem := range generic {
		if elem == nil {
			continue
		}
		temp := inventoryGetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case InventoryGetter:
			temp.InventoryGetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a InventoryGetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return device, metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				("no InventoryGetter implementations found"),
			),
		)
	}

	return inventory(ctx, implementations)
}

// GetChassisInventoryFromInterfaces identifies implementations of the ChassisInventoryGetter interface and passes the found implementations to the chassisInventory() wrapper method
func GetChassisInventoryFromInterfaces(ctx context.Context, generic []interface{}) (chassis *common.Chassis, metadata Metadata, err error) {
	metadata = newMetadata()

	implementations := make([]chassisInventoryGetterProvider, 0)
	for _, elem := range generic {
		if elem == nil {
			continue
		}
		temp := chassisInventoryGetterProvider{name: getProviderName(elem)}
		switch p := elem.(type) {
		case ChassisInventoryGetter:
			temp.ChassisInventoryGetter = p
			implementations = append(implementations, temp)
		default:
			e := fmt.Sprintf("not a ChassisInventoryGetter implementation: %T", p)
			err = multierror.Append(err, errors.New(e))
		}
	}
	if len(implementations) == 0 {
		return chassis, metadata, multierror.Append(
			err,
			errors.Wrap(
				bmclibErrs.ErrProviderImplementation,
				("no ChassisInventoryGetter implementations found"),
			),
		)
	}

	return chassisInventory(ctx, implementations)
}
