/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package contracts

// VMClass defines VM resource allocation (provider-agnostic)
type VMClass struct {
	// CPU specifies the number of virtual CPUs
	CPU int32
	// MemoryMiB specifies memory in MiB
	MemoryMiB int32
	// Firmware specifies the firmware type (BIOS/UEFI)
	Firmware string
	// DiskDefaults provides default disk settings
	DiskDefaults *DiskDefaults
	// GuestToolsPolicy specifies guest tools policy
	GuestToolsPolicy string
	// ExtraConfig contains provider-specific configuration
	ExtraConfig map[string]string
	// PerformanceProfile defines performance-related settings
	PerformanceProfile *PerformanceProfile
	// SecurityProfile defines security-related settings
	SecurityProfile *SecurityProfile
	// ResourceLimits defines resource limits and reservations
	ResourceLimits *ResourceLimits
	// CPUTopology defines explicit CPU topology
	CPUTopology *CPUTopology
	// NUMATopology defines NUMA cells
	NUMATopology *NUMATopology
	// CPUTune defines vCPU pinning configuration
	CPUTune *CPUTune
	// PCIeTopology defines PCIe controller topology
	PCIeTopology *PCIeTopology
}

// VMImage defines the base template/image (provider-agnostic)
type VMImage struct {
	// TemplateName for vSphere templates
	TemplateName string
	// Path for local image files
	Path string
	// URL for remote images
	URL string
	// Format specifies image format
	Format string
	// Checksum for verification
	Checksum string
	// ChecksumType specifies algorithm
	ChecksumType string
}

// NetworkAttachment defines network configuration (provider-agnostic)
type NetworkAttachment struct {
	// Name identifies the network
	Name string
	// Portgroup for vSphere
	Portgroup string
	// NetworkName for generic networks
	NetworkName string
	// Bridge for bridge networks
	Bridge string
	// VLAN ID if applicable
	VLAN int32
	// Model specifies network device model
	Model string
	// MacAddress specifies static MAC
	MacAddress string
	// IPPolicy specifies IP assignment
	IPPolicy string
	// StaticIP for static assignments
	StaticIP string
}

// DiskSpec defines disk requirements (provider-agnostic)
type DiskSpec struct {
	// SizeGiB specifies disk size in GiB
	SizeGiB int32
	// Type specifies disk type (thin, thick, etc.)
	Type string
	// Name provides a name for the disk
	Name string
}

// DiskDefaults provides default disk settings
type DiskDefaults struct {
	// Type specifies the default disk type
	Type string
	// SizeGiB specifies the default root disk size
	SizeGiB int32
}

// UserData contains cloud-init/ignition configuration
type UserData struct {
	// CloudInitData contains the cloud-init configuration
	CloudInitData string
	// Type specifies the user data type (cloud-init, ignition, etc.)
	Type string
}

// MetaData contains cloud-init metadata configuration
type MetaData struct {
	// MetaDataYAML contains the cloud-init metadata in YAML format
	MetaDataYAML string
}

// Placement provides VM placement hints
type Placement struct {
	// Datastore specifies preferred datastore
	Datastore string
	// Cluster specifies preferred cluster
	Cluster string
	// Folder specifies preferred folder
	Folder string
	// Host specifies preferred host
	Host string
}

// TaskRef represents an asynchronous operation
type TaskRef struct {
	// ID is the task identifier
	ID string
	// Provider specifies which provider owns the task
	Provider string
	// Type specifies the operation type
	Type string
}

// TaskStatus represents the status of an async task
type TaskStatus struct {
	// IsCompleted indicates if the task is done
	IsCompleted bool
	// Error contains error message if task failed
	Error string
	// Message contains status message
	Message string
}

// SnapshotCreateRequest defines snapshot creation request
type SnapshotCreateRequest struct {
	// VmId is the VM identifier
	VmId string
	// NameHint provides a name suggestion for the snapshot
	NameHint string
	// Description provides context for the snapshot
	Description string
	// IncludeMemory indicates whether to include memory state
	IncludeMemory bool
	// Quiesce indicates whether to quiesce the filesystem
	Quiesce bool
}

// SnapshotCreateResponse contains the result of snapshot creation
type SnapshotCreateResponse struct {
	// SnapshotId is the provider-specific snapshot identifier
	SnapshotId string
	// Task references an async operation if applicable
	Task *TaskRef
}

// ExportDiskRequest defines a disk export request for migration
type ExportDiskRequest struct {
	// VmId is the VM identifier
	VmId string
	// DiskId identifies which disk to export (empty = primary disk)
	DiskId string
	// SnapshotId specifies a snapshot to export from (optional)
	SnapshotId string
	// DestinationURL where to upload the disk (S3, HTTP, etc.)
	DestinationURL string
	// Format specifies the desired export format (qcow2, vmdk, raw)
	Format string
	// Compress enables compression during export
	Compress bool
	// Credentials for accessing the destination
	Credentials map[string]string
}

// ExportDiskResponse contains the result of a disk export operation
type ExportDiskResponse struct {
	// ExportId is the export operation identifier
	ExportId string
	// TaskRef references an async operation if applicable
	TaskRef string
	// EstimatedSizeBytes is the estimated size of the export
	EstimatedSizeBytes int64
	// Checksum is the SHA256 checksum of the exported disk
	Checksum string
}

// ImportDiskRequest defines a disk import request for migration
type ImportDiskRequest struct {
	// SourceURL where to download the disk from (S3, HTTP, etc.)
	SourceURL string
	// StorageHint suggests target storage location (datastore, pool, etc.)
	StorageHint string
	// Format specifies the source disk format (qcow2, vmdk, raw)
	Format string
	// TargetName is the name for the imported disk
	TargetName string
	// VerifyChecksum enables checksum verification after import
	VerifyChecksum bool
	// ExpectedChecksum is the expected SHA256 checksum
	ExpectedChecksum string
	// Credentials for accessing the source
	Credentials map[string]string
}

// ImportDiskResponse contains the result of a disk import operation
type ImportDiskResponse struct {
	// DiskId is the imported disk identifier
	DiskId string
	// Path to the imported disk in provider storage
	Path string
	// TaskRef references an async operation if applicable
	TaskRef string
	// ActualSizeBytes is the actual size of the imported disk
	ActualSizeBytes int64
	// Checksum is the SHA256 checksum of the imported disk
	Checksum string
}

// GetDiskInfoRequest defines a request for disk information
type GetDiskInfoRequest struct {
	// VmId is the VM identifier
	VmId string
	// DiskId identifies which disk (empty = primary disk)
	DiskId string
	// SnapshotId gets info for a specific snapshot (optional)
	SnapshotId string
}

// GetDiskInfoResponse contains detailed disk information
type GetDiskInfoResponse struct {
	// DiskId is the disk identifier
	DiskId string
	// Format is the disk format (qcow2, vmdk, raw)
	Format string
	// VirtualSizeBytes is the virtual size (capacity)
	VirtualSizeBytes int64
	// ActualSizeBytes is the actual size (allocated)
	ActualSizeBytes int64
	// Path is the path or location of the disk
	Path string
	// IsBootable indicates if this is a boot disk
	IsBootable bool
	// Snapshots lists available snapshots for this disk
	Snapshots []string
	// BackingFile is the backing file (for linked clones)
	BackingFile string
	// Metadata contains additional provider-specific metadata
	Metadata map[string]string
}

// PowerState represents VM power states
type PowerState string

const (
	// PowerStateOn indicates VM is powered on
	PowerStateOn PowerState = "On"
	// PowerStateOff indicates VM is powered off
	PowerStateOff PowerState = "Off"
	// PowerStateSuspended indicates VM is suspended
	PowerStateSuspended PowerState = "Suspended"
	// PowerStateUnknown indicates unknown state
	PowerStateUnknown PowerState = "Unknown"
)

// IPAddress represents an assigned IP address
type IPAddress struct {
	// IP is the IP address
	IP string
	// Type specifies the IP type (IPv4, IPv6)
	Type string
	// Source specifies how the IP was assigned (DHCP, static, etc.)
	Source string
}

// PerformanceProfile defines performance-related settings
type PerformanceProfile struct {
	// LatencySensitivity configures latency sensitivity
	LatencySensitivity string
	// CPUHotAddEnabled allows adding CPUs while VM is running
	CPUHotAddEnabled bool
	// MemoryHotAddEnabled allows adding memory while VM is running
	MemoryHotAddEnabled bool
	// VirtualizationBasedSecurity enables VBS features
	VirtualizationBasedSecurity bool
	// NestedVirtualization enables nested virtualization
	NestedVirtualization bool
	// HyperThreadingPolicy controls hyperthreading usage
	HyperThreadingPolicy string
}

// SecurityProfile defines security-related settings
type SecurityProfile struct {
	// SecureBoot enables secure boot functionality
	SecureBoot bool
	// TPMEnabled enables TPM (Trusted Platform Module)
	TPMEnabled bool
	// TPMVersion specifies the TPM version
	TPMVersion string
	// VTDEnabled enables Intel VT-d or AMD-Vi
	VTDEnabled bool
	// EncryptionEnabled indicates if encryption should be used
	EncryptionEnabled bool
	// KeyProvider specifies the encryption key provider
	KeyProvider string
	// RequireEncryption mandates encryption (fails if not available)
	RequireEncryption bool
}

// ResourceLimits defines resource limits and reservations
type ResourceLimits struct {
	// CPULimit is the maximum CPU usage limit (in MHz or percentage)
	CPULimit *int32
	// CPUReservation is the guaranteed CPU allocation (in MHz)
	CPUReservation *int32
	// MemoryLimitMiB is the maximum memory usage limit in MiB
	MemoryLimitMiB *int32
	// MemoryReservationMiB is the guaranteed memory allocation in MiB
	MemoryReservationMiB *int32
	// CPUShares defines the relative CPU priority (higher = more priority)
	CPUShares *int32
}

// CPUTopology defines explicit CPU topology for the VM
type CPUTopology struct {
	// Sockets specifies the number of CPU sockets
	Sockets *int32
	// Dies specifies the number of dies per socket
	Dies *int32
	// Cores specifies the number of cores per die
	Cores *int32
	// Threads specifies the number of threads per core
	Threads *int32
}

// NUMATopology defines NUMA cells for the VM
type NUMATopology struct {
	// Cells defines the NUMA cells (nodes)
	Cells []NUMACell
}

// NUMACell defines a single NUMA node
type NUMACell struct {
	// ID is the NUMA cell identifier
	ID int32
	// CPUs specifies the vCPUs assigned to this NUMA cell (e.g., "0-15")
	CPUs string
	// MemoryMiB specifies the memory allocated to this NUMA cell in MiB
	MemoryMiB int64
	// Distances defines distances to other NUMA nodes
	Distances []NUMADistance
}

// NUMADistance defines the distance between NUMA nodes
type NUMADistance struct {
	// Sibling is the target NUMA cell ID
	Sibling int32
	// Value is the distance value (10 = local, higher = remote)
	Value int32
}

// CPUTune defines vCPU pinning and tuning configuration
type CPUTune struct {
	// AutoPin auto-generates vCPU pins from NUMA topology
	AutoPin bool
	// HostNUMANodes maps VM NUMA cells to host NUMA nodes
	HostNUMANodes map[string]int32
	// VCPUPins specifies explicit vCPU to host CPU pinning
	VCPUPins []VCPUPin
	// EmulatorPin pins emulator threads to specific host CPUs
	EmulatorPin string
	// IOThreadPins pins I/O threads to specific host CPUs
	IOThreadPins []IOThreadPin
}

// VCPUPin defines the pinning of a single vCPU to host CPUs
type VCPUPin struct {
	// VCPU is the virtual CPU number
	VCPU int32
	// CPUSet specifies the host CPUs this vCPU can run on
	CPUSet string
}

// IOThreadPin defines the pinning of an I/O thread to host CPUs
type IOThreadPin struct {
	// IOThread is the I/O thread number (1-based)
	IOThread int32
	// CPUSet specifies the host CPUs this I/O thread can run on
	CPUSet string
}

// PCIeTopology defines PCIe controller topology for device passthrough
type PCIeTopology struct {
	// MachineType specifies the VM machine type (pc, q35)
	MachineType string
	// ExpanderBuses defines PCIe expander buses for NUMA-aware topology
	ExpanderBuses []PCIeExpanderBus
	// RootPorts defines PCIe root ports for device attachment
	RootPorts []PCIeRootPort
	// Switches defines PCIe switches for complex topologies
	Switches []PCIeSwitch
}

// PCIeExpanderBus defines a PCIe expander bus for NUMA-aware topology
type PCIeExpanderBus struct {
	// ID is the reference name for this expander bus
	ID string
	// Bus is the bus number for this expander
	Bus int32
	// NUMANode is the NUMA node associated with this expander bus
	NUMANode int32
}

// PCIeRootPort defines a PCIe root port for device attachment
type PCIeRootPort struct {
	// ID is the reference name for this root port
	ID string
	// Bus is the parent bus ID
	Bus string
	// Slot is the slot number on the parent bus
	Slot int32
	// Chassis is the chassis number for hotplug support
	Chassis *int32
	// Multifunction enables multifunction device support
	Multifunction bool
}

// PCIeSwitch defines a PCIe switch for complex topologies
type PCIeSwitch struct {
	// ID is the reference name for this switch
	ID string
	// UpstreamPort defines the upstream port configuration
	UpstreamPort PCIeSwitchPort
	// DownstreamPorts defines the downstream port configurations
	DownstreamPorts []PCIeSwitchPort
}

// PCIeSwitchPort defines a PCIe switch port
type PCIeSwitchPort struct {
	// Bus is the parent bus ID
	Bus string
	// Slot is the slot number
	Slot int32
	// Function is the function number
	Function *int32
}

// PCIPassthroughDevice defines a PCI device to passthrough to the VM
type PCIPassthroughDevice struct {
	// Name is a unique identifier for this passthrough device
	Name string
	// Source specifies the host PCI device to passthrough
	Source PCIDeviceSource
	// Placement specifies where to attach this device in the VM
	Placement *PCIDevicePlacement
	// Driver specifies the driver to use for passthrough
	Driver string
	// ROM configures device ROM handling
	ROM *PCIDeviceROM
}

// PCIDeviceSource specifies the host PCI device address
type PCIDeviceSource struct {
	// Domain is the PCI domain (usually "0x0000")
	Domain string
	// Bus is the PCI bus number
	Bus string
	// Slot is the PCI slot number
	Slot string
	// Function is the PCI function number
	Function string
}

// PCIDevicePlacement specifies where to attach a PCI device in the VM
type PCIDevicePlacement struct {
	// Bus is the target bus ID in the VM
	Bus string
	// Slot is the slot number on the target bus
	Slot *int32
	// Function is the function number
	Function *int32
}

// PCIDeviceROM configures PCI device ROM handling
type PCIDeviceROM struct {
	// Enabled controls whether the device ROM is exposed
	Enabled *bool
	// File specifies a custom ROM file path
	File string
}
