package redfishwrapper

import (
	"context"
	"fmt"

	bmclibErrs "github.com/bmc-toolbox/bmclib/v2/errors"

	"github.com/pkg/errors"
	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"
)

// The methods here should be a thin wrapper so as to only guard the client from authentication failures.

// AccountService gets the Redfish AccountService.d
func (c *Client) AccountService() (*schemas.AccountService, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	return c.client.Service.AccountService()
}

// UpdateService gets the update service instance.
func (c *Client) UpdateService() (*schemas.UpdateService, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	return c.client.Service.UpdateService()
}

// ServiceRoot returns the gofish service root ("/redfish/v1/"). It exposes the
// service identity (Vendor, Product, RedfishVersion, ...) and resolves the
// linked resource collections (Systems, Managers, UpdateService, ...) via
// gofish, so callers need not model the service root or hard-code its URIs.
func (c *Client) ServiceRoot() (*gofish.Service, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	return c.client.Service, nil
}

// System gets the system matching c.systemName or when c.systemName is not set
// and there is only one system it returns that system. When several systems are
// exposed and no system name is set, a system with unique identity data (UUID or
// serial number) is selected; if that is still ambiguous, an error is returned.
func (c *Client) System() (*schemas.ComputerSystem, error) {
	if err := c.SessionActive(); err != nil {
		return nil, err
	}

	systems, err := c.client.Service.Systems()
	if err != nil {
		return nil, err
	}

	if c.systemSelector != nil {
		return c.systemSelector(systems)
	}

	// If no system name is set and there is only one system, return it.
	// This is to handle backwards compatibility where we didn't require passing
	// a system name to the client.
	if c.systemName == "" {
		if len(systems) == 1 && systems[0] != nil {
			return systems[0], nil
		}

		// Some services expose auxiliary systems (e.g. an HGX baseboard)
		// alongside the host system. Prefer a system with identity data when
		// exactly one system has a UUID or serial number.
		if s := uniqueSystemWithIdentity(systems); s != nil {
			return s, nil
		}
	}

	return c.matchingSystem(systems)
}

func uniqueSystemWithIdentity(systems []*schemas.ComputerSystem) *schemas.ComputerSystem {
	var candidate *schemas.ComputerSystem
	for _, s := range systems {
		if s == nil || (s.UUID == "" && s.SerialNumber == "") {
			continue
		}
		if candidate != nil {
			return nil
		}
		candidate = s
	}

	return candidate
}

// Manager gets the manager instances of this service. It matches the manager
// to the system name if one is set in the client. If no system name is set
// and there is only one manager it returns that manager. Otherwise it returns
// an error.
func (c *Client) Manager(ctx context.Context) (*schemas.Manager, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	ms, err := c.client.Service.Managers()
	if err != nil {
		return nil, err
	}

	// If no system name is set and there is only one manager, return it.
	// This is to handle backwards compatibility where we didn't require passing
	// a system name to the client.
	if c.systemName == "" && len(ms) == 1 && ms[0] != nil {
		return ms[0], nil
	}

	for _, m := range ms {
		sys, err := m.ManagerForServers()
		if err != nil {
			continue
		}
		if _, err := c.matchingSystem(sys); err == nil {
			return m, nil
		}
	}

	return nil, fmt.Errorf("no matching redfish manager found for system: %s", c.systemName)
}

// Managers returns the manager instances managed by this service.
func (c *Client) Managers(ctx context.Context) ([]*schemas.Manager, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	return c.client.Service.Managers()
}

// Chassis gets the chassis instances managed by this service.
func (c *Client) Chassis(ctx context.Context) ([]*schemas.Chassis, error) {
	if err := c.SessionActive(); err != nil {
		return nil, errors.Wrap(bmclibErrs.ErrNotAuthenticated, err.Error())
	}

	return c.client.Service.Chassis()
}

func (c *Client) matchingSystem(systems []*schemas.ComputerSystem) (*schemas.ComputerSystem, error) {
	for _, s := range systems {
		if s != nil && s.Name == c.systemName {
			return s, nil
		}
	}

	return nil, fmt.Errorf("no matching redfish system found for system: %s", c.systemName)
}
