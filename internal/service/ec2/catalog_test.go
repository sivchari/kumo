package ec2

import "testing"

// TestInstanceTypeCatalog checks the facts every described type must agree on.
func TestInstanceTypeCatalog(t *testing.T) {
	t.Parallel()

	for i, it := range instanceTypeCatalog {
		// Ordered without duplicates, as the pages of DescribeInstanceTypes are.
		if i > 0 && instanceTypeCatalog[i-1].InstanceType >= it.InstanceType {
			t.Errorf("%s is out of order after %s", it.InstanceType, instanceTypeCatalog[i-1].InstanceType)
		}

		if it.DefaultCores*it.DefaultThreads != it.DefaultVCPUs {
			t.Errorf("%s: %d cores of %d threads are not %d vCPUs", it.InstanceType, it.DefaultCores, it.DefaultThreads, it.DefaultVCPUs)
		}

		if (it.Hypervisor == hypervisorNitro) != (it.Ebs != nil) {
			t.Errorf("%s: hypervisor %s with EBS info %v", it.InstanceType, it.Hypervisor, it.Ebs)
		}

		if len(it.ValidCores) > 0 && it.ValidCores[len(it.ValidCores)-1] != it.DefaultCores {
			t.Errorf("%s: valid cores %v do not end at the default %d", it.InstanceType, it.ValidCores, it.DefaultCores)
		}

		if it.IPv4PerInterface <= 0 || it.MaxNetworkIfaces <= 0 || it.MemoryMiB <= 0 {
			t.Errorf("%s: incomplete limits %+v", it.InstanceType, it)
		}
	}
}

// TestImageCatalog checks what a launch and DescribeImages rely on.
func TestImageCatalog(t *testing.T) {
	t.Parallel()

	names := make(map[string]bool)

	for i, img := range imageCatalog {
		if !isAMIID(img.ID) || (i > 0 && imageCatalog[i-1].ID >= img.ID) {
			t.Errorf("%s is not an AMI ID in order", img.ID)
		}

		if names[img.Name] {
			t.Errorf("two images are named %s", img.Name)
		}

		names[img.Name] = true

		if img.Architecture != archX86 && img.Architecture != archARM {
			t.Errorf("%s: unexpected architecture %q", img.ID, img.Architecture)
		}
	}
}
