// Package providers defines feature flags and helpers shared by bmclib providers.
package providers

import "github.com/jacobweinstock/registrar"

const (
	// FeaturePowerState represents the powerstate functionality
	// an implementation will use these when they have implemented
	// the corresponding interface method.
	FeaturePowerState registrar.Feature = "powerstate"
	// FeaturePowerSet means an implementation can set a BMC power state
	FeaturePowerSet registrar.Feature = "powerset"
	// FeatureUserCreate means an implementation can create BMC users
	FeatureUserCreate registrar.Feature = "usercreate"
	// FeatureUserDelete means an implementation can delete BMC users
	FeatureUserDelete registrar.Feature = "userdelete"
	// FeatureUserUpdate means an implementation can update BMC users
	FeatureUserUpdate registrar.Feature = "userupdate"
	// FeatureUserRead means an implementation can read BMC users
	FeatureUserRead registrar.Feature = "userread"
	// FeatureBmcReset means an implementation can warm or cold reset a BMC
	FeatureBmcReset registrar.Feature = "bmcreset"
	// FeatureBootDeviceSet means an implementation the next boot device
	FeatureBootDeviceSet registrar.Feature = "bootdeviceset"
	// FeatureVirtualMedia means an implementation can manage virtual media devices
	FeatureVirtualMedia registrar.Feature = "virtualmedia"
	// FeatureSetHTTPBootURI means an implementation can set the URI UEFI HTTP Boot fetches its boot image from
	FeatureSetHTTPBootURI registrar.Feature = "sethttpbooturi"
	// FeatureSetNetworkBootEnabled means an implementation can enable/disable UEFI HTTP Boot and/or legacy PXE boot capability
	FeatureSetNetworkBootEnabled registrar.Feature = "setnetworkbootenabled"
	// FeatureSetHTTPBootTLSMode means an implementation can set UEFI HTTP Boot's TLS authentication mode
	FeatureSetHTTPBootTLSMode registrar.Feature = "sethttpboottlsmode"
	// FeatureMountFloppyImage means an implementation uploads a floppy image for mounting as virtual media.
	//
	// note: This is differs from FeatureVirtualMedia which is limited to accepting a URL to download the image from.
	FeatureMountFloppyImage registrar.Feature = "mountFloppyImage"
	// FeatureUnmountFloppyImage means an implementation removes a floppy image that was previously uploaded.
	FeatureUnmountFloppyImage registrar.Feature = "unmountFloppyImage"
	// FeatureFirmwareInstall means an implementation that initiates the firmware install process
	// FeatureFirmwareInstall means an implementation that uploads _and_ initiates the firmware install process
	FeatureFirmwareInstall registrar.Feature = "firmwareinstall"
	// FeatureFirmwareInstallStatus means an implementation that returns the firmware install status
	FeatureFirmwareInstallStatus registrar.Feature = "firmwareinstallstatus"
	// FeatureInventoryRead means an implementation that returns the hardware and firmware inventory
	FeatureInventoryRead registrar.Feature = "inventoryread"
	// FeaturePostCodeRead means an implementation that returns the boot BIOS/UEFI post code status and value
	FeaturePostCodeRead registrar.Feature = "postcoderead"
	// FeatureScreenshot means an implementation that returns a screenshot of the video.
	FeatureScreenshot registrar.Feature = "screenshot"
	// FeatureClearSystemEventLog means an implementation that clears the BMC System Event Log (SEL)
	FeatureClearSystemEventLog registrar.Feature = "clearsystemeventlog"
	// FeatureGetSystemEventLog means an implementation that returns the BMC System Event Log (SEL)
	FeatureGetSystemEventLog registrar.Feature = "getsystemeventlog"
	// FeatureGetSystemEventLogRaw means an implementation that returns the BMC System Event Log (SEL) in raw format
	FeatureGetSystemEventLogRaw registrar.Feature = "getsystemeventlograw"
	// FeatureFirmwareInstallSteps means an implementation returns the steps part of the firmware update process.
	FeatureFirmwareInstallSteps registrar.Feature = "firmwareinstallsteps"

	// FeatureFirmwareUpload means an implementation that uploads firmware for installing.
	FeatureFirmwareUpload registrar.Feature = "firmwareupload"

	// 	FeatureFirmwareInstallUploaded means an implementation that installs firmware uploaded using the firmwareupload feature.
	FeatureFirmwareInstallUploaded registrar.Feature = "firmwareinstalluploaded"

	// FeatureFirmwareTaskStatus identifies an implementaton that can return the status of a firmware upload/install task.
	FeatureFirmwareTaskStatus registrar.Feature = "firmwaretaskstatus"

	// FeatureFirmwareUploadInitiateInstall identifies an implementation that uploads firmware _and_ initiates the install process.
	FeatureFirmwareUploadInitiateInstall registrar.Feature = "uploadandinitiateinstall"

	// FeatureDeactivateSOL means an implementation that can deactivate active SOL sessions
	FeatureDeactivateSOL registrar.Feature = "deactivatesol"

	// FeatureResetBiosConfiguration means an implementation that can reset bios configuration back to 'factory' defaults
	FeatureResetBiosConfiguration registrar.Feature = "resetbiosconfig"

	// FeatureSetBiosConfiguration means an implementation that can set bios configuration from an input k/v map
	FeatureSetBiosConfiguration registrar.Feature = "setbiosconfig"

	// FeatureSetBiosConfigurationFromFile means an implementation that can set bios configuration from a vendor specific text file
	FeatureSetBiosConfigurationFromFile registrar.Feature = "setbiosconfigfile"

	// FeatureGetBiosConfiguration means an implementation that can get bios configuration in a simple k/v map
	FeatureGetBiosConfiguration registrar.Feature = "getbiosconfig"

	// FeatureBootProgress indicates that the implementation supports reading the BootProgress from the BMC
	FeatureBootProgress registrar.Feature = "bootprogress"

	// FeatureGetSecureBoot means an implementation that can report whether UEFI Secure Boot is enabled
	FeatureGetSecureBoot registrar.Feature = "getsecureboot"

	// FeatureSetSecureBoot means an implementation that can enable/disable UEFI Secure Boot
	FeatureSetSecureBoot registrar.Feature = "setsecureboot"

	// FeatureResetSecureBootKeys means an implementation that can reset the UEFI Secure Boot key databases
	FeatureResetSecureBootKeys registrar.Feature = "resetsecurebootkeys"

	// FeatureResetSecureBootDatabaseKeys means an implementation that can reset a single UEFI Secure Boot key database
	FeatureResetSecureBootDatabaseKeys registrar.Feature = "resetsecurebootdatabasekeys"

	// FeatureImportSecureBootCertificate means an implementation that can enroll a certificate into a single UEFI Secure Boot key database
	FeatureImportSecureBootCertificate registrar.Feature = "importsecurebootcertificate"

	// FeatureAllowCustomSecureBootKeys means an implementation that can enable/disable acceptance of custom UEFI Secure Boot keys
	FeatureAllowCustomSecureBootKeys registrar.Feature = "allowcustomsecurebootkeys"

	// FeatureGetChassisPowerMetrics means an implementation that can read chassis power readings and the configured power cap
	FeatureGetChassisPowerMetrics registrar.Feature = "getchassispowermetrics"

	// FeatureSetChassisPowerCap means an implementation that can set or clear the chassis power cap
	FeatureSetChassisPowerCap registrar.Feature = "setchassispowercap"

	// FeatureGetChassisFanSpeeds means an implementation that can read chassis fan speeds
	FeatureGetChassisFanSpeeds registrar.Feature = "getchassisfanspeeds"

	// FeatureGetChassisTemperatures means an implementation that can read chassis temperature sensors
	FeatureGetChassisTemperatures registrar.Feature = "getchassistemperatures"

	// FeatureGetManagerHTTPSCertificates means an implementation that can list the certificates installed for the manager HTTPS endpoint
	FeatureGetManagerHTTPSCertificates registrar.Feature = "getmanagerhttpscertificates"

	// FeatureGenerateManagerHTTPSCSR means an implementation that can generate a certificate signing request for the manager HTTPS endpoint
	FeatureGenerateManagerHTTPSCSR registrar.Feature = "generatemanagerhttpscsr"

	// FeatureReplaceManagerHTTPSCertificate means an implementation that can replace the certificate installed for the manager HTTPS endpoint
	FeatureReplaceManagerHTTPSCertificate registrar.Feature = "replacemanagerhttpscertificate"
	// FeatureGetTasks means an implementation that can list the BMC task collection (TaskService/Tasks)
	FeatureGetTasks registrar.Feature = "gettasks"

	// FeatureGetJobs means an implementation that can list the BMC job collection (JobService/Jobs)
	FeatureGetJobs registrar.Feature = "getjobs"

	// FeatureGetManagerEthernetInterfaces means an implementation that can read the manager (BMC) ethernet interfaces
	FeatureGetManagerEthernetInterfaces registrar.Feature = "getmanagerethernetinterfaces"

	// FeatureGetManagerNetworkProtocol means an implementation that can read the manager network protocol (management services and ports)
	FeatureGetManagerNetworkProtocol registrar.Feature = "getmanagernetworkprotocol"

	// FeatureSetManagerNetworkService means an implementation that can enable or disable a manager network service and set its port
	FeatureSetManagerNetworkService registrar.Feature = "setmanagernetworkservice"

	// FeatureSetManagerNTPServers means an implementation that can set the NTP servers of the manager
	FeatureSetManagerNTPServers registrar.Feature = "setmanagerntpservers"

	// FeatureUpdateManagerEthernetInterface means an implementation that can update the properties of a manager ethernet interface
	FeatureUpdateManagerEthernetInterface registrar.Feature = "updatemanagerethernetinterface"

	// FeatureGetManagerSerialInterfaces means an implementation that can read the manager (BMC) serial interfaces
	FeatureGetManagerSerialInterfaces registrar.Feature = "getmanagerserialinterfaces"

	// FeatureUpdateManagerSerialInterface means an implementation that can update the settings of a manager serial interface
	FeatureUpdateManagerSerialInterface registrar.Feature = "updatemanagerserialinterface"
)
