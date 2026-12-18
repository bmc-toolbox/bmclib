// Package errors defines the error types and sentinel errors used across bmclib.
package errors

import (
	"errors"
	"fmt"
)

var (
	// ErrLoginFailed is returned when we fail to login to a bmc
	ErrLoginFailed = errors.New("failed to login")

	// ErrLogoutFailed is returned when we fail to logout from a bmc
	ErrLogoutFailed = errors.New("failed to logout")

	// ErrNotAuthenticated is returned when the session is not active.
	ErrNotAuthenticated = errors.New("not authenticated")

	// ErrNon200Response is returned when bmclib receives an unexpected non-200 status code for a query
	ErrNon200Response = errors.New("non-200 response returned for the endpoint")

	// ErrNotImplemented is returned for not implemented methods called
	ErrNotImplemented = errors.New("this feature hasn't been implemented yet")

	// ErrRetrievingUserAccounts is returned when bmclib is unable to retrieve user accounts from the BMC
	ErrRetrievingUserAccounts = errors.New("error retrieving user accounts")

	// ErrInvalidUserRole is returned when the given user account role is not valid
	ErrInvalidUserRole = errors.New("invalid user account role")

	// ErrUserParamsRequired is returned when all the required user parameters are not provided - username, password, role
	ErrUserParamsRequired = errors.New("username, password and role are required parameters")

	// ErrUserAccountExists is returned when a user account with the username is already present
	ErrUserAccountExists = errors.New("user account already exists")

	// ErrNoUserSlotsAvailable is returned when there are no user account slots available
	ErrNoUserSlotsAvailable = errors.New("no user account slots available")

	// ErrUserAccountNotFound is returned when the user account is not present
	ErrUserAccountNotFound = errors.New("given user account does not exist")

	// ErrUserAccountUpdate is returned when the user account failed to be updated
	ErrUserAccountUpdate = errors.New("user account attributes could not be updated")

	// ErrRedfishVersionIncompatible is returned when a given version of redfish doesn't support a feature
	ErrRedfishVersionIncompatible = errors.New("operation not supported in this redfish version")

	// ErrRedfishChassisOdataID is returned when no compatible Chassis Odata IDs were identified
	ErrRedfishChassisOdataID = errors.New("no compatible Chassis Odata IDs identified")

	// ErrRedfishSystemOdataID is returned when no compatible System Odata IDs were identified
	ErrRedfishSystemOdataID = errors.New("no compatible System Odata IDs identified")

	// ErrRedfishManagerOdataID is returned when no compatible Manager Odata IDs were identified
	ErrRedfishManagerOdataID = errors.New("no compatible Manager Odata IDs identified")

	// ErrRedfishServiceNil is returned when a redfish method is invoked on a nil redfish (gofish) Service object
	ErrRedfishServiceNil = errors.New("redfish connection returned a nil redfish Service object")

	// ErrRedfishSoftwareInventory is returned when software inventory could not be collected over redfish
	ErrRedfishSoftwareInventory = errors.New("error collecting redfish software inventory")

	// ErrFirmwareUpload is returned when a firmware upload method fails
	ErrFirmwareUpload = errors.New("error uploading firmware")

	// ErrFirmwareInstall is returned for firmware install failures
	ErrFirmwareInstall = errors.New("error updating firmware")

	// ErrFirmwareInstallUploaded is returned for a firmware install call on a firmware previously uploaded.
	ErrFirmwareInstallUploaded = errors.New("error installing uploaded firmware")

	// ErrFirmwareInstallStatus is returned for firmware install status read
	ErrFirmwareInstallStatus = errors.New("error querying firmware install status")

	// ErrFirmwareTaskStatus is returned when a query for the firmware upload status fails
	ErrFirmwareTaskStatus = errors.New("error querying firmware upload status")

	// ErrFirmwareVerifyTask indicates a firmware verify task is in progress or did not complete successfully,
	ErrFirmwareVerifyTask = errors.New("error firmware upload verify task")

	// ErrRedfishUpdateService is returned on redfish update service errors
	ErrRedfishUpdateService = errors.New("redfish update service error")

	// ErrTaskNotFound is returned when the (redfish) task could not be found
	ErrTaskNotFound = errors.New("task not found")

	// ErrTaskPurge is returned when a (redfish) task could not be purged
	ErrTaskPurge = errors.New("unable to purge task")

	// ErrPowerStatusRead is returned when a power status read query fails
	ErrPowerStatusRead = errors.New("error returning power status")

	// ErrPowerStatusUnknown is returned when a provider's raw power state is not recognized
	ErrPowerStatusUnknown = errors.New("unrecognized power status")

	// ErrPowerStatusSet is returned when a power status set query fails
	ErrPowerStatusSet = errors.New("error setting power status")

	// ErrProviderImplementation is returned when theres an error in the BMC provider implementation
	ErrProviderImplementation = errors.New("error in provider implementation")

	// ErrCompatibilityCheck is returned when the compatibility probe failed to complete successfully.
	ErrCompatibilityCheck = errors.New("compatibility check failed")

	// ErrNoBiosAttributes is returned when no bios attributes are available from the BMC.
	ErrNoBiosAttributes = errors.New("no BIOS attributes available")

	// ErrScreenshot is returned when screen capture fails.
	ErrScreenshot = errors.New("error in capturing screen")

	// ErrIncompatibleProvider is returned by Open() when the device is not compatible with the provider
	ErrIncompatibleProvider = errors.New("provider not compatible with device")

	// ErrBMCColdResetRequired is returned when a BMC cold reset is required.
	ErrBMCColdResetRequired = errors.New("BMC cold reset required")

	// ErrHostPowercycleRequired is returned when a host powercycle is required.
	ErrHostPowercycleRequired = errors.New("host power cycle required")

	// ErrSessionExpired is returned when the BMC session is not valid
	// the receiver can then choose to request a new session.
	ErrSessionExpired = errors.New("session expired")

	// ErrSystemVendorModel is returned when the system vendor, model attributes could not be identified.
	ErrSystemVendorModel = errors.New("error identifying system vendor, model attributes")

	// ErrRedfishNoSystems is returned when the API of the device provides and empty array of systems.
	ErrRedfishNoSystems = errors.New("redfish: no Systems were found on the device")

	// ErrBMCUpdating is returned when the BMC is going through an update and will not serve other queries.
	ErrBMCUpdating = errors.New("a BMC firmware update is in progress")

	// ErrPowerControlNotFound is returned when no chassis exposes a Power resource with PowerControl
	ErrPowerControlNotFound = errors.New("no chassis exposes a Power resource with PowerControl")

	// ErrPowerCapSet is returned when the BMC rejects a power cap update
	ErrPowerCapSet = errors.New("failed to set power cap")

	// ErrChassisFansNotFound is returned when no chassis exposes fans through ThermalSubsystem or Thermal
	ErrChassisFansNotFound = errors.New("no chassis exposes fans through ThermalSubsystem or Thermal")

	// ErrChassisTemperaturesNotFound is returned when no chassis exposes temperature sensors through ThermalSubsystem or Thermal
	ErrChassisTemperaturesNotFound = errors.New("no chassis exposes temperature sensors through ThermalSubsystem or Thermal")

	// ErrManagerHTTPSCertificatesNotFound is returned when no manager exposes an HTTPS certificate collection
	ErrManagerHTTPSCertificatesNotFound = errors.New("no manager exposes an HTTPS certificate collection")

	// ErrCertificateServiceNotFound is returned when the BMC service root has no CertificateService
	ErrCertificateServiceNotFound = errors.New("BMC has no CertificateService")
	// ErrTaskServiceNotFound is returned when the BMC service root has no TaskService
	ErrTaskServiceNotFound = errors.New("BMC has no TaskService")

	// ErrJobServiceNotFound is returned when the BMC service root has no JobService
	ErrJobServiceNotFound = errors.New("BMC has no JobService")

	// ErrManagerEthernetInterfacesNotFound is returned when no manager exposes an EthernetInterfaces collection
	ErrManagerEthernetInterfacesNotFound = errors.New("no manager exposes an EthernetInterfaces collection")

	// ErrManagerNetworkProtocolNotFound is returned when no manager exposes a NetworkProtocol resource
	ErrManagerNetworkProtocolNotFound = errors.New("no manager exposes a NetworkProtocol resource")

	// ErrManagerNetworkServiceNotFound is returned when the manager NetworkProtocol resource does not report the requested service
	ErrManagerNetworkServiceNotFound = errors.New("manager NetworkProtocol resource does not report the service")

	// ErrManagerNetworkProtocolSet is returned when the BMC rejects an update of the manager NetworkProtocol resource
	ErrManagerNetworkProtocolSet = errors.New("failed to update manager NetworkProtocol")

	// ErrManagerEthernetInterfaceNotFound is returned when the manager EthernetInterfaces collection has no member with the requested ID
	ErrManagerEthernetInterfaceNotFound = errors.New("manager has no EthernetInterface with the ID")

	// ErrManagerEthernetInterfaceSet is returned when the BMC rejects an update of a manager EthernetInterface resource
	ErrManagerEthernetInterfaceSet = errors.New("failed to update manager EthernetInterface")

	// ErrManagerEthernetInterfacePropertyNotFound is returned when a manager EthernetInterface resource does not report the property to be updated
	ErrManagerEthernetInterfacePropertyNotFound = errors.New("manager EthernetInterface resource does not report the property")

	// ErrManagerSerialInterfacesNotFound is returned when no manager exposes a SerialInterfaces collection with members
	ErrManagerSerialInterfacesNotFound = errors.New("no manager exposes a SerialInterfaces collection")

	// ErrManagerSerialInterfaceNotFound is returned when the manager SerialInterfaces collection has no member with the requested ID
	ErrManagerSerialInterfaceNotFound = errors.New("manager has no SerialInterface with the ID")

	// ErrManagerSerialInterfacePropertyNotFound is returned when a manager SerialInterface resource does not report the property to be updated
	ErrManagerSerialInterfacePropertyNotFound = errors.New("manager SerialInterface resource does not report the property")

	// ErrManagerSerialInterfaceSet is returned when the BMC rejects an update of a manager SerialInterface resource
	ErrManagerSerialInterfaceSet = errors.New("failed to update manager SerialInterface")

	// ErrSecureBootDatabaseNotFound is returned when the requested UEFI Secure Boot key database
	// (db, KEK, PK, dbx, ...) is not present in the SecureBootDatabases collection reported by the BMC.
	ErrSecureBootDatabaseNotFound = errors.New("secure boot key database not found")
)

// ErrUnsupportedHardware is returned when an operation is attempted on unsupported hardware.
type ErrUnsupportedHardware struct {
	msg string
}

func (e *ErrUnsupportedHardware) Error() string {
	return fmt.Sprintf("Hardware not supported: %s", e.msg)
}

// NewErrUnsupportedHardware returns an ErrUnsupportedHardware with the given message.
func NewErrUnsupportedHardware(s string) error {
	return &ErrUnsupportedHardware{s}
}
