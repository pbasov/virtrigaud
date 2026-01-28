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

package libvirt

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/projectbeskar/virtrigaud/internal/diskutil"
	"github.com/projectbeskar/virtrigaud/internal/providers/contracts"
	"github.com/projectbeskar/virtrigaud/internal/storage"
)

// Clean provider implementation using only virsh

// Create creates a new VM using virsh with full cloud-init support
func (p *Provider) Create(ctx context.Context, req contracts.CreateRequest) (contracts.CreateResponse, error) {
	log.Printf("INFO Creating VM with cloud-init support: %s", req.Name)

	if p.virshProvider == nil {
		return contracts.CreateResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Check if domain already exists
	domains, err := p.virshProvider.listDomains(ctx)
	if err != nil {
		return contracts.CreateResponse{}, contracts.NewRetryableError("failed to list existing domains", err)
	}

	for _, domain := range domains {
		if domain.Name == req.Name {
			log.Printf("INFO Domain %s already exists with state: %s", req.Name, domain.State)
			return contracts.CreateResponse{
				ID: req.Name,
			}, nil
		}
	}

	// Create VM with cloud-init support
	vmID, err := p.createVMWithCloudInit(ctx, req)
	if err != nil {
		return contracts.CreateResponse{}, contracts.NewRetryableError("failed to create VM", err)
	}

	log.Printf("INFO Successfully created VM: %s with ID: %s", req.Name, vmID)
	return contracts.CreateResponse{
		ID: vmID,
	}, nil
}

// createVMWithCloudInit creates a VM with comprehensive cloud-init support and storage management
func (p *Provider) createVMWithCloudInit(ctx context.Context, req contracts.CreateRequest) (string, error) {
	log.Printf("INFO Creating VM with enhanced cloud-init configuration and storage: %s", req.Name)

	// Initialize providers
	cloudInitProvider := NewCloudInitProvider(p.virshProvider)
	storageProvider := NewStorageProvider(p.virshProvider)

	// Ensure default storage pool exists and is active
	if err := storageProvider.EnsureDefaultStoragePool(ctx); err != nil {
		return "", fmt.Errorf("failed to ensure storage pool: %w", err)
	}

	// Create disk image from template or create empty disk
	diskVolumeName := fmt.Sprintf("%s-disk", req.Name)
	var diskPath string

	// Get disk size from VMClass (default to 20GB if not specified)
	diskSizeGB := p.extractDiskSize(req)
	log.Printf("INFO Using disk size: %dGB", diskSizeGB)

	// Check if VMImage is specified in the request
	if imageSpec := p.extractImageSpec(req); imageSpec != "" {
		log.Printf("INFO Creating disk from image: %s", imageSpec)

		var volume *StorageVolume
		var err error

		// Determine how to handle the image based on its type
		if strings.HasPrefix(imageSpec, "http://") || strings.HasPrefix(imageSpec, "https://") {
			// Handle URL - download the image
			log.Printf("INFO Downloading cloud image from URL: %s", imageSpec)
			volume, err = storageProvider.DownloadCloudImage(ctx, imageSpec, diskVolumeName, "default", diskSizeGB)
		} else if strings.HasPrefix(imageSpec, "/") {
			// Handle absolute path - copy from existing image file
			log.Printf("INFO Creating disk from local template file: %s", imageSpec)
			volume, err = storageProvider.CreateVolumeFromImageFile(ctx, imageSpec, diskVolumeName, "default", diskSizeGB)
		} else {
			// Handle template name - look up in predefined templates
			log.Printf("INFO Creating disk from predefined template: %s", imageSpec)
			volume, err = storageProvider.CreateVolumeFromTemplate(ctx, imageSpec, diskVolumeName, "default", diskSizeGB)
		}

		if err != nil {
			return "", fmt.Errorf("failed to create disk from image: %w", err)
		}
		diskPath = volume.Path
	} else {
		// Create empty disk volume
		log.Printf("INFO Creating empty disk volume: %s", diskVolumeName)
		volume, err := storageProvider.CreateVolume(ctx, "default", diskVolumeName, "qcow2", diskSizeGB)
		if err != nil {
			return "", fmt.Errorf("failed to create disk volume: %w", err)
		}
		diskPath = volume.Path
	}

	// Prepare cloud-init if provided
	var cloudInitISOPath string
	if req.UserData != nil && req.UserData.CloudInitData != "" {
		log.Printf("INFO Preparing cloud-init configuration for VM: %s", req.Name)

		// Extract hostname from cloud-init data
		hostname := cloudInitProvider.ExtractHostnameFromCloudInit(req.UserData.CloudInitData)
		if hostname == "" {
			hostname = req.Name // fallback to VM name
		}

		// Validate cloud-init data
		if err := cloudInitProvider.ValidateCloudInitData(req.UserData.CloudInitData); err != nil {
			return "", fmt.Errorf("invalid cloud-init data: %w", err)
		}

		// Prepare cloud-init configuration
		cloudInitConfig := CloudInitConfig{
			UserData:   req.UserData.CloudInitData,
			InstanceID: req.Name,
			Hostname:   hostname,
		}

		var err error
		cloudInitISOPath, err = cloudInitProvider.PrepareCloudInit(ctx, cloudInitConfig)
		if err != nil {
			return "", fmt.Errorf("failed to prepare cloud-init: %w", err)
		}

		// Cleanup cloud-init files when done (defer)
		defer func() {
			if cleanupErr := cloudInitProvider.CleanupCloudInit(req.Name); cleanupErr != nil {
				log.Printf("WARN Failed to cleanup cloud-init files: %v", cleanupErr)
			}
		}()
	} else {
		// Generate default cloud-init for Ubuntu images
		log.Printf("INFO Generating default cloud-init configuration for VM: %s", req.Name)

		defaultCloudInit := p.generateDefaultCloudInit(req.Name)
		cloudInitConfig := CloudInitConfig{
			UserData:   defaultCloudInit,
			InstanceID: req.Name,
			Hostname:   req.Name,
		}

		var err error
		cloudInitISOPath, err = cloudInitProvider.PrepareCloudInit(ctx, cloudInitConfig)
		if err != nil {
			log.Printf("WARN Failed to prepare default cloud-init: %v", err)
			// Continue without cloud-init
		} else {
			// Cleanup cloud-init files when done (defer)
			defer func() {
				if cleanupErr := cloudInitProvider.CleanupCloudInit(req.Name); cleanupErr != nil {
					log.Printf("WARN Failed to cleanup cloud-init files: %v", cleanupErr)
				}
			}()
		}
	}

	// Generate domain XML with proper disk and cloud-init ISO
	domainXML, err := p.generateDomainXMLWithStorage(ctx, req, diskPath, cloudInitISOPath)
	if err != nil {
		return "", fmt.Errorf("failed to generate domain XML: %w", err)
	}

	// Create domain definition file
	if err := p.createDomainDefinition(ctx, req.Name, domainXML); err != nil {
		return "", fmt.Errorf("failed to create domain definition: %w", err)
	}

	// Define the domain in libvirt
	if err := p.defineDomain(ctx, req.Name); err != nil {
		return "", fmt.Errorf("failed to define domain: %w", err)
	}

	log.Printf("INFO Successfully created VM with storage and cloud-init: %s", req.Name)
	return req.Name, nil
}

// Delete removes a VM using virsh and cleans up all associated resources
func (p *Provider) Delete(ctx context.Context, id string) (taskRef string, err error) {
	log.Printf("INFO Deleting VM and all associated resources: %s", id)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Check if domain exists
	domains, err := p.virshProvider.listDomains(ctx)
	if err != nil {
		return "", contracts.NewRetryableError("failed to list domains", err)
	}

	domainExists := false
	for _, domain := range domains {
		if domain.Name == id {
			domainExists = true
			break
		}
	}

	if !domainExists {
		log.Printf("INFO Domain %s does not exist, cleaning up any remaining resources", id)
		// Even if domain doesn't exist, try to clean up orphaned resources
		p.cleanupOrphanedResources(ctx, id)
		return "", nil
	}

	// Get disk paths before deleting the domain
	diskPaths, err := p.getDomainDiskPaths(ctx, id)
	if err != nil {
		log.Printf("WARN Failed to get disk paths for %s: %v", id, err)
		// Continue with deletion even if we can't get disk paths
	}

	// Get cloud-init ISO path before deleting the domain
	cloudInitISOPath, err := p.getCloudInitISOPath(ctx, id)
	if err != nil {
		log.Printf("WARN Failed to get cloud-init ISO path for %s: %v", id, err)
		// Continue with deletion
	}

	// Stop the domain if running
	if err := p.virshProvider.destroyDomain(ctx, id); err != nil {
		log.Printf("WARN Failed to destroy domain %s: %v", id, err)
		// Continue with undefine even if destroy fails
	}

	// Remove the domain definition (this should also remove storage if --remove-all-storage is used)
	// However, we'll explicitly delete disks to ensure cleanup
	if err := p.virshProvider.undefineDomain(ctx, id); err != nil {
		return "", contracts.NewRetryableError("failed to undefine domain", err)
	}

	// Delete disk images
	if len(diskPaths) > 0 {
		log.Printf("INFO Deleting %d disk(s) for VM %s", len(diskPaths), id)
		for _, diskPath := range diskPaths {
			if err := p.deleteDiskFile(ctx, diskPath); err != nil {
				log.Printf("WARN Failed to delete disk %s: %v", diskPath, err)
				// Continue with other deletions
			} else {
				log.Printf("INFO Successfully deleted disk: %s", diskPath)
			}
		}
	}

	// Delete cloud-init ISO
	if cloudInitISOPath != "" {
		if err := p.deleteCloudInitResources(ctx, id, cloudInitISOPath); err != nil {
			log.Printf("WARN Failed to delete cloud-init resources: %v", err)
			// Continue - not a critical error
		} else {
			log.Printf("INFO Successfully deleted cloud-init resources for: %s", id)
		}
	}

	log.Printf("INFO Successfully deleted domain and all resources: %s", id)
	return "", nil
}

// getDomainDiskPaths retrieves all disk paths for a domain
func (p *Provider) getDomainDiskPaths(ctx context.Context, domainName string) ([]string, error) {
	// Get domain XML to extract disk paths
	result, err := p.virshProvider.runVirshCommand(ctx, "dumpxml", domainName)
	if err != nil {
		return nil, fmt.Errorf("failed to dump domain XML: %w", err)
	}

	var diskPaths []string

	// Parse XML to find disk source files
	// Look for lines like: <source file='/var/lib/libvirt/images/vm-disk.qcow2'/>
	lines := strings.Split(result.Stdout, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "<source file=") && !strings.Contains(line, "device='disk'") {
			// Extract the file path from <source file='...'/>
			start := strings.Index(line, "file='")
			if start == -1 {
				start = strings.Index(line, "file=\"")
			}
			if start != -1 {
				start += 6 // len("file='") or len("file=\"")
				end := strings.IndexAny(line[start:], "\"'")
				if end != -1 {
					diskPath := line[start : start+end]
					// Skip cloud-init ISOs (we'll handle those separately)
					if !strings.HasSuffix(diskPath, "-cidata.iso") && !strings.HasSuffix(diskPath, "cloud-init.iso") {
						diskPaths = append(diskPaths, diskPath)
					}
				}
			}
		}
	}

	return diskPaths, nil
}

// getCloudInitISOPath retrieves the cloud-init ISO path for a domain
func (p *Provider) getCloudInitISOPath(ctx context.Context, domainName string) (string, error) {
	// Get domain XML
	result, err := p.virshProvider.runVirshCommand(ctx, "dumpxml", domainName)
	if err != nil {
		return "", fmt.Errorf("failed to dump domain XML: %w", err)
	}

	// Look for cloud-init ISO in XML
	lines := strings.Split(result.Stdout, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "<source file=") {
			// Extract the file path
			start := strings.Index(line, "file='")
			if start == -1 {
				start = strings.Index(line, "file=\"")
			}
			if start != -1 {
				start += 6
				end := strings.IndexAny(line[start:], "\"'")
				if end != -1 {
					filePath := line[start : start+end]
					// Check if this is a cloud-init ISO
					if strings.HasSuffix(filePath, "cloud-init.iso") || strings.Contains(filePath, "virtrigaud-cloudinit") {
						return filePath, nil
					}
				}
			}
		}
	}

	return "", nil
}

// deleteDiskFile deletes a disk file from the libvirt host
func (p *Provider) deleteDiskFile(ctx context.Context, diskPath string) error {
	log.Printf("INFO Deleting disk file: %s", diskPath)

	// Use rm to delete the disk file
	_, err := p.virshProvider.runVirshCommand(ctx, "!", "sudo", "rm", "-f", diskPath)
	if err != nil {
		return fmt.Errorf("failed to delete disk file %s: %w", diskPath, err)
	}

	return nil
}

// deleteCloudInitResources deletes cloud-init ISO and associated files
func (p *Provider) deleteCloudInitResources(ctx context.Context, domainName, isoPath string) error {
	log.Printf("INFO Deleting cloud-init resources for: %s", domainName)

	// Delete the cloud-init directory which contains ISO, user-data, and meta-data
	// Extract directory from ISO path by removing the filename
	lastSlash := strings.LastIndex(isoPath, "/")
	cloudInitDir := isoPath
	if lastSlash != -1 {
		cloudInitDir = isoPath[:lastSlash]
	}

	_, err := p.virshProvider.runVirshCommand(ctx, "!", "rm", "-rf", cloudInitDir)
	if err != nil {
		return fmt.Errorf("failed to delete cloud-init directory %s: %w", cloudInitDir, err)
	}

	return nil
}

// cleanupOrphanedResources attempts to clean up any resources that might be left behind
func (p *Provider) cleanupOrphanedResources(ctx context.Context, domainName string) {
	log.Printf("INFO Cleaning up orphaned resources for: %s", domainName)

	// Try to delete disk files with common naming patterns
	diskPatterns := []string{
		fmt.Sprintf("/var/lib/libvirt/images/%s-disk.qcow2", domainName),
		fmt.Sprintf("/var/lib/libvirt/images/%s.qcow2", domainName),
		fmt.Sprintf("/var/lib/libvirt/images/%s-disk", domainName),
	}

	for _, diskPath := range diskPatterns {
		_, err := p.virshProvider.runVirshCommand(ctx, "!", "sudo", "rm", "-f", diskPath)
		if err != nil {
			log.Printf("DEBUG Could not delete potential orphaned disk %s: %v", diskPath, err)
		} else {
			log.Printf("INFO Cleaned up orphaned disk: %s", diskPath)
		}
	}

	// Try to delete cloud-init directory
	cloudInitDir := fmt.Sprintf("/tmp/virtrigaud-cloudinit/%s", domainName)
	_, err := p.virshProvider.runVirshCommand(ctx, "!", "rm", "-rf", cloudInitDir)
	if err != nil {
		log.Printf("DEBUG Could not delete cloud-init directory %s: %v", cloudInitDir, err)
	} else {
		log.Printf("INFO Cleaned up orphaned cloud-init directory: %s", cloudInitDir)
	}
}

// Power controls VM power state using virsh
func (p *Provider) Power(ctx context.Context, id string, op contracts.PowerOp) (taskRef string, err error) {
	log.Printf("INFO Power operation %s on VM: %s", op, id)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	switch op {
	case contracts.PowerOpOn:
		err = p.virshProvider.startDomain(ctx, id)
		// After starting, sync the persistent XML to match the running state
		// This prevents "pending changes" in Cockpit by ensuring the persistent
		// definition matches what libvirt expanded (e.g., CPU features)
		if err == nil {
			if syncErr := p.syncPersistentXML(ctx, id); syncErr != nil {
				log.Printf("WARN Failed to sync persistent XML for %s: %v", id, syncErr)
				// Don't fail the power on operation for this
			}
		}
	case contracts.PowerOpOff:
		err = p.virshProvider.stopDomain(ctx, id)
	case contracts.PowerOpReboot:
		// Restart by stopping then starting
		if stopErr := p.virshProvider.stopDomain(ctx, id); stopErr != nil {
			log.Printf("WARN Failed to stop domain for reboot: %v", stopErr)
		}
		err = p.virshProvider.startDomain(ctx, id)
		// Sync persistent XML after reboot as well
		if err == nil {
			if syncErr := p.syncPersistentXML(ctx, id); syncErr != nil {
				log.Printf("WARN Failed to sync persistent XML for %s: %v", id, syncErr)
			}
		}
	case contracts.PowerOpShutdownGraceful:
		// Graceful shutdown for libvirt - attempt guest shutdown, fallback to force stop
		err = p.virshProvider.shutdownDomain(ctx, id)
		if err != nil {
			log.Printf("WARN Graceful shutdown failed for %s, falling back to force stop: %v", id, err)
			err = p.virshProvider.stopDomain(ctx, id)
		}
	default:
		return "", contracts.NewInvalidSpecError(fmt.Sprintf("unsupported power operation: %s", op), nil)
	}

	if err != nil {
		return "", contracts.NewRetryableError(fmt.Sprintf("failed to perform power operation %s", op), err)
	}

	log.Printf("INFO Successfully performed power operation %s on %s", op, id)
	return "", nil
}

// syncPersistentXML updates the persistent domain definition to match the running state
// This prevents "pending changes" in management tools like Cockpit by ensuring the
// persistent XML matches what libvirt expanded (e.g., host-model CPU to specific features)
func (p *Provider) syncPersistentXML(ctx context.Context, domainName string) error {
	log.Printf("INFO Syncing persistent XML definition for domain: %s", domainName)

	// Get the running domain XML (this includes expanded CPU features, etc.)
	result, err := p.virshProvider.runVirshCommand(ctx, "dumpxml", domainName)
	if err != nil {
		return fmt.Errorf("failed to dump running XML: %w", err)
	}

	// Write the running XML to a temporary file
	remotePath := fmt.Sprintf("/tmp/%s-sync.xml", domainName)
	heredocMarker := "EOF_SYNC_" + fmt.Sprintf("%d", time.Now().UnixNano())
	command := fmt.Sprintf("cat > '%s' << '%s'\n%s\n%s", remotePath, heredocMarker, result.Stdout, heredocMarker)

	_, err = p.virshProvider.runVirshCommand(ctx, "!", "bash", "-c", command)
	if err != nil {
		return fmt.Errorf("failed to write sync XML file: %w", err)
	}

	// Define the domain again with the running XML (this updates the persistent definition)
	_, err = p.virshProvider.runVirshCommand(ctx, "define", remotePath)
	if err != nil {
		return fmt.Errorf("failed to redefine domain: %w", err)
	}

	// Clean up temporary file
	_, cleanupErr := p.virshProvider.runVirshCommand(ctx, "!", "rm", "-f", remotePath)
	if cleanupErr != nil {
		log.Printf("WARN Failed to cleanup sync XML file: %v", cleanupErr)
	}

	log.Printf("INFO Successfully synced persistent XML for domain: %s", domainName)
	return nil
}

// Reconfigure updates VM configuration using virsh
func (p *Provider) Reconfigure(ctx context.Context, id string, desired contracts.CreateRequest) (taskRef string, err error) {
	log.Printf("INFO Reconfiguring VM: %s", id)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	hasChanges := false
	requiresRestart := false

	// Get current domain state
	domainState, err := p.virshProvider.getDomainState(ctx, id)
	if err != nil {
		return "", contracts.NewRetryableError("failed to get domain state", err)
	}

	isRunning := domainState == "running"
	log.Printf("INFO Domain %s current state: %s", id, domainState)

	// Get current domain info for comparison
	currentInfo, err := p.virshProvider.getDomainInfo(ctx, id)
	if err != nil {
		return "", contracts.NewRetryableError("failed to get current domain info", err)
	}

	// Handle CPU changes
	if desired.Class.CPU > 0 {
		currentCPUs, err := p.extractCPUCount(currentInfo)
		if err == nil && currentCPUs != desired.Class.CPU {
			log.Printf("INFO CPU change requested for %s: %d -> %d", id, currentCPUs, desired.Class.CPU)

			if isRunning {
				// Try online CPU change with --live flag
				_, err = p.virshProvider.runVirshCommand(ctx, "setvcpus", id,
					fmt.Sprintf("%d", desired.Class.CPU), "--live")
				if err != nil {
					log.Printf("WARN Online CPU change failed, will require restart: %v", err)
					requiresRestart = true
				} else {
					log.Printf("INFO Successfully changed CPUs online for domain: %s", id)
					hasChanges = true
				}
			} else {
				// Domain is off, change config
				_, err = p.virshProvider.runVirshCommand(ctx, "setvcpus", id,
					fmt.Sprintf("%d", desired.Class.CPU), "--config")
				if err != nil {
					log.Printf("WARN Failed to set CPUs in config: %v", err)
					requiresRestart = true
				} else {
					hasChanges = true
				}
			}
		}
	}

	// Handle Memory changes
	if desired.Class.MemoryMiB > 0 {
		currentMemoryKB, err := p.extractMemoryKB(currentInfo)
		desiredMemoryKB := int64(desired.Class.MemoryMiB) * 1024 // Convert MiB to KiB

		if err == nil && currentMemoryKB != desiredMemoryKB {
			log.Printf("INFO Memory change requested for %s: %d KiB -> %d KiB", id, currentMemoryKB, desiredMemoryKB)

			if isRunning {
				// Try online memory change with --live flag
				_, err = p.virshProvider.runVirshCommand(ctx, "setmem", id,
					fmt.Sprintf("%dK", desiredMemoryKB), "--live")
				if err != nil {
					log.Printf("WARN Online memory change failed, will require restart: %v", err)
					requiresRestart = true
				} else {
					log.Printf("INFO Successfully changed memory online for domain: %s", id)
					hasChanges = true
				}
			} else {
				// Domain is off, change config
				_, err = p.virshProvider.runVirshCommand(ctx, "setmem", id,
					fmt.Sprintf("%dK", desiredMemoryKB), "--config")
				if err != nil {
					log.Printf("WARN Failed to set memory in config: %v", err)
					requiresRestart = true
				} else {
					// Also update max memory
					_, _ = p.virshProvider.runVirshCommand(ctx, "setmaxmem", id,
						fmt.Sprintf("%dK", desiredMemoryKB), "--config")
					hasChanges = true
				}
			}
		}
	}

	// Handle Disk changes
	if len(desired.Disks) > 0 || (desired.Class.DiskDefaults != nil && desired.Class.DiskDefaults.SizeGiB > 0) {
		storageProvider := NewStorageProvider(p.virshProvider)

		// Get desired disk size
		var desiredDiskGB int
		if desired.Class.DiskDefaults != nil && desired.Class.DiskDefaults.SizeGiB > 0 {
			desiredDiskGB = int(desired.Class.DiskDefaults.SizeGiB)
		}

		if desiredDiskGB > 0 {
			// Find the VM's disk volume
			volumeName := fmt.Sprintf("%s-disk", id)

			// Try to resize the volume
			log.Printf("INFO Attempting to resize disk for VM %s to %dGB", id, desiredDiskGB)
			err = storageProvider.ResizeVolume(ctx, "default", volumeName, desiredDiskGB)
			if err != nil {
				log.Printf("WARN Disk resize failed: %v", err)
				// Disk resize failure is not fatal, just log it
			} else {
				log.Printf("INFO Successfully resized disk for VM: %s", id)
				hasChanges = true
			}
		}
	}

	// Log reconfiguration results
	if !hasChanges && !requiresRestart {
		log.Printf("INFO No configuration changes needed for domain: %s", id)
		return "", nil
	}

	if requiresRestart {
		log.Printf("WARN Some changes for domain %s require a restart to take effect", id)
		// Note: The caller (controller) should handle restarting the VM if needed
	}

	log.Printf("INFO Successfully reconfigured domain: %s", id)
	return "", nil
}

// getVNCPort extracts the VNC port from domain XML
func (p *Provider) getVNCPort(ctx context.Context, domainName string) (int, error) {
	// Get domain XML
	result, err := p.virshProvider.runVirshCommand(ctx, "dumpxml", domainName)
	if err != nil {
		return 0, fmt.Errorf("failed to get domain XML: %w", err)
	}

	// Parse XML to find VNC port
	// Look for <graphics type='vnc' port='XXXX'/>
	lines := strings.Split(result.Stdout, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "<graphics") && strings.Contains(line, "type='vnc'") {
			// Extract port attribute
			if portIdx := strings.Index(line, "port='"); portIdx != -1 {
				portStart := portIdx + 6 // len("port='")
				portEnd := strings.Index(line[portStart:], "'")
				if portEnd > 0 {
					portStr := line[portStart : portStart+portEnd]
					port, err := strconv.Atoi(portStr)
					if err == nil && port > 0 {
						return port, nil
					}
				}
			}
		}
	}

	return 0, fmt.Errorf("VNC port not found in domain XML")
}

// extractCPUCount extracts the CPU count from domain info map
func (p *Provider) extractCPUCount(domainInfo map[string]string) (int32, error) {
	cpuStr, exists := domainInfo["CPU(s)"]
	if !exists {
		return 0, fmt.Errorf("CPU count not found in domain info")
	}

	cpuCount, err := strconv.ParseInt(cpuStr, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("failed to parse CPU count: %w", err)
	}

	return int32(cpuCount), nil
}

// extractMemoryKB extracts the memory in KiB from domain info map
func (p *Provider) extractMemoryKB(domainInfo map[string]string) (int64, error) {
	memStr, exists := domainInfo["Max memory"]
	if !exists {
		// Try alternative key
		memStr, exists = domainInfo["Used memory"]
		if !exists {
			return 0, fmt.Errorf("memory not found in domain info")
		}
	}

	// Parse memory string (format: "XXXXXX KiB")
	memStr = strings.TrimSpace(memStr)
	memStr = strings.TrimSuffix(memStr, " KiB")
	memStr = strings.TrimSuffix(memStr, " kB")

	memKB, err := strconv.ParseInt(memStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse memory: %w", err)
	}

	return memKB, nil
}

// Describe returns comprehensive VM information using virsh (enhanced monitoring like vSphere)
func (p *Provider) Describe(ctx context.Context, id string) (contracts.DescribeResponse, error) {
	log.Printf("INFO Describing VM with comprehensive monitoring: %s", id)

	if p.virshProvider == nil {
		return contracts.DescribeResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Get comprehensive domain information (now includes enhanced monitoring)
	domainInfo, err := p.virshProvider.getDomainInfo(ctx, id)
	if err != nil {
		return contracts.DescribeResponse{}, contracts.NewRetryableError("failed to get domain info", err)
	}

	// Initialize guest agent provider for enhanced guest information
	guestAgent := NewGuestAgentProvider(p.virshProvider)

	// Extract power state (libvirt uses different names than vSphere)
	powerState := p.mapLibvirtPowerState(domainInfo["State"])

	// Extract IP addresses from enhanced domain info
	var ips []string
	if guestIPs := domainInfo["guest_ip_addresses"]; guestIPs != "" {
		ips = strings.Split(guestIPs, ",")
		// Filter out empty strings
		var validIPs []string
		for _, ip := range ips {
			if strings.TrimSpace(ip) != "" {
				validIPs = append(validIPs, strings.TrimSpace(ip))
			}
		}
		ips = validIPs
	}

	// Get primary IP (first valid IP)
	primaryIP := ""
	if len(ips) > 0 {
		primaryIP = ips[0]
	}

	// Extract comprehensive information for ProviderRawJson (like vSphere)
	hostname := domainInfo["guest_hostname"]
	if hostname == "" {
		hostname = domainInfo["Name"] // fallback to domain name
	}

	// If VM is running, try to get enhanced guest information via QEMU Guest Agent
	if powerState == "On" {
		if guestInfo, err := guestAgent.GetGuestInfo(ctx, id); err == nil {
			// Enhanced Guest OS Information
			if guestInfo.OSName != "" {
				domainInfo["guest_os"] = guestInfo.OSName
				domainInfo["guest_os_version"] = guestInfo.OSVersion
				domainInfo["guest_os_pretty_name"] = guestInfo.OSPrettyName
				domainInfo["guest_kernel_release"] = guestInfo.OSKernelRelease
				domainInfo["guest_machine"] = guestInfo.OSMachine
			}

			// Guest Agent Status and Version
			domainInfo["guest_agent_status"] = guestInfo.AgentStatus
			if guestInfo.AgentVersion != "" {
				domainInfo["guest_agent_version"] = guestInfo.AgentVersion
			}

			// Enhanced Network Information from Guest Agent
			if len(guestInfo.NetworkInterfaces) > 0 {
				var guestIPs []string
				var interfaceNames []string

				for _, iface := range guestInfo.NetworkInterfaces {
					interfaceNames = append(interfaceNames, iface.Name)
					guestIPs = append(guestIPs, iface.IPAddresses...)

					// Add detailed network statistics
					domainInfo[fmt.Sprintf("net_%s_rx_bytes", iface.Name)] = fmt.Sprintf("%d", iface.Statistics.RxBytes)
					domainInfo[fmt.Sprintf("net_%s_tx_bytes", iface.Name)] = fmt.Sprintf("%d", iface.Statistics.TxBytes)
					domainInfo[fmt.Sprintf("net_%s_rx_packets", iface.Name)] = fmt.Sprintf("%d", iface.Statistics.RxPackets)
					domainInfo[fmt.Sprintf("net_%s_tx_packets", iface.Name)] = fmt.Sprintf("%d", iface.Statistics.TxPackets)
					domainInfo[fmt.Sprintf("net_%s_mac", iface.Name)] = iface.HardwareAddr
				}

				// Use guest agent IPs if available (more accurate than virsh)
				if len(guestIPs) > 0 {
					ips = guestIPs
					primaryIP = guestIPs[0]
				}
				domainInfo["guest_network_interfaces"] = strings.Join(interfaceNames, ",")
			}

			// Guest Filesystem Information
			if len(guestInfo.Filesystems) > 0 {
				var mountpoints []string
				var totalDiskSpace uint64
				var usedDiskSpace uint64

				for _, fs := range guestInfo.Filesystems {
					mountpoints = append(mountpoints, fs.Mountpoint)
					totalDiskSpace += fs.TotalBytes
					usedDiskSpace += fs.UsedBytes

					// Add per-filesystem statistics
					safeMountpoint := strings.ReplaceAll(strings.ReplaceAll(fs.Mountpoint, "/", "_"), "-", "_")
					domainInfo[fmt.Sprintf("fs_%s_total", safeMountpoint)] = fmt.Sprintf("%d", fs.TotalBytes)
					domainInfo[fmt.Sprintf("fs_%s_used", safeMountpoint)] = fmt.Sprintf("%d", fs.UsedBytes)
					domainInfo[fmt.Sprintf("fs_%s_free", safeMountpoint)] = fmt.Sprintf("%d", fs.FreeBytes)
					domainInfo[fmt.Sprintf("fs_%s_type", safeMountpoint)] = fs.Type
				}

				domainInfo["guest_filesystems"] = strings.Join(mountpoints, ",")
				domainInfo["guest_disk_total"] = fmt.Sprintf("%d", totalDiskSpace)
				domainInfo["guest_disk_used"] = fmt.Sprintf("%d", usedDiskSpace)
				domainInfo["guest_disk_free"] = fmt.Sprintf("%d", totalDiskSpace-usedDiskSpace)
			}

			// Guest Time Information
			if !guestInfo.GuestTime.IsZero() {
				domainInfo["guest_time"] = guestInfo.GuestTime.Format(time.RFC3339)
				domainInfo["guest_time_sync"] = "available"
			}

			// Guest Users Information
			if len(guestInfo.Users) > 0 {
				var users []string
				for _, user := range guestInfo.Users {
					if user.Domain != "" {
						users = append(users, fmt.Sprintf("%s@%s", user.User, user.Domain))
					} else {
						users = append(users, user.User)
					}
				}
				domainInfo["guest_users"] = strings.Join(users, ",")
				domainInfo["guest_user_count"] = fmt.Sprintf("%d", len(guestInfo.Users))
			}

			log.Printf("INFO Enhanced guest information collected via QEMU Guest Agent for domain: %s", id)
		} else {
			log.Printf("DEBUG QEMU Guest Agent not available for domain %s: %v", id, err)
		}
	}

	// Add comprehensive monitoring fields to domain info for ProviderRaw
	domainInfo["primary_ip"] = primaryIP
	domainInfo["hostname"] = hostname
	domainInfo["tools_status"] = p.getToolsStatus(domainInfo)
	domainInfo["power_state_mapped"] = string(powerState)

	// Ensure guest OS is properly set
	if domainInfo["guest_os"] == "" && domainInfo["OS Type"] != "" {
		domainInfo["guest_os"] = domainInfo["OS Type"]
	}

	// Generate console URL (VNC/SPICE access info)
	consoleURL := ""
	if powerState == "On" {
		// Try to get VNC display information
		vncPort, err := p.getVNCPort(ctx, id)
		if err == nil && vncPort > 0 {
			// Build VNC URL
			// Extract host from libvirt URI
			host := "localhost" // Default to localhost
			if p.virshProvider != nil && p.virshProvider.uri != "" {
				if parsedURI, err := url.Parse(p.virshProvider.uri); err == nil && parsedURI.Host != "" {
					host = parsedURI.Host
					// Remove port from host if present
					if colonIdx := strings.Index(host, ":"); colonIdx != -1 {
						host = host[:colonIdx]
					}
				}
			}
			consoleURL = fmt.Sprintf("vnc://%s:%d", host, vncPort)
			domainInfo["vnc_port"] = fmt.Sprintf("%d", vncPort)
		}
	}

	// Convert virsh domain info to contracts format
	response := contracts.DescribeResponse{
		Exists:      true,
		PowerState:  string(powerState),
		IPs:         ips,
		ConsoleURL:  consoleURL,
		ProviderRaw: domainInfo, // Pass the enhanced domain info as provider-specific data
	}

	log.Printf("INFO Domain %s comprehensive state: power=%s, ips=%v, monitoring_data=collected", id, response.PowerState, ips)
	return response, nil
}

// IsTaskComplete checks if a task is complete (virsh operations are usually synchronous)
func (p *Provider) IsTaskComplete(ctx context.Context, taskRef string) (done bool, err error) {
	// Most virsh operations are synchronous, so tasks are immediately complete
	return true, nil
}

// mapLibvirtPowerState maps libvirt power states to VirtRigaud standard power states
func (p *Provider) mapLibvirtPowerState(libvirtState string) contracts.PowerState {
	switch strings.ToLower(libvirtState) {
	case "running":
		return "On"
	case "shut off", "shutoff":
		return "Off"
	case "paused", "suspended":
		return "Off" // Treat paused/suspended as Off for consistency with vSphere
	case "in shutdown", "shutting down":
		return "Off" // Transitioning to off
	default:
		return "Off" // Default to Off for unknown states
	}
}

// getToolsStatus determines guest tools equivalent status
func (p *Provider) getToolsStatus(domainInfo map[string]string) string {
	// Check QEMU Guest Agent status first (most accurate)
	if agentStatus := domainInfo["guest_agent_status"]; agentStatus != "" {
		switch agentStatus {
		case "available":
			return "toolsOk"
		case "not_available":
			return "toolsNotInstalled"
		default:
			return "toolsNotRunning"
		}
	}

	// Fallback: Check if we have guest agent connectivity indicators
	if guestHost := domainInfo["guest_hostname"]; guestHost != "" {
		return "toolsOk" // Guest agent is working
	}
	if guestIPs := domainInfo["guest_ip_addresses"]; guestIPs != "" {
		return "toolsOk" // We can get IP addresses from guest
	}
	if guestOS := domainInfo["guest_os"]; guestOS != "" && guestOS != domainInfo["OS Type"] {
		return "toolsOk" // We have enhanced guest OS info
	}

	return "toolsNotInstalled" // No guest agent connectivity
}

// ExecuteGuestCommand executes a command inside the guest via QEMU Guest Agent
func (p *Provider) ExecuteGuestCommand(ctx context.Context, id, command string) (string, error) {
	log.Printf("INFO Executing guest command in VM %s: %s", id, command)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	guestAgent := NewGuestAgentProvider(p.virshProvider)
	result, err := guestAgent.ExecuteGuestCommand(ctx, id, command)
	if err != nil {
		return "", contracts.NewRetryableError("failed to execute guest command", err)
	}

	log.Printf("INFO Successfully executed guest command in VM: %s", id)
	return result, nil
}

// SyncGuestTime synchronizes the guest time with the host
func (p *Provider) SyncGuestTime(ctx context.Context, id string) error {
	log.Printf("INFO Synchronizing guest time for VM: %s", id)

	if p.virshProvider == nil {
		return contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	guestAgent := NewGuestAgentProvider(p.virshProvider)
	if err := guestAgent.SetGuestTime(ctx, id); err != nil {
		return contracts.NewRetryableError("failed to sync guest time", err)
	}

	log.Printf("INFO Successfully synchronized guest time for VM: %s", id)
	return nil
}

// GetGuestInfo retrieves detailed guest information via QEMU Guest Agent
func (p *Provider) GetGuestInfo(ctx context.Context, id string) (*GuestAgentInfo, error) {
	log.Printf("INFO Retrieving detailed guest information for VM: %s", id)

	if p.virshProvider == nil {
		return nil, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	guestAgent := NewGuestAgentProvider(p.virshProvider)
	guestInfo, err := guestAgent.GetGuestInfo(ctx, id)
	if err != nil {
		return nil, contracts.NewRetryableError("failed to get guest info", err)
	}

	log.Printf("INFO Successfully retrieved guest information for VM: %s", id)
	return guestInfo, nil
}

// extractImageSpec extracts the image specification from the request
func (p *Provider) extractImageSpec(req contracts.CreateRequest) string {
	// Priority 1: Use explicit path from VMImage (for local template images)
	if req.Image.Path != "" {
		log.Printf("INFO Using image path from VMImage: %s", req.Image.Path)
		return req.Image.Path
	}

	// Priority 2: Use URL from VMImage (for remote images)
	if req.Image.URL != "" {
		log.Printf("INFO Using image URL from VMImage: %s", req.Image.URL)
		return req.Image.URL
	}

	// Priority 3: Use template name if provided
	if req.Image.TemplateName != "" {
		log.Printf("INFO Using template name from VMImage: %s", req.Image.TemplateName)
		return req.Image.TemplateName
	}

	// No image specified - will create empty disk
	log.Printf("INFO No image specified in VMImage, will create empty disk")
	return ""
}

// extractDiskSize extracts the disk size from VMClass DiskDefaults
func (p *Provider) extractDiskSize(req contracts.CreateRequest) int {
	// Check if VMClass has DiskDefaults with size specified
	if req.Class.DiskDefaults != nil && req.Class.DiskDefaults.SizeGiB > 0 {
		log.Printf("INFO Using disk size from VMClass: %dGB", req.Class.DiskDefaults.SizeGiB)
		return int(req.Class.DiskDefaults.SizeGiB)
	}

	// Default to 20GB if not specified
	log.Printf("INFO No disk size specified in VMClass, using default: 20GB")
	return 20
}

// generateDefaultCloudInit generates a default cloud-init configuration
func (p *Provider) generateDefaultCloudInit(vmName string) string {
	return fmt.Sprintf(`#cloud-config
hostname: %s
users:
  - name: ubuntu
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    ssh_authorized_keys:
      - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIN7lHIuo2QJBkdVDL79bl+tEmJh3pBz7rHImwvNMjenK
      
packages:
  - qemu-guest-agent
  - htop
  - stress
  
runcmd:
  - systemctl enable qemu-guest-agent
  - systemctl start qemu-guest-agent
  - echo "VM %s ready" > /tmp/vm-ready
  
final_message: "VM %s is ready!"
`, vmName, vmName, vmName)
}

// generateNetworkInterfacesXML creates network interface XML from network attachments
func (p *Provider) generateNetworkInterfacesXML(networks []contracts.NetworkAttachment) string {
	if len(networks) == 0 {
		// Default to user network if no networks specified
		return `    <interface type='user'>
      <model type='virtio'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x03' function='0x0'/>
    </interface>`
	}

	var interfacesXML string
	for idx, net := range networks {
		// Determine network model (default to virtio)
		model := "virtio"
		if net.Model != "" {
			model = net.Model
		}

		// Determine PCI slot (start at 0x03, increment for each interface)
		pciSlot := fmt.Sprintf("0x%02x", 3+idx)

		// Generate MAC address if specified
		macXML := ""
		if net.MacAddress != "" {
			macXML = fmt.Sprintf("\n      <mac address='%s'/>", net.MacAddress)
		}

		var interfaceXML string

		// Determine interface type and configuration
		if net.Bridge != "" {
			// Bridge network
			interfaceXML = fmt.Sprintf(`    <interface type='bridge'>%s
      <source bridge='%s'/>
      <model type='%s'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='%s' function='0x0'/>
    </interface>`, macXML, net.Bridge, model, pciSlot)
		} else if net.NetworkName != "" {
			// Libvirt managed network
			interfaceXML = fmt.Sprintf(`    <interface type='network'>%s
      <source network='%s'/>
      <model type='%s'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='%s' function='0x0'/>
    </interface>`, macXML, net.NetworkName, model, pciSlot)
		} else {
			// Default to user network (NAT)
			interfaceXML = fmt.Sprintf(`    <interface type='user'>%s
      <model type='%s'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='%s' function='0x0'/>
    </interface>`, macXML, model, pciSlot)
		}

		if idx > 0 {
			interfacesXML += "\n"
		}
		interfacesXML += interfaceXML
	}

	return interfacesXML
}

// generateDomainXMLWithStorage creates libvirt domain XML with proper storage configuration
func (p *Provider) generateDomainXMLWithStorage(ctx context.Context, req contracts.CreateRequest, diskPath, cloudInitISOPath string) (string, error) {
	// Extract specifications from request
	cpuCount := int32(1)    // default
	memoryMB := int64(1024) // default 1GB

	// Extract from VMClass
	if req.Class.CPU > 0 {
		cpuCount = req.Class.CPU
	}

	if req.Class.MemoryMiB > 0 {
		memoryMB = int64(req.Class.MemoryMiB)
	}

	// Extract performance and security features
	var nestedVirtualization bool
	var vtdEnabled bool
	var secureBoot bool
	var tpmEnabled bool

	if req.Class.PerformanceProfile != nil {
		nestedVirtualization = req.Class.PerformanceProfile.NestedVirtualization
	}

	if req.Class.SecurityProfile != nil {
		vtdEnabled = req.Class.SecurityProfile.VTDEnabled
		secureBoot = req.Class.SecurityProfile.SecureBoot
		tpmEnabled = req.Class.SecurityProfile.TPMEnabled
	}

	// Determine machine type (q35 required for PCIe features, secure boot, and passthrough)
	machineType := "pc"
	if req.Class.PCIeTopology != nil && req.Class.PCIeTopology.MachineType != "" {
		machineType = req.Class.PCIeTopology.MachineType
	}
	// Force q35 for secure boot or PCI passthrough
	if secureBoot || len(req.PCIPassthrough) > 0 {
		machineType = "q35"
	}

	// Generate UUID for the domain
	uuid := p.generateUUID()

	// Determine disk bus based on machine type
	diskBus := "virtio"
	diskSlot := "0x07"
	if machineType == "q35" {
		diskSlot = "0x04" // Different slot for q35
	}

	// Build disk devices XML
	diskDevicesXML := fmt.Sprintf(`    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='%s'/>
      <target dev='vda' bus='%s'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='%s' function='0x0'/>
    </disk>`, diskPath, diskBus, diskSlot)

	// Add cloud-init ISO if available
	if cloudInitISOPath != "" {
		if machineType == "q35" {
			// q35 uses SATA instead of IDE
			diskDevicesXML += fmt.Sprintf(`
    <disk type='file' device='cdrom'>
      <driver name='qemu' type='raw'/>
      <source file='%s'/>
      <target dev='sda' bus='sata'/>
      <readonly/>
    </disk>`, cloudInitISOPath)
		} else {
			diskDevicesXML += fmt.Sprintf(`
    <disk type='file' device='cdrom'>
      <driver name='qemu' type='raw'/>
      <source file='%s'/>
      <target dev='hda' bus='ide'/>
      <readonly/>
      <address type='drive' controller='0' bus='0' target='0' unit='0'/>
    </disk>`, cloudInitISOPath)
		}
	}

	// Build features XML based on configuration
	featuresXML := `    <acpi/>
    <apic/>`

	if secureBoot {
		featuresXML += `
    <smm state='on'>
      <tseg unit='MiB'>16</tseg>
    </smm>`
	}

	if vtdEnabled {
		featuresXML += `
    <iommu model='intel'/>` // or 'amd' for AMD systems
	}

	// Build CPU configuration with topology and NUMA support
	cpuXML := p.generateCPUXML(req.Class.CPUTopology, req.Class.NUMATopology, nestedVirtualization)

	// Build CPU tuning XML
	cpuTuneXML := p.generateCPUTuneXML(ctx, req.Class.CPUTune, req.Class.NUMATopology)

	// Build OS configuration with secure boot and machine type
	osXML := p.generateOSXML(machineType, secureBoot)

	// Build devices XML with TPM if needed
	devicesXML := fmt.Sprintf(`    <emulator>/usr/bin/qemu-system-x86_64</emulator>
%s`, diskDevicesXML)

	if tpmEnabled {
		devicesXML += `
    <tpm model='tpm-tis'>
      <backend type='emulator' version='2.0'/>
    </tpm>`
	}

	// Generate network interfaces based on request
	networkInterfacesXML := p.generateNetworkInterfacesXML(req.Networks)

	// Generate PCIe controllers based on topology
	pcieControllersXML := p.generatePCIeControllersXML(machineType, req.Class.PCIeTopology)

	// Generate PCI passthrough devices
	pciPassthroughXML := p.generatePCIPassthroughXML(req.PCIPassthrough, req.Class.PCIeTopology)

	// Build complete domain XML
	var domainXML string
	if machineType == "q35" {
		domainXML = p.generateQ35DomainXML(req.Name, uuid, memoryMB, cpuCount, osXML, featuresXML,
			cpuXML, cpuTuneXML, devicesXML, networkInterfacesXML, pcieControllersXML, pciPassthroughXML)
	} else {
		domainXML = p.generatePCDomainXML(req.Name, uuid, memoryMB, cpuCount, osXML, featuresXML,
			cpuXML, cpuTuneXML, devicesXML, networkInterfacesXML, pcieControllersXML, pciPassthroughXML)
	}

	return domainXML, nil
}

// generateCPUXML creates the CPU configuration XML with topology and NUMA
func (p *Provider) generateCPUXML(topology *contracts.CPUTopology, numa *contracts.NUMATopology, nestedVirt bool) string {
	cpuXML := `<cpu mode='host-passthrough' check='none'>`

	// Add CPU topology if specified
	if topology != nil {
		sockets := int32(1)
		dies := int32(1)
		cores := int32(1)
		threads := int32(1)

		if topology.Sockets != nil {
			sockets = *topology.Sockets
		}
		if topology.Dies != nil {
			dies = *topology.Dies
		}
		if topology.Cores != nil {
			cores = *topology.Cores
		}
		if topology.Threads != nil {
			threads = *topology.Threads
		}

		cpuXML += fmt.Sprintf(`
    <topology sockets='%d' dies='%d' cores='%d' threads='%d'/>`, sockets, dies, cores, threads)
	}

	// Add NUMA topology if specified
	if numa != nil && len(numa.Cells) > 0 {
		cpuXML += `
    <numa>`
		for _, cell := range numa.Cells {
			// Convert MiB to KiB for libvirt
			memoryKiB := cell.MemoryMiB * 1024
			cpuXML += fmt.Sprintf(`
      <cell id='%d' cpus='%s' memory='%d' unit='KiB'/>`, cell.ID, cell.CPUs, memoryKiB)
		}
		cpuXML += `
    </numa>`
	}

	// Add nested virtualization features
	if nestedVirt {
		cpuXML += `
    <feature policy='require' name='vmx'/>
    <feature policy='require' name='svm'/>`
	}

	cpuXML += `
  </cpu>`
	return cpuXML
}

// HostNUMATopology represents the host's NUMA topology
type HostNUMATopology struct {
	// Nodes maps NUMA node ID to the list of CPU IDs in that node
	Nodes map[int][]int
	// TotalCPUs is the total number of CPUs on the host
	TotalCPUs int
}

// getHostNUMATopology queries the hypervisor for its NUMA topology via virsh capabilities
func (p *Provider) getHostNUMATopology(ctx context.Context) (*HostNUMATopology, error) {
	result, err := p.virshProvider.runVirshCommand(ctx, "capabilities")
	if err != nil {
		return nil, fmt.Errorf("failed to get host capabilities: %w", err)
	}

	topology := &HostNUMATopology{
		Nodes: make(map[int][]int),
	}

	// Parse the XML to extract NUMA topology
	// Looking for: <cell id='N'>...<cpu id='M'/>...</cell>
	lines := strings.Split(result.Stdout, "\n")
	var currentCell int = -1
	inTopology := false

	for _, line := range lines {
		line = strings.TrimSpace(line)

		// Track when we're in the topology section
		if strings.Contains(line, "<topology>") {
			inTopology = true
			continue
		}
		if strings.Contains(line, "</topology>") {
			inTopology = false
			continue
		}

		if !inTopology {
			continue
		}

		// Parse cell ID: <cell id='0'>
		if strings.HasPrefix(line, "<cell ") && strings.Contains(line, "id=") {
			cellID := p.extractXMLAttr(line, "id")
			if cellID != "" {
				if id, err := strconv.Atoi(cellID); err == nil {
					currentCell = id
					topology.Nodes[currentCell] = []int{}
				}
			}
			continue
		}

		// Parse CPU ID: <cpu id='0' socket_id='0' .../>
		if currentCell >= 0 && strings.HasPrefix(line, "<cpu ") && strings.Contains(line, "id=") {
			cpuID := p.extractXMLAttr(line, "id")
			if cpuID != "" {
				if id, err := strconv.Atoi(cpuID); err == nil {
					topology.Nodes[currentCell] = append(topology.Nodes[currentCell], id)
					topology.TotalCPUs++
				}
			}
		}

		// End of cell
		if strings.HasPrefix(line, "</cell>") {
			currentCell = -1
		}
	}

	if len(topology.Nodes) == 0 {
		return nil, fmt.Errorf("no NUMA topology found in host capabilities")
	}

	log.Printf("INFO Host NUMA topology discovered: %d nodes, %d total CPUs", len(topology.Nodes), topology.TotalCPUs)
	for nodeID, cpus := range topology.Nodes {
		log.Printf("INFO   NUMA node %d: CPUs %v", nodeID, cpus)
	}

	return topology, nil
}

// extractXMLAttr extracts an attribute value from a simple XML tag
func (p *Provider) extractXMLAttr(line, attr string) string {
	// Look for attr='value' or attr="value"
	patterns := []string{
		attr + "='",
		attr + "=\"",
	}

	for _, pattern := range patterns {
		if idx := strings.Index(line, pattern); idx != -1 {
			start := idx + len(pattern)
			end := strings.IndexAny(line[start:], "'\"")
			if end != -1 {
				return line[start : start+end]
			}
		}
	}
	return ""
}

// generateCPUTuneXML creates the CPU tuning XML for vCPU pinning
func (p *Provider) generateCPUTuneXML(ctx context.Context, cpuTune *contracts.CPUTune, numa *contracts.NUMATopology) string {
	if cpuTune == nil {
		return ""
	}

	var pins []string

	// Handle explicit VCPUPins (takes precedence)
	if len(cpuTune.VCPUPins) > 0 {
		for _, pin := range cpuTune.VCPUPins {
			pins = append(pins, fmt.Sprintf(`    <vcpupin vcpu='%d' cpuset='%s'/>`, pin.VCPU, pin.CPUSet))
		}
	} else if cpuTune.AutoPin && numa != nil && len(numa.Cells) > 0 && len(cpuTune.HostNUMANodes) > 0 {
		// Query host NUMA topology for auto-pin
		hostTopology, err := p.getHostNUMATopology(ctx)
		if err != nil {
			log.Printf("WARN Failed to get host NUMA topology for auto-pin: %v", err)
			log.Printf("WARN Falling back to 1:1 vCPU mapping")
			pins = p.generateAutoPinsFallback(numa, cpuTune.HostNUMANodes)
		} else {
			// Auto-generate pins using actual host topology
			pins = p.generateAutoPins(numa, cpuTune.HostNUMANodes, hostTopology)
		}
	}

	// If no pins, return empty
	if len(pins) == 0 && cpuTune.EmulatorPin == "" && len(cpuTune.IOThreadPins) == 0 {
		return ""
	}

	cpuTuneXML := `  <cputune>
`

	// Add vCPU pins
	for _, pin := range pins {
		cpuTuneXML += pin + "\n"
	}

	// Add emulator pin
	if cpuTune.EmulatorPin != "" {
		cpuTuneXML += fmt.Sprintf(`    <emulatorpin cpuset='%s'/>
`, cpuTune.EmulatorPin)
	}

	// Add I/O thread pins
	for _, ioPin := range cpuTune.IOThreadPins {
		cpuTuneXML += fmt.Sprintf(`    <iothreadpin iothread='%d' cpuset='%s'/>
`, ioPin.IOThread, ioPin.CPUSet)
	}

	cpuTuneXML += `  </cputune>`
	return cpuTuneXML
}

// generateAutoPins generates vCPU pins from NUMA topology using actual host topology
func (p *Provider) generateAutoPins(numa *contracts.NUMATopology, hostNUMANodes map[string]int32, hostTopology *HostNUMATopology) []string {
	var pins []string

	for _, cell := range numa.Cells {
		cellIDStr := fmt.Sprintf("%d", cell.ID)
		hostNodeID, ok := hostNUMANodes[cellIDStr]
		if !ok {
			log.Printf("WARN No host NUMA node mapping for VM NUMA cell %d, skipping", cell.ID)
			continue
		}

		// Get host CPUs for this NUMA node
		hostCPUs, ok := hostTopology.Nodes[int(hostNodeID)]
		if !ok {
			log.Printf("WARN Host NUMA node %d not found in topology, skipping", hostNodeID)
			continue
		}

		// Parse the vCPU list for this VM NUMA cell (e.g., "0-15" or "0,2,4,6")
		vcpuList := p.parseCPUList(cell.CPUs)

		if len(vcpuList) > len(hostCPUs) {
			log.Printf("WARN VM NUMA cell %d has %d vCPUs but host NUMA node %d only has %d CPUs",
				cell.ID, len(vcpuList), hostNodeID, len(hostCPUs))
		}

		// Pin each vCPU to a corresponding host CPU in the target NUMA node
		for i, vcpu := range vcpuList {
			if i >= len(hostCPUs) {
				// More vCPUs than host CPUs - wrap around
				hostCPU := hostCPUs[i%len(hostCPUs)]
				log.Printf("WARN vCPU %d wrapping to host CPU %d (oversubscribed)", vcpu, hostCPU)
				pins = append(pins, fmt.Sprintf(`    <vcpupin vcpu='%d' cpuset='%d'/>`, vcpu, hostCPU))
			} else {
				// Direct 1:1 mapping within the NUMA node
				hostCPU := hostCPUs[i]
				pins = append(pins, fmt.Sprintf(`    <vcpupin vcpu='%d' cpuset='%d'/>`, vcpu, hostCPU))
			}
		}

		log.Printf("INFO Auto-pinned VM NUMA cell %d (%d vCPUs) to host NUMA node %d", cell.ID, len(vcpuList), hostNodeID)
	}

	return pins
}

// generateAutoPinsFallback generates vCPU pins without host topology (1:1 mapping)
func (p *Provider) generateAutoPinsFallback(numa *contracts.NUMATopology, hostNUMANodes map[string]int32) []string {
	var pins []string

	for _, cell := range numa.Cells {
		cellIDStr := fmt.Sprintf("%d", cell.ID)
		_, ok := hostNUMANodes[cellIDStr]
		if !ok {
			continue
		}

		// Parse the CPU list (e.g., "0-15" or "0,2,4,6")
		cpuList := p.parseCPUList(cell.CPUs)

		// Simple 1:1 mapping - assumes vCPU N maps to host CPU N
		for _, vcpu := range cpuList {
			pins = append(pins, fmt.Sprintf(`    <vcpupin vcpu='%d' cpuset='%d'/>`, vcpu, vcpu))
		}
	}

	return pins
}

// parseCPUList parses CPU specifications like "0-15" or "0,2,4,6"
func (p *Provider) parseCPUList(cpuSpec string) []int {
	var cpus []int

	// Handle comma-separated values
	parts := strings.Split(cpuSpec, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if strings.Contains(part, "-") {
			// Handle range
			rangeParts := strings.Split(part, "-")
			if len(rangeParts) == 2 {
				start, err1 := strconv.Atoi(rangeParts[0])
				end, err2 := strconv.Atoi(rangeParts[1])
				if err1 == nil && err2 == nil {
					for i := start; i <= end; i++ {
						cpus = append(cpus, i)
					}
				}
			}
		} else {
			// Single CPU
			if cpu, err := strconv.Atoi(part); err == nil {
				cpus = append(cpus, cpu)
			}
		}
	}

	return cpus
}

// generateOSXML creates the OS configuration XML
func (p *Provider) generateOSXML(machineType string, secureBoot bool) string {
	if secureBoot {
		return `    <type arch='x86_64' machine='q35'>hvm</type>
    <loader readonly='yes' type='pflash' secure='yes'>/usr/share/OVMF/OVMF_CODE_4M.secboot.fd</loader>
    <nvram template='/usr/share/OVMF/OVMF_VARS_4M.fd'/>
    <boot dev='hd'/>
    <boot dev='cdrom'/>`
	}

	return fmt.Sprintf(`    <type arch='x86_64' machine='%s'>hvm</type>
    <boot dev='hd'/>
    <boot dev='cdrom'/>`, machineType)
}

// generatePCIeControllersXML creates PCIe controller XML for advanced topology
func (p *Provider) generatePCIeControllersXML(machineType string, pcieTopology *contracts.PCIeTopology) string {
	if pcieTopology == nil || machineType != "q35" {
		return ""
	}

	var controllersXML string
	controllerIndex := 10 // Start after standard controllers

	// Track bus assignments for reference resolution
	busIndexMap := make(map[string]int)

	// Generate expander buses for NUMA-aware topology
	for _, expander := range pcieTopology.ExpanderBuses {
		controllersXML += fmt.Sprintf(`
    <controller type='pci' index='%d' model='pcie-expander-bus'>
      <model name='pxb-pcie'/>
      <target busNr='%d'>
        <node>%d</node>
      </target>
    </controller>`, controllerIndex, expander.Bus, expander.NUMANode)

		busIndexMap[expander.ID] = controllerIndex
		controllerIndex++
	}

	// Generate root ports
	for _, rootPort := range pcieTopology.RootPorts {
		// Resolve parent bus
		parentBus := "0" // Default to root complex
		if rootPort.Bus != "" && rootPort.Bus != "pcie.0" {
			if idx, ok := busIndexMap[rootPort.Bus]; ok {
				parentBus = fmt.Sprintf("%d", idx)
			}
		}

		chassisAttr := ""
		if rootPort.Chassis != nil {
			chassisAttr = fmt.Sprintf(" chassis='%d'", *rootPort.Chassis)
		}

		multifunctionAttr := ""
		if rootPort.Multifunction {
			multifunctionAttr = " multifunction='on'"
		}

		controllersXML += fmt.Sprintf(`
    <controller type='pci' index='%d' model='pcie-root-port'>
      <model name='pcie-root-port'/>
      <target%s port='0x%x'/>
      <address type='pci' domain='0x0000' bus='0x%s' slot='0x%02x' function='0x0'%s/>
    </controller>`, controllerIndex, chassisAttr, rootPort.Slot, parentBus, rootPort.Slot, multifunctionAttr)

		busIndexMap[rootPort.ID] = controllerIndex
		controllerIndex++
	}

	// Generate PCIe switches
	for _, pciSwitch := range pcieTopology.Switches {
		// Upstream port
		upstreamParentBus := "0"
		if pciSwitch.UpstreamPort.Bus != "" {
			if idx, ok := busIndexMap[pciSwitch.UpstreamPort.Bus]; ok {
				upstreamParentBus = fmt.Sprintf("%d", idx)
			}
		}

		upstreamFunction := int32(0)
		if pciSwitch.UpstreamPort.Function != nil {
			upstreamFunction = *pciSwitch.UpstreamPort.Function
		}

		controllersXML += fmt.Sprintf(`
    <controller type='pci' index='%d' model='pcie-switch-upstream-port'>
      <address type='pci' domain='0x0000' bus='0x%s' slot='0x%02x' function='0x%x'/>
    </controller>`, controllerIndex, upstreamParentBus, pciSwitch.UpstreamPort.Slot, upstreamFunction)

		upstreamIndex := controllerIndex
		busIndexMap[pciSwitch.ID+"-upstream"] = controllerIndex
		controllerIndex++

		// Downstream ports
		for i, downPort := range pciSwitch.DownstreamPorts {
			downFunction := int32(0)
			if downPort.Function != nil {
				downFunction = *downPort.Function
			}

			controllersXML += fmt.Sprintf(`
    <controller type='pci' index='%d' model='pcie-switch-downstream-port'>
      <address type='pci' domain='0x0000' bus='0x%02x' slot='0x%02x' function='0x%x'/>
    </controller>`, controllerIndex, upstreamIndex, downPort.Slot, downFunction)

			busIndexMap[fmt.Sprintf("%s-down%d", pciSwitch.ID, i)] = controllerIndex
			controllerIndex++
		}
	}

	return controllersXML
}

// generatePCIPassthroughXML creates PCI passthrough device XML
func (p *Provider) generatePCIPassthroughXML(devices []contracts.PCIPassthroughDevice, pcieTopology *contracts.PCIeTopology) string {
	if len(devices) == 0 {
		return ""
	}

	var passthroughXML string

	// Build bus index map from topology for address resolution
	busIndexMap := make(map[string]int)
	if pcieTopology != nil {
		idx := 10
		for _, exp := range pcieTopology.ExpanderBuses {
			busIndexMap[exp.ID] = idx
			idx++
		}
		for _, rp := range pcieTopology.RootPorts {
			busIndexMap[rp.ID] = idx
			idx++
		}
	}

	for _, device := range devices {
		driver := device.Driver
		if driver == "" {
			driver = "vfio"
		}

		// Source address (host PCI device)
		domain := device.Source.Domain
		if domain == "" {
			domain = "0x0000"
		}

		passthroughXML += fmt.Sprintf(`
    <hostdev mode='subsystem' type='pci' managed='yes'>
      <driver name='%s'/>
      <source>
        <address domain='%s' bus='%s' slot='%s' function='%s'/>
      </source>`, driver, domain, device.Source.Bus, device.Source.Slot, device.Source.Function)

		// Placement address (where to attach in VM)
		if device.Placement != nil {
			targetBus := "0x00"
			if device.Placement.Bus != "" {
				if idx, ok := busIndexMap[device.Placement.Bus]; ok {
					targetBus = fmt.Sprintf("0x%02x", idx)
				}
			}

			slot := int32(0)
			if device.Placement.Slot != nil {
				slot = *device.Placement.Slot
			}

			function := int32(0)
			if device.Placement.Function != nil {
				function = *device.Placement.Function
			}

			passthroughXML += fmt.Sprintf(`
      <address type='pci' domain='0x0000' bus='%s' slot='0x%02x' function='0x%x'/>`, targetBus, slot, function)
		}

		// ROM configuration
		if device.ROM != nil {
			romEnabled := true
			if device.ROM.Enabled != nil {
				romEnabled = *device.ROM.Enabled
			}

			if device.ROM.File != "" {
				passthroughXML += fmt.Sprintf(`
      <rom file='%s'/>`, device.ROM.File)
			} else if !romEnabled {
				passthroughXML += `
      <rom bar='off'/>`
			}
		}

		passthroughXML += `
    </hostdev>`
	}

	return passthroughXML
}

// generateQ35DomainXML creates domain XML for q35 machine type
func (p *Provider) generateQ35DomainXML(name, uuid string, memoryMB int64, cpuCount int32,
	osXML, featuresXML, cpuXML, cpuTuneXML, devicesXML, networkInterfacesXML, pcieControllersXML, pciPassthroughXML string) string {

	// Build cputune section
	cpuTuneSection := ""
	if cpuTuneXML != "" {
		cpuTuneSection = "\n" + cpuTuneXML
	}

	return fmt.Sprintf(`<domain type='kvm'>
  <name>%s</name>
  <uuid>%s</uuid>
  <memory unit='MiB'>%d</memory>
  <currentMemory unit='MiB'>%d</currentMemory>
  <vcpu placement='static'>%d</vcpu>%s
  <os>
%s
  </os>
  <features>
%s
  </features>
  %s
  <clock offset='utc'>
    <timer name='rtc' tickpolicy='catchup'/>
    <timer name='pit' tickpolicy='delay'/>
    <timer name='hpet' present='no'/>
  </clock>
  <on_poweroff>destroy</on_poweroff>
  <on_reboot>restart</on_reboot>
  <on_crash>destroy</on_crash>
  <devices>
%s
    <controller type='usb' index='0' model='qemu-xhci'>
      <address type='pci' domain='0x0000' bus='0x02' slot='0x00' function='0x0'/>
    </controller>
    <controller type='pci' index='0' model='pcie-root'/>
    <controller type='pci' index='1' model='pcie-root-port'>
      <model name='pcie-root-port'/>
      <target chassis='1' port='0x10'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x02' function='0x0' multifunction='on'/>
    </controller>
    <controller type='pci' index='2' model='pcie-root-port'>
      <model name='pcie-root-port'/>
      <target chassis='2' port='0x11'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x02' function='0x1'/>
    </controller>
    <controller type='pci' index='3' model='pcie-root-port'>
      <model name='pcie-root-port'/>
      <target chassis='3' port='0x12'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x02' function='0x2'/>
    </controller>
    <controller type='pci' index='4' model='pcie-root-port'>
      <model name='pcie-root-port'/>
      <target chassis='4' port='0x13'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x02' function='0x3'/>
    </controller>
    <controller type='sata' index='0'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x1f' function='0x2'/>
    </controller>
    <controller type='virtio-serial' index='0'>
      <address type='pci' domain='0x0000' bus='0x03' slot='0x00' function='0x0'/>
    </controller>%s
%s
%s
    <serial type='pty'>
      <target type='isa-serial' port='0'>
        <model name='isa-serial'/>
      </target>
    </serial>
    <console type='pty'>
      <target type='serial' port='0'/>
    </console>
    <channel type='unix'>
      <target type='virtio' name='org.qemu.guest_agent.0'/>
      <address type='virtio-serial' controller='0' bus='0' port='1'/>
    </channel>
    <input type='tablet' bus='usb'>
      <address type='usb' bus='0' port='1'/>
    </input>
    <input type='mouse' bus='ps2'/>
    <input type='keyboard' bus='ps2'/>
    <graphics type='vnc' port='-1' autoport='yes' listen='127.0.0.1'>
      <listen type='address' address='127.0.0.1'/>
    </graphics>
    <sound model='ich9'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x1b' function='0x0'/>
    </sound>
    <video>
      <model type='qxl' ram='65536' vram='65536' vgamem='16384' heads='1' primary='yes'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x01' function='0x0'/>
    </video>
    <memballoon model='virtio'>
      <address type='pci' domain='0x0000' bus='0x05' slot='0x00' function='0x0'/>
    </memballoon>
  </devices>
</domain>`,
		name,
		uuid,
		memoryMB,
		memoryMB,
		cpuCount,
		cpuTuneSection,
		osXML,
		featuresXML,
		cpuXML,
		devicesXML,
		pcieControllersXML,
		networkInterfacesXML,
		pciPassthroughXML)
}

// generatePCDomainXML creates domain XML for standard PC machine type
func (p *Provider) generatePCDomainXML(name, uuid string, memoryMB int64, cpuCount int32,
	osXML, featuresXML, cpuXML, cpuTuneXML, devicesXML, networkInterfacesXML, pcieControllersXML, pciPassthroughXML string) string {

	// Build cputune section
	cpuTuneSection := ""
	if cpuTuneXML != "" {
		cpuTuneSection = "\n" + cpuTuneXML
	}

	return fmt.Sprintf(`<domain type='kvm'>
  <name>%s</name>
  <uuid>%s</uuid>
  <memory unit='MiB'>%d</memory>
  <currentMemory unit='MiB'>%d</currentMemory>
  <vcpu placement='static'>%d</vcpu>%s
  <os>
%s
  </os>
  <features>
%s
  </features>
  %s
  <clock offset='utc'>
    <timer name='rtc' tickpolicy='catchup'/>
    <timer name='pit' tickpolicy='delay'/>
    <timer name='hpet' present='no'/>
  </clock>
  <on_poweroff>destroy</on_poweroff>
  <on_reboot>restart</on_reboot>
  <on_crash>destroy</on_crash>
  <devices>
%s
    <controller type='usb' index='0' model='ich9-ehci1'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x05' function='0x7'/>
    </controller>
    <controller type='usb' index='0' model='ich9-uhci1'>
      <master startport='0'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x05' function='0x0' multifunction='on'/>
    </controller>
    <controller type='usb' index='0' model='ich9-uhci2'>
      <master startport='2'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x05' function='0x1'/>
    </controller>
    <controller type='usb' index='0' model='ich9-uhci3'>
      <master startport='4'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x05' function='0x2'/>
    </controller>
    <controller type='pci' index='0' model='pci-root'/>
    <controller type='ide' index='0'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x01' function='0x1'/>
    </controller>
    <controller type='virtio-serial' index='0'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x06' function='0x0'/>
    </controller>%s
%s
%s
    <serial type='pty'>
      <target type='isa-serial' port='0'>
        <model name='isa-serial'/>
      </target>
    </serial>
    <console type='pty'>
      <target type='serial' port='0'/>
    </console>
    <channel type='unix'>
      <target type='virtio' name='org.qemu.guest_agent.0'/>
      <address type='virtio-serial' controller='0' bus='0' port='1'/>
    </channel>
    <input type='tablet' bus='usb'>
      <address type='usb' bus='0' port='1'/>
    </input>
    <input type='mouse' bus='ps2'/>
    <input type='keyboard' bus='ps2'/>
    <graphics type='vnc' port='-1' autoport='yes' listen='127.0.0.1'>
      <listen type='address' address='127.0.0.1'/>
    </graphics>
    <sound model='ich6'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x04' function='0x0'/>
    </sound>
    <video>
      <model type='cirrus' vram='16384' heads='1' primary='yes'/>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x02' function='0x0'/>
    </video>
    <memballoon model='virtio'>
      <address type='pci' domain='0x0000' bus='0x00' slot='0x08' function='0x0'/>
    </memballoon>
  </devices>
</domain>`,
		name,
		uuid,
		memoryMB,
		memoryMB,
		cpuCount,
		cpuTuneSection,
		osXML,
		featuresXML,
		cpuXML,
		devicesXML,
		pcieControllersXML,
		networkInterfacesXML,
		pciPassthroughXML)
}

// generateUUID creates a simple UUID for the domain
func (p *Provider) generateUUID() string {
	// Simple UUID generation for demo - in production, use proper UUID library
	return fmt.Sprintf("550e8400-e29b-41d4-a716-%012d", time.Now().UnixNano()%1000000000000)
}

// createDomainDefinition writes the domain XML to a temporary file on the remote server
func (p *Provider) createDomainDefinition(ctx context.Context, domainName, domainXML string) error {
	// Create temporary file path on remote server
	remotePath := fmt.Sprintf("/tmp/%s-domain.xml", domainName)

	// Write domain XML to remote file using heredoc (similar to cloud-init approach)
	heredocMarker := "EOF_DOMAIN_" + fmt.Sprintf("%d", time.Now().UnixNano())
	command := fmt.Sprintf("cat > '%s' << '%s'\n%s\n%s", remotePath, heredocMarker, domainXML, heredocMarker)

	result, err := p.virshProvider.runVirshCommand(ctx, "!", "bash", "-c", command)
	if err != nil {
		return fmt.Errorf("failed to create domain definition file: %w, output: %s", err, result.Stderr)
	}

	log.Printf("INFO Created domain definition file: %s", remotePath)
	return nil
}

// defineDomain defines the domain in libvirt using the XML file
func (p *Provider) defineDomain(ctx context.Context, domainName string) error {
	// Define domain from XML file
	remotePath := fmt.Sprintf("/tmp/%s-domain.xml", domainName)

	result, err := p.virshProvider.runVirshCommand(ctx, "define", remotePath)
	if err != nil {
		return fmt.Errorf("failed to define domain: %w, output: %s", err, result.Stderr)
	}

	// Clean up temporary XML file
	_, cleanupErr := p.virshProvider.runVirshCommand(ctx, "!", "rm", "-f", remotePath)
	if cleanupErr != nil {
		log.Printf("WARN Failed to cleanup domain XML file: %v", cleanupErr)
	}

	log.Printf("INFO Successfully defined domain: %s", domainName)
	return nil
}

// SnapshotCreate creates a VM snapshot using virsh
func (p *Provider) SnapshotCreate(ctx context.Context, req contracts.SnapshotCreateRequest) (contracts.SnapshotCreateResponse, error) {
	log.Printf("INFO Creating snapshot for VM: %s", req.VmId)

	if p.virshProvider == nil {
		return contracts.SnapshotCreateResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Generate snapshot name if not provided
	snapshotName := req.NameHint
	if snapshotName == "" {
		snapshotName = fmt.Sprintf("snapshot-%d", time.Now().Unix())
	}

	// Sanitize snapshot name for virsh
	snapshotName = sanitizeSnapshotName(snapshotName)

	// Prepare snapshot description
	description := req.Description
	if description == "" {
		description = fmt.Sprintf("Snapshot created by VirtRigaud at %s", time.Now().Format(time.RFC3339))
	}

	// Check if domain exists and get its state
	domainState, err := p.virshProvider.getDomainState(ctx, req.VmId)
	if err != nil {
		return contracts.SnapshotCreateResponse{}, contracts.NewRetryableError("failed to get domain state", err)
	}

	log.Printf("INFO Domain %s is in state: %s", req.VmId, domainState)

	// Build virsh snapshot-create-as command
	args := []string{
		"snapshot-create-as",
		req.VmId,
		snapshotName,
		"--description", description,
		"--atomic", // Ensure atomic operation
	}

	// Determine snapshot type based on domain state and request
	if req.IncludeMemory && domainState == "running" {
		// Memory snapshot (full system checkpoint including RAM)
		log.Printf("INFO Creating memory snapshot (includes RAM state)")
		// No --disk-only flag = full snapshot with memory
	} else {
		// Disk-only snapshot (faster, no memory state)
		log.Printf("INFO Creating disk-only snapshot")
		args = append(args, "--disk-only")
	}

	// Execute snapshot creation
	result, err := p.virshProvider.runVirshCommand(ctx, args...)
	if err != nil {
		return contracts.SnapshotCreateResponse{}, fmt.Errorf("failed to create snapshot: %w", err)
	}

	log.Printf("INFO Snapshot created successfully: %s\nOutput: %s", snapshotName, result.Stdout)

	// Return snapshot ID (synchronous operation for libvirt)
	return contracts.SnapshotCreateResponse{
		SnapshotId: snapshotName,
		// No task reference - libvirt snapshots are synchronous
	}, nil
}

// SnapshotDelete deletes a VM snapshot using virsh
func (p *Provider) SnapshotDelete(ctx context.Context, vmId string, snapshotId string) (taskRef string, err error) {
	log.Printf("INFO Deleting snapshot %s from VM: %s", snapshotId, vmId)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Check if snapshot exists
	exists, err := p.virshProvider.snapshotExists(ctx, vmId, snapshotId)
	if err != nil {
		return "", fmt.Errorf("failed to check snapshot existence: %w", err)
	}

	if !exists {
		log.Printf("WARN Snapshot %s does not exist, considering deletion successful", snapshotId)
		return "", nil
	}

	// Delete the snapshot
	args := []string{
		"snapshot-delete",
		vmId,
		snapshotId,
	}

	result, err := p.virshProvider.runVirshCommand(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("failed to delete snapshot: %w", err)
	}

	log.Printf("INFO Snapshot deleted successfully: %s\nOutput: %s", snapshotId, result.Stdout)

	// Return empty task reference (synchronous operation)
	return "", nil
}

// SnapshotRevert reverts a VM to a snapshot using virsh
func (p *Provider) SnapshotRevert(ctx context.Context, vmId string, snapshotId string) (taskRef string, err error) {
	log.Printf("INFO Reverting VM %s to snapshot: %s", vmId, snapshotId)

	if p.virshProvider == nil {
		return "", contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Check if snapshot exists
	exists, err := p.virshProvider.snapshotExists(ctx, vmId, snapshotId)
	if err != nil {
		return "", fmt.Errorf("failed to check snapshot existence: %w", err)
	}

	if !exists {
		return "", fmt.Errorf("snapshot %s does not exist", snapshotId)
	}

	// Get current domain state
	domainState, err := p.virshProvider.getDomainState(ctx, vmId)
	if err != nil {
		return "", fmt.Errorf("failed to get domain state: %w", err)
	}

	log.Printf("INFO Domain %s current state: %s", vmId, domainState)

	// Revert to snapshot
	args := []string{
		"snapshot-revert",
		vmId,
		snapshotId,
		"--force", // Force revert even if domain is running
	}

	// If domain was running, keep it running after revert
	if domainState == "running" {
		args = append(args, "--running")
	}

	result, err := p.virshProvider.runVirshCommand(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("failed to revert to snapshot: %w", err)
	}

	log.Printf("INFO Successfully reverted to snapshot: %s\nOutput: %s", snapshotId, result.Stdout)

	// Return empty task reference (synchronous operation)
	return "", nil
}

// TaskStatus returns the status of a task (libvirt operations are mostly synchronous)
func (p *Provider) TaskStatus(ctx context.Context, taskRef string) (contracts.TaskStatus, error) {
	// LibVirt operations are synchronous, so if we have a taskRef, it's completed
	return contracts.TaskStatus{
		IsCompleted: true,
		Error:       "",
		Message:     "Task completed",
	}, nil
}

// parseStorageSize converts storage size strings (e.g., "20 GiB", "1024 MiB") to bytes
func parseStorageSize(sizeStr string) (int64, error) {
	sizeStr = strings.TrimSpace(sizeStr)
	parts := strings.Fields(sizeStr)

	if len(parts) == 0 {
		return 0, fmt.Errorf("empty size string")
	}

	var value float64
	var unit string

	if len(parts) == 1 {
		// Assume bytes if no unit specified
		val, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid size value: %w", err)
		}
		return val, nil
	}

	// Parse value and unit
	val, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size value: %w", err)
	}
	value = val
	unit = strings.ToUpper(parts[1])

	// Convert to bytes
	switch unit {
	case "B", "BYTES":
		return int64(value), nil
	case "KB", "KIB":
		return int64(value * 1024), nil
	case "MB", "MIB":
		return int64(value * 1024 * 1024), nil
	case "GB", "GIB":
		return int64(value * 1024 * 1024 * 1024), nil
	case "TB", "TIB":
		return int64(value * 1024 * 1024 * 1024 * 1024), nil
	default:
		return 0, fmt.Errorf("unknown unit: %s", unit)
	}
}

// GetDiskInfo retrieves detailed information about a VM's disk
func (p *Provider) GetDiskInfo(ctx context.Context, req contracts.GetDiskInfoRequest) (contracts.GetDiskInfoResponse, error) {
	log.Printf("INFO Getting disk info for VM: %s", req.VmId)

	if p.virshProvider == nil {
		return contracts.GetDiskInfoResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	storageProvider := NewStorageProvider(p.virshProvider)

	// Get primary disk volume name (convention: vmname-disk)
	diskVolumeName := fmt.Sprintf("%s-disk", req.VmId)
	if req.DiskId != "" {
		diskVolumeName = req.DiskId
	}

	// Get volume information
	volume, err := storageProvider.GetVolumeInfo(ctx, "default", diskVolumeName)
	if err != nil {
		return contracts.GetDiskInfoResponse{}, fmt.Errorf("failed to get volume info: %w", err)
	}

	// Parse volume size
	virtualSize, err := parseStorageSize(volume.Capacity)
	if err != nil {
		log.Printf("WARN Failed to parse capacity: %v, using 0", err)
		virtualSize = 0
	}

	actualSize, err := parseStorageSize(volume.Allocation)
	if err != nil {
		log.Printf("WARN Failed to parse allocation: %v, using 0", err)
		actualSize = 0
	}

	// Get snapshots for this domain
	snapshots, err := p.virshProvider.listSnapshots(ctx, req.VmId)
	if err != nil {
		log.Printf("WARN Failed to list snapshots: %v", err)
		snapshots = []string{}
	}

	// Determine if this is a boot disk (primary disk is always bootable)
	isBootable := (req.DiskId == "" || req.DiskId == diskVolumeName)

	response := contracts.GetDiskInfoResponse{
		DiskId:           diskVolumeName,
		Format:           volume.Format,
		VirtualSizeBytes: virtualSize,
		ActualSizeBytes:  actualSize,
		Path:             volume.Path,
		IsBootable:       isBootable,
		Snapshots:        snapshots,
		BackingFile:      "", // TODO: Parse backing file from volume XML
		Metadata: map[string]string{
			"pool": volume.Pool,
			"type": volume.Type,
		},
	}

	log.Printf("INFO Disk info retrieved: %s (format=%s, virtual=%d bytes, actual=%d bytes)",
		response.DiskId, response.Format, response.VirtualSizeBytes, response.ActualSizeBytes)

	return response, nil
}

// ExportDisk exports a VM disk for migration
func (p *Provider) ExportDisk(ctx context.Context, req contracts.ExportDiskRequest) (contracts.ExportDiskResponse, error) {
	log.Printf("INFO Exporting disk for VM: %s to %s", req.VmId, req.DestinationURL)

	if p.virshProvider == nil {
		return contracts.ExportDiskResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// Get disk information first
	diskInfo, err := p.GetDiskInfo(ctx, contracts.GetDiskInfoRequest{
		VmId:       req.VmId,
		DiskId:     req.DiskId,
		SnapshotId: req.SnapshotId,
	})
	if err != nil {
		return contracts.ExportDiskResponse{}, fmt.Errorf("failed to get disk info: %w", err)
	}

	// Validate format compatibility
	targetFormat := req.Format
	if targetFormat == "" {
		targetFormat = diskInfo.Format // Use source format
	}
	if targetFormat != "qcow2" && targetFormat != "raw" {
		return contracts.ExportDiskResponse{}, fmt.Errorf("unsupported export format: %s (libvirt supports qcow2, raw)", targetFormat)
	}

	exportId := fmt.Sprintf("export-%s-%d", req.VmId, time.Now().Unix())
	diskPath := diskInfo.Path

	// If snapshot is specified, use snapshot path
	if req.SnapshotId != "" {
		// For snapshot export, we need to find the snapshot backing file
		// For now, we'll use the same path (snapshot-aware export would be more complex)
		log.Printf("INFO Exporting from snapshot: %s", req.SnapshotId)
	}

	// Check if format conversion is needed
	needsConversion := (targetFormat != diskInfo.Format)

	var uploadPath string
	var cleanup func()

	if needsConversion {
		// Convert disk format using qemu-img
		log.Printf("INFO Converting disk from %s to %s", diskInfo.Format, targetFormat)
		tempPath := fmt.Sprintf("/tmp/%s.%s", exportId, targetFormat)

		// Use diskutil package for conversion
		qemuImg := diskutil.NewQemuImg()
		err := qemuImg.Convert(ctx, diskutil.ConvertOptions{
			SourcePath:        diskPath,
			DestinationPath:   tempPath,
			SourceFormat:      diskutil.SupportedFormat(diskInfo.Format),
			DestinationFormat: diskutil.SupportedFormat(targetFormat),
			Compression:       false, // No compression for migration (faster)
		})
		if err != nil {
			return contracts.ExportDiskResponse{}, fmt.Errorf("failed to convert disk format: %w", err)
		}

		uploadPath = tempPath
		cleanup = func() {
			_ = os.Remove(tempPath)
		}
		defer cleanup()
	} else {
		uploadPath = diskPath
	}

	// Upload to destination using PVC storage layer
	log.Printf("INFO Uploading disk to: %s", req.DestinationURL)

	// Configure storage client
	// URL format: pvc://<pvc-name>/<file-path>
	// Provider pods have PVCs mounted at /mnt/migration-storage/<pvc-name>
	// Extract PVC name from URL to construct the correct mount path
	pvcName, err := extractPVCNameFromURL(req.DestinationURL)
	if err != nil {
		return contracts.ExportDiskResponse{}, fmt.Errorf("failed to extract PVC name from URL: %w", err)
	}

	// Mount path matches where the controller mounts PVCs: /mnt/migration-storage/<pvc-name>
	mountPath := fmt.Sprintf("/mnt/migration-storage/%s", pvcName)

	storageConfig := storage.StorageConfig{
		Type:      "pvc",
		MountPath: mountPath,
	}

	// Create PVC storage client
	storageClient, err := storage.NewStorage(storageConfig)
	if err != nil {
		return contracts.ExportDiskResponse{}, fmt.Errorf("failed to create storage client: %w", err)
	}
	defer storageClient.Close()

	// Upload the disk
	uploadReq := storage.UploadRequest{
		SourcePath:     uploadPath,
		DestinationURL: req.DestinationURL,
		ContentLength:  diskInfo.ActualSizeBytes,
		ProgressCallback: func(transferred, total int64) {
			if total > 0 {
				progress := float64(transferred) / float64(total) * 100
				log.Printf("INFO Upload progress: %.2f%% (%d/%d bytes)", progress, transferred, total)
			}
		},
	}

	uploadResp, err := storageClient.Upload(ctx, uploadReq)
	if err != nil {
		return contracts.ExportDiskResponse{}, fmt.Errorf("failed to upload disk: %w", err)
	}

	checksum := uploadResp.Checksum
	log.Printf("INFO Disk export completed: %s (checksum=%s, uploaded=%d bytes)", exportId, checksum, uploadResp.BytesTransferred)

	response := contracts.ExportDiskResponse{
		ExportId:           exportId,
		TaskRef:            "", // Synchronous operation
		EstimatedSizeBytes: diskInfo.ActualSizeBytes,
		Checksum:           checksum,
	}

	return response, nil
}

// ImportDisk imports a disk from an external source
func (p *Provider) ImportDisk(ctx context.Context, req contracts.ImportDiskRequest) (contracts.ImportDiskResponse, error) {
	log.Printf("INFO Importing disk from %s to storage: %s", req.SourceURL, req.StorageHint)

	if p.virshProvider == nil {
		return contracts.ImportDiskResponse{}, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	storageProvider := NewStorageProvider(p.virshProvider)

	// Determine storage pool
	storagePool := "default"
	if req.StorageHint != "" {
		storagePool = req.StorageHint
	}

	// Ensure storage pool exists and is active
	if err := storageProvider.ensurePoolActive(ctx, storagePool); err != nil {
		return contracts.ImportDiskResponse{}, fmt.Errorf("failed to ensure storage pool: %w", err)
	}

	// Determine target format
	targetFormat := req.Format
	if targetFormat == "" {
		targetFormat = "qcow2" // Default to qcow2
	}
	if targetFormat != "qcow2" && targetFormat != "raw" {
		return contracts.ImportDiskResponse{}, fmt.Errorf("unsupported import format: %s (libvirt supports qcow2, raw)", targetFormat)
	}

	// Generate disk ID
	diskId := req.TargetName
	if diskId == "" {
		diskId = fmt.Sprintf("imported-disk-%d", time.Now().Unix())
	}

	// Download to temporary location
	tempPath := fmt.Sprintf("/tmp/%s-download.img", diskId)

	log.Printf("INFO Downloading disk from %s to %s", req.SourceURL, tempPath)

	// Configure storage client
	// URL format: pvc://<pvc-name>/<file-path>
	// Provider pods have PVCs mounted at /mnt/migration-storage/<pvc-name>
	// Extract PVC name from URL to construct the correct mount path
	pvcName, err := extractPVCNameFromURL(req.SourceURL)
	if err != nil {
		return contracts.ImportDiskResponse{}, fmt.Errorf("failed to extract PVC name from URL: %w", err)
	}

	// Mount path matches where the controller mounts PVCs: /mnt/migration-storage/<pvc-name>
	mountPath := fmt.Sprintf("/mnt/migration-storage/%s", pvcName)

	storageConfig := storage.StorageConfig{
		Type:      "pvc",
		MountPath: mountPath,
	}

	// Create PVC storage client
	storageClient, err := storage.NewStorage(storageConfig)
	if err != nil {
		return contracts.ImportDiskResponse{}, fmt.Errorf("failed to create storage client: %w", err)
	}
	defer storageClient.Close()

	// Download the disk
	downloadReq := storage.DownloadRequest{
		SourceURL:        req.SourceURL,
		DestinationPath:  tempPath,
		VerifyChecksum:   req.VerifyChecksum,
		ExpectedChecksum: req.ExpectedChecksum,
		ProgressCallback: func(transferred, total int64) {
			if total > 0 {
				progress := float64(transferred) / float64(total) * 100
				log.Printf("INFO Download progress: %.2f%% (%d/%d bytes)", progress, transferred, total)
			}
		},
	}

	downloadResp, err := storageClient.Download(ctx, downloadReq)
	if err != nil {
		return contracts.ImportDiskResponse{}, fmt.Errorf("failed to download disk: %w", err)
	}

	checksum := downloadResp.Checksum
	fileSizeBytes := downloadResp.ContentLength

	log.Printf("INFO Download completed: %d bytes, checksum=%s", fileSizeBytes, checksum)

	// Cleanup temp file on exit
	defer func() {
		_, _ = p.virshProvider.runVirshCommand(ctx, "!", "rm", "-f", tempPath)
	}()

	// Create volume in storage pool from the downloaded file
	log.Printf("INFO Creating volume %s in pool %s from downloaded file", diskId, storagePool)

	// First, copy the file to the storage pool directory
	poolPath := "/var/lib/libvirt/images" // Default path, should be queried from pool
	diskPath := fmt.Sprintf("%s/%s.%s", poolPath, diskId, targetFormat)

	// Copy with conversion using diskutil
	log.Printf("INFO Converting disk to target format: %s", targetFormat)
	qemuImg := diskutil.NewQemuImg()
	err = qemuImg.Convert(ctx, diskutil.ConvertOptions{
		SourcePath:        tempPath,
		DestinationPath:   diskPath,
		DestinationFormat: diskutil.SupportedFormat(targetFormat),
		Compression:       false, // No compression for migration (faster)
	})
	if err != nil {
		return contracts.ImportDiskResponse{}, fmt.Errorf("failed to convert/copy disk: %w", err)
	}

	// The disk is now in place at diskPath
	// For libvirt, the file being in the correct location is sufficient
	// The volume will be referenced when creating a VM with this disk
	finalPath := diskPath

	log.Printf("INFO Disk import completed: %s (path=%s)", diskId, finalPath)

	response := contracts.ImportDiskResponse{
		DiskId:          diskId,
		Path:            finalPath,
		TaskRef:         "", // Synchronous operation
		ActualSizeBytes: fileSizeBytes,
		Checksum:        checksum,
	}

	return response, nil
}

// ListVMs returns all VMs managed by this provider
func (p *Provider) ListVMs(ctx context.Context) ([]contracts.VMInfo, error) {
	log.Printf("INFO Listing all virtual machines")

	if p.virshProvider == nil {
		return nil, contracts.NewRetryableError("virsh provider not initialized", nil)
	}

	// List all domains
	domains, err := p.virshProvider.listDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list domains: %w", err)
	}

	log.Printf("INFO Found %d domains", len(domains))

	var vmInfos []contracts.VMInfo
	guestAgent := NewGuestAgentProvider(p.virshProvider)

	for _, domain := range domains {
		// Get domain information
		domainInfo, err := p.virshProvider.getDomainInfo(ctx, domain.Name)
		if err != nil {
			log.Printf("WARN Failed to get domain info for %s: %v", domain.Name, err)
			continue
		}

		// Extract power state
		powerState := p.mapLibvirtPowerState(domainInfo["State"])

		// Extract IP addresses
		var ips []string
		if guestIPs := domainInfo["guest_ip_addresses"]; guestIPs != "" {
			ips = strings.Split(guestIPs, ",")
			// Filter out empty strings
			var validIPs []string
			for _, ip := range ips {
				ip = strings.TrimSpace(ip)
				if ip != "" {
					validIPs = append(validIPs, ip)
				}
			}
			ips = validIPs
		}

		// Extract CPU count
		cpu, err := p.extractCPUCount(domainInfo)
		if err != nil {
			log.Printf("WARN Failed to extract CPU count for %s: %v", domain.Name, err)
			cpu = 1 // Default to 1 CPU
		}

		// Extract memory (convert from KiB to MiB)
		memoryKB, err := p.extractMemoryKB(domainInfo)
		if err != nil {
			log.Printf("WARN Failed to extract memory for %s: %v", domain.Name, err)
			memoryKB = 1024 // Default to 1 GiB
		}
		memoryMiB := memoryKB / 1024

		// Extract disk information
		var disks []contracts.DiskInfo
		diskPaths, err := p.getDomainDiskPaths(ctx, domain.Name)
		if err == nil {
			for i, diskPath := range diskPaths {
				// Get disk size
				sizeGiB := int32(0)
				if stat, err := os.Stat(diskPath); err == nil {
					sizeGiB = int32(stat.Size() / (1024 * 1024 * 1024))
					if sizeGiB == 0 && stat.Size() > 0 {
						sizeGiB = 1
					}
				}

				// Detect disk format from path
				format := "qcow2"
				if strings.HasSuffix(diskPath, ".raw") {
					format = "raw"
				} else if strings.HasSuffix(diskPath, ".vmdk") {
					format = "vmdk"
				}

				diskInfo := contracts.DiskInfo{
					ID:      fmt.Sprintf("%s-disk-%d", domain.Name, i),
					Path:    diskPath,
					SizeGiB: sizeGiB,
					Format:  format,
				}
				disks = append(disks, diskInfo)
			}
		}

		// Extract network information
		var networks []contracts.NetworkInfo
		// Try to get network info from guest agent if VM is running
		powerStateStr := string(powerState)
		if powerStateStr == "On" {
			if guestInfo, err := guestAgent.GetGuestInfo(ctx, domain.Name); err == nil {
				for _, iface := range guestInfo.NetworkInterfaces {
					networkInfo := contracts.NetworkInfo{
						Name:      iface.Name,
						MAC:       iface.HardwareAddr,
						IPAddress: "",
					}
					if len(iface.IPAddresses) > 0 {
						networkInfo.IPAddress = iface.IPAddresses[0]
					}
					networks = append(networks, networkInfo)
				}
			}
		}

		// Build provider raw metadata
		providerRaw := make(map[string]string)
		providerRaw["domain_name"] = domain.Name
		providerRaw["domain_id"] = domain.ID
		providerRaw["state"] = domain.State
		providerRaw["power_state"] = powerStateStr
		if domainInfo["UUID"] != "" {
			providerRaw["uuid"] = domainInfo["UUID"]
		}
		if domainInfo["Guest OS"] != "" {
			providerRaw["guest_os"] = domainInfo["Guest OS"]
		}

		vmInfo := contracts.VMInfo{
			ID:          domain.Name, // Use domain name as ID
			Name:        domain.Name,
			PowerState:  powerStateStr,
			IPs:         ips,
			CPU:         cpu,
			MemoryMiB:   memoryMiB,
			Disks:       disks,
			Networks:    networks,
			ProviderRaw: providerRaw,
		}

		vmInfos = append(vmInfos, vmInfo)
	}

	return vmInfos, nil
}

