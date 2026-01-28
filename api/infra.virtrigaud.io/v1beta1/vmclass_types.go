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

package v1beta1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// VMClassSpec defines the desired state of VMClass
type VMClassSpec struct {
	// CPU specifies the number of virtual CPUs
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=128
	CPU int32 `json:"cpu"`

	// Memory specifies memory allocation using Kubernetes resource quantities
	Memory resource.Quantity `json:"memory"`

	// Firmware specifies the firmware type
	// +optional
	// +kubebuilder:default="BIOS"
	// +kubebuilder:validation:Enum=BIOS;UEFI;EFI
	Firmware FirmwareType `json:"firmware,omitempty"`

	// DiskDefaults provides default disk settings
	// +optional
	DiskDefaults *DiskDefaults `json:"diskDefaults,omitempty"`

	// GuestToolsPolicy specifies guest tools installation policy
	// +optional
	// +kubebuilder:default="install"
	GuestToolsPolicy GuestToolsPolicy `json:"guestToolsPolicy,omitempty"`

	// ExtraConfig contains provider-specific extra configuration
	// +optional
	// +kubebuilder:validation:MaxProperties=50
	ExtraConfig map[string]string `json:"extraConfig,omitempty"`

	// ResourceLimits defines resource limits and reservations
	// +optional
	ResourceLimits *VMResourceLimits `json:"resourceLimits,omitempty"`

	// PerformanceProfile defines performance-related settings
	// +optional
	PerformanceProfile *PerformanceProfile `json:"performanceProfile,omitempty"`

	// SecurityProfile defines security-related settings
	// +optional
	SecurityProfile *SecurityProfile `json:"securityProfile,omitempty"`

	// CPUTopology defines explicit CPU topology (sockets, dies, cores, threads)
	// +optional
	CPUTopology *CPUTopology `json:"cpuTopology,omitempty"`

	// NUMATopology defines NUMA cells for multi-socket configurations
	// +optional
	NUMATopology *NUMATopology `json:"numaTopology,omitempty"`

	// CPUTune defines vCPU pinning and emulator thread placement
	// +optional
	CPUTune *CPUTune `json:"cpuTune,omitempty"`

	// PCIeTopology defines PCIe controller topology for device passthrough
	// +optional
	PCIeTopology *PCIeTopology `json:"pcieTopology,omitempty"`
}

// FirmwareType represents the firmware type for VMs
// +kubebuilder:validation:Enum=BIOS;UEFI;EFI
type FirmwareType string

const (
	// FirmwareTypeBIOS indicates BIOS firmware
	FirmwareTypeBIOS FirmwareType = "BIOS"
	// FirmwareTypeUEFI indicates UEFI firmware
	FirmwareTypeUEFI FirmwareType = "UEFI"
	// FirmwareTypeEFI indicates EFI firmware (alias for UEFI)
	FirmwareTypeEFI FirmwareType = "EFI"
)

// GuestToolsPolicy represents the guest tools installation policy
// +kubebuilder:validation:Enum=install;skip;upgrade;uninstall
type GuestToolsPolicy string

const (
	// GuestToolsPolicyInstall installs guest tools if not present
	GuestToolsPolicyInstall GuestToolsPolicy = "install"
	// GuestToolsPolicySkip skips guest tools installation
	GuestToolsPolicySkip GuestToolsPolicy = "skip"
	// GuestToolsPolicyUpgrade upgrades guest tools if present
	GuestToolsPolicyUpgrade GuestToolsPolicy = "upgrade"
	// GuestToolsPolicyUninstall removes guest tools if present
	GuestToolsPolicyUninstall GuestToolsPolicy = "uninstall"
)

// VMResourceLimits defines resource limits and reservations
type VMResourceLimits struct {
	// CPULimit is the maximum CPU usage limit (in MHz or percentage)
	// +optional
	// +kubebuilder:validation:Minimum=100
	// +kubebuilder:validation:Maximum=100000
	CPULimit *int32 `json:"cpuLimit,omitempty"`

	// CPUReservation is the guaranteed CPU allocation (in MHz)
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100000
	CPUReservation *int32 `json:"cpuReservation,omitempty"`

	// MemoryLimit is the maximum memory usage limit
	// +optional
	MemoryLimit *resource.Quantity `json:"memoryLimit,omitempty"`

	// MemoryReservation is the guaranteed memory allocation
	// +optional
	MemoryReservation *resource.Quantity `json:"memoryReservation,omitempty"`

	// CPUShares defines the relative CPU priority (higher = more priority)
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1000000
	CPUShares *int32 `json:"cpuShares,omitempty"`
}

// PerformanceProfile defines performance-related settings
type PerformanceProfile struct {
	// LatencySensitivity configures latency sensitivity
	// +optional
	// +kubebuilder:default="normal"
	// +kubebuilder:validation:Enum=low;normal;high
	LatencySensitivity string `json:"latencySensitivity,omitempty"`

	// CPUHotAddEnabled allows adding CPUs while VM is running
	// +optional
	// +kubebuilder:default=false
	CPUHotAddEnabled bool `json:"cpuHotAddEnabled,omitempty"`

	// MemoryHotAddEnabled allows adding memory while VM is running
	// +optional
	// +kubebuilder:default=false
	MemoryHotAddEnabled bool `json:"memoryHotAddEnabled,omitempty"`

	// VirtualizationBasedSecurity enables VBS features
	// +optional
	// +kubebuilder:default=false
	VirtualizationBasedSecurity bool `json:"virtualizationBasedSecurity,omitempty"`

	// NestedVirtualization enables nested virtualization
	// +optional
	// +kubebuilder:default=false
	NestedVirtualization bool `json:"nestedVirtualization,omitempty"`

	// HyperThreadingPolicy controls hyperthreading usage
	// +optional
	// +kubebuilder:default="auto"
	// +kubebuilder:validation:Enum=auto;prefer;avoid;require
	HyperThreadingPolicy string `json:"hyperThreadingPolicy,omitempty"`
}

// SecurityProfile defines security-related settings
type SecurityProfile struct {
	// SecureBoot enables secure boot functionality
	// +optional
	// +kubebuilder:default=false
	SecureBoot bool `json:"secureBoot,omitempty"`

	// TPMEnabled enables TPM (Trusted Platform Module)
	// +optional
	// +kubebuilder:default=false
	TPMEnabled bool `json:"tpmEnabled,omitempty"`

	// TPMVersion specifies the TPM version
	// +optional
	// +kubebuilder:validation:Enum=1.2;2.0
	TPMVersion string `json:"tpmVersion,omitempty"`

	// VTDEnabled enables Intel VT-d or AMD-Vi
	// +optional
	// +kubebuilder:default=false
	VTDEnabled bool `json:"vtdEnabled,omitempty"`

	// EncryptionPolicy defines VM encryption settings
	// +optional
	EncryptionPolicy *EncryptionPolicy `json:"encryptionPolicy,omitempty"`
}

// EncryptionPolicy defines VM encryption settings
type EncryptionPolicy struct {
	// Enabled indicates if encryption should be used
	// +kubebuilder:default=false
	Enabled bool `json:"enabled,omitempty"`

	// KeyProvider specifies the encryption key provider
	// +optional
	// +kubebuilder:validation:Enum=standard;hardware;external
	KeyProvider string `json:"keyProvider,omitempty"`

	// RequireEncryption mandates encryption (fails if not available)
	// +optional
	// +kubebuilder:default=false
	RequireEncryption bool `json:"requireEncryption,omitempty"`
}

// CPUTopology defines explicit CPU topology for the VM
type CPUTopology struct {
	// Sockets specifies the number of CPU sockets
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=16
	Sockets *int32 `json:"sockets,omitempty"`

	// Dies specifies the number of dies per socket
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=4
	Dies *int32 `json:"dies,omitempty"`

	// Cores specifies the number of cores per die
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=128
	Cores *int32 `json:"cores,omitempty"`

	// Threads specifies the number of threads per core (hyperthreading)
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=2
	Threads *int32 `json:"threads,omitempty"`
}

// NUMATopology defines NUMA cells for the VM
type NUMATopology struct {
	// Cells defines the NUMA cells (nodes)
	// +optional
	// +kubebuilder:validation:MaxItems=8
	Cells []NUMACell `json:"cells,omitempty"`
}

// NUMACell defines a single NUMA node
type NUMACell struct {
	// ID is the NUMA cell identifier (0-7)
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=7
	ID int32 `json:"id"`

	// CPUs specifies the vCPUs assigned to this NUMA cell
	// Format: "0-15" or "0,2,4,6"
	// +kubebuilder:validation:Pattern=`^[0-9]+([-,][0-9]+)*$`
	CPUs string `json:"cpus"`

	// Memory specifies the memory allocated to this NUMA cell
	Memory resource.Quantity `json:"memory"`

	// Distances defines distances to other NUMA nodes
	// +optional
	Distances []NUMADistance `json:"distances,omitempty"`
}

// NUMADistance defines the distance between NUMA nodes
type NUMADistance struct {
	// Sibling is the target NUMA cell ID
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=7
	Sibling int32 `json:"sibling"`

	// Value is the distance value (10 = local, higher = remote)
	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=255
	Value int32 `json:"value"`
}

// CPUTune defines vCPU pinning and tuning configuration
type CPUTune struct {
	// AutoPin auto-generates vCPU pins from NUMA topology
	// When true, vCPUs in each NUMA cell are pinned to matching host CPUs
	// +optional
	AutoPin bool `json:"autoPin,omitempty"`

	// HostNUMANodes maps VM NUMA cells to host NUMA nodes (for AutoPin)
	// Format: map[vmCellID]hostNodeID, e.g., {"0": 0, "1": 1}
	// +optional
	HostNUMANodes map[string]int32 `json:"hostNUMANodes,omitempty"`

	// VCPUPins specifies explicit vCPU to host CPU pinning
	// Takes precedence over AutoPin if both are specified
	// +optional
	// +kubebuilder:validation:MaxItems=128
	VCPUPins []VCPUPin `json:"vcpuPins,omitempty"`

	// EmulatorPin pins emulator threads to specific host CPUs
	// Format: "32-35" or "32,33,34,35"
	// +optional
	EmulatorPin string `json:"emulatorPin,omitempty"`

	// IOThreadPins pins I/O threads to specific host CPUs
	// +optional
	// +kubebuilder:validation:MaxItems=16
	IOThreadPins []IOThreadPin `json:"ioThreadPins,omitempty"`
}

// VCPUPin defines the pinning of a single vCPU to host CPUs
type VCPUPin struct {
	// VCPU is the virtual CPU number
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=127
	VCPU int32 `json:"vcpu"`

	// CPUSet specifies the host CPUs this vCPU can run on
	// Format: "0" or "0-3" or "0,2,4"
	// +kubebuilder:validation:Pattern=`^[0-9]+([-,][0-9]+)*$`
	CPUSet string `json:"cpuSet"`
}

// IOThreadPin defines the pinning of an I/O thread to host CPUs
type IOThreadPin struct {
	// IOThread is the I/O thread number (1-based)
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=16
	IOThread int32 `json:"iothread"`

	// CPUSet specifies the host CPUs this I/O thread can run on
	// +kubebuilder:validation:Pattern=`^[0-9]+([-,][0-9]+)*$`
	CPUSet string `json:"cpuSet"`
}

// PCIeTopology defines PCIe controller topology for device passthrough
type PCIeTopology struct {
	// MachineType specifies the VM machine type (pc, q35)
	// q35 is required for advanced PCIe features
	// +optional
	// +kubebuilder:default="pc"
	// +kubebuilder:validation:Enum=pc;q35
	MachineType string `json:"machineType,omitempty"`

	// ExpanderBuses defines PCIe expander buses for NUMA-aware topology
	// +optional
	// +kubebuilder:validation:MaxItems=8
	ExpanderBuses []PCIeExpanderBus `json:"expanderBuses,omitempty"`

	// RootPorts defines PCIe root ports for device attachment
	// +optional
	// +kubebuilder:validation:MaxItems=32
	RootPorts []PCIeRootPort `json:"rootPorts,omitempty"`

	// Switches defines PCIe switches for complex topologies
	// +optional
	// +kubebuilder:validation:MaxItems=8
	Switches []PCIeSwitch `json:"switches,omitempty"`
}

// PCIeExpanderBus defines a PCIe expander bus for NUMA-aware topology
type PCIeExpanderBus struct {
	// ID is the reference name for this expander bus
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]*$`
	// +kubebuilder:validation:MaxLength=63
	ID string `json:"id"`

	// Bus is the bus number for this expander (e.g., 128, 192)
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=255
	Bus int32 `json:"bus"`

	// NUMANode is the NUMA node associated with this expander bus
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=7
	NUMANode int32 `json:"numaNode"`
}

// PCIeRootPort defines a PCIe root port for device attachment
type PCIeRootPort struct {
	// ID is the reference name for this root port
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]*$`
	// +kubebuilder:validation:MaxLength=63
	ID string `json:"id"`

	// Bus is the parent bus ID (expander bus ID or "pcie.0" for root)
	Bus string `json:"bus"`

	// Slot is the slot number on the parent bus
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=31
	Slot int32 `json:"slot"`

	// Chassis is the chassis number for hotplug support
	// +optional
	Chassis *int32 `json:"chassis,omitempty"`

	// Multifunction enables multifunction device support
	// +optional
	Multifunction bool `json:"multifunction,omitempty"`
}

// PCIeSwitch defines a PCIe switch for complex topologies
type PCIeSwitch struct {
	// ID is the reference name for this switch
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]*$`
	// +kubebuilder:validation:MaxLength=63
	ID string `json:"id"`

	// UpstreamPort defines the upstream port configuration
	UpstreamPort PCIeSwitchPort `json:"upstreamPort"`

	// DownstreamPorts defines the downstream port configurations
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	DownstreamPorts []PCIeSwitchPort `json:"downstreamPorts"`
}

// PCIeSwitchPort defines a PCIe switch port
type PCIeSwitchPort struct {
	// Bus is the parent bus ID (root port or upstream port)
	Bus string `json:"bus"`

	// Slot is the slot number
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=31
	Slot int32 `json:"slot"`

	// Function is the function number (for multifunction devices)
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=7
	Function *int32 `json:"function,omitempty"`
}

// DiskDefaults provides default disk settings
type DiskDefaults struct {
	// Type specifies the default disk type
	// +optional
	// +kubebuilder:default="thin"
	Type DiskType `json:"type,omitempty"`

	// Size specifies the default root disk size
	// +optional
	// +kubebuilder:default="40Gi"
	Size resource.Quantity `json:"size,omitempty"`

	// IOPS specifies the default IOPS limit
	// +optional
	// +kubebuilder:validation:Minimum=100
	// +kubebuilder:validation:Maximum=100000
	IOPS *int32 `json:"iops,omitempty"`

	// StorageClass specifies the default storage class
	// +optional
	// +kubebuilder:validation:MaxLength=253
	StorageClass string `json:"storageClass,omitempty"`
}

// DiskType represents the type of disk provisioning
// +kubebuilder:validation:Enum=thin;thick;eagerzeroedthick;ssd;hdd;nvme
type DiskType string

const (
	// DiskTypeThin indicates thin provisioned disks
	DiskTypeThin DiskType = "thin"
	// DiskTypeThick indicates thick provisioned disks
	DiskTypeThick DiskType = "thick"
	// DiskTypeEagerZeroedThick indicates eager zeroed thick provisioned disks
	DiskTypeEagerZeroedThick DiskType = "eagerzeroedthick"
	// DiskTypeSSD indicates SSD storage
	DiskTypeSSD DiskType = "ssd"
	// DiskTypeHDD indicates HDD storage
	DiskTypeHDD DiskType = "hdd"
	// DiskTypeNVMe indicates NVMe storage
	DiskTypeNVMe DiskType = "nvme"
)

// VMClassStatus defines the observed state of VMClass
type VMClassStatus struct {
	// Conditions represent the latest available observations
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration reflects the generation observed by the controller
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// UsedByVMs is the number of VMs currently using this class
	// +optional
	UsedByVMs int32 `json:"usedByVMs,omitempty"`

	// SupportedProviders lists the providers that support this class
	// +optional
	SupportedProviders []string `json:"supportedProviders,omitempty"`

	// ValidationResults contains validation results for different providers
	// +optional
	ValidationResults map[string]ValidationResult `json:"validationResults,omitempty"`
}

// ValidationResult represents a validation result for a provider
type ValidationResult struct {
	// Valid indicates if the class is valid for the provider
	Valid bool `json:"valid"`

	// Message provides details about the validation result
	// +optional
	Message string `json:"message,omitempty"`

	// Warnings lists any validation warnings
	// +optional
	Warnings []string `json:"warnings,omitempty"`

	// LastValidated is when this validation was last performed
	// +optional
	LastValidated *metav1.Time `json:"lastValidated,omitempty"`
}

// VMClass condition types
const (
	// VMClassConditionReady indicates whether the class is ready
	VMClassConditionReady = "Ready"
	// VMClassConditionValidated indicates whether the class is validated
	VMClassConditionValidated = "Validated"
	// VMClassConditionSupported indicates whether the class is supported by providers
	VMClassConditionSupported = "Supported"
)

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:printcolumn:name="CPU",type=integer,JSONPath=`.spec.cpu`
//+kubebuilder:printcolumn:name="Memory",type=string,JSONPath=`.spec.memory`
//+kubebuilder:printcolumn:name="Firmware",type=string,JSONPath=`.spec.firmware`
//+kubebuilder:printcolumn:name="Used By",type=integer,JSONPath=`.status.usedByVMs`
//+kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
//+kubebuilder:resource:shortName=vmclass

// VMClass is the Schema for the vmclasses API
// +kubebuilder:storageversion
type VMClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   VMClassSpec   `json:"spec,omitempty"`
	Status VMClassStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// VMClassList contains a list of VMClass
type VMClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VMClass `json:"items"`
}

func init() {
	SchemeBuilder.Register(&VMClass{}, &VMClassList{})
}
