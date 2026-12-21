package storage

import "testing"

func TestValidateVolumeTarget(t *testing.T) {
	size := uint64(20_000_000_000)
	base := Drive{Device: "/dev/vdb", MajorMinor: "254:16", DiskSequence: "2", SizeBytes: &size, Role: Data}
	request := CreateVolumeRequest{Disk: base.Identity(), Name: "Data 볼륨", Confirmation: base.Device}
	for _, test := range []struct {
		name   string
		change func(*Inventory, *CreateVolumeRequest)
		want   string
	}{
		{"valid", func(*Inventory, *CreateVolumeRequest) {}, ""},
		{"system", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].Role = System }, "protected_disk"},
		{"unknown", func(i *Inventory, r *CreateVolumeRequest) { i.SystemIdentified = false }, "system_disks_unknown"},
		{"read only", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].ReadOnly = true }, "disk_read_only"},
		{"different disk", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].DiskSequence = "3" }, "disk_changed"},
		{"changed size", func(i *Inventory, r *CreateVolumeRequest) { r.Disk.SizeBytes++ }, "disk_changed"},
		{"in use", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].InUse = true }, "disk_in_use"},
		{"mounted", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].MountPoints = []string{"/mnt/data"} }, "disk_in_use"},
		{"partition", func(i *Inventory, r *CreateVolumeRequest) {
			i.Drives[0].Partitions = []Partition{{Device: "/dev/vdb1"}}
		}, "disk_not_empty"},
		{"filesystem", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].Filesystem = "ext4" }, "disk_not_empty"},
		{"partition table", func(i *Inventory, r *CreateVolumeRequest) { i.Drives[0].PartitionTable = "gpt" }, "disk_not_empty"},
		{"confirmation", func(i *Inventory, r *CreateVolumeRequest) { r.Confirmation = "/dev/vda" }, "confirmation_required"},
		{"invalid device", func(i *Inventory, r *CreateVolumeRequest) { r.Disk.Device = "/dev/../etc/passwd" }, "invalid_request"},
		{"invalid label", func(i *Inventory, r *CreateVolumeRequest) { r.Name = "--force" }, "invalid_request"},
	} {
		t.Run(test.name, func(t *testing.T) {
			inventory := Inventory{SystemIdentified: true, Drives: []Drive{base}}
			req := request
			test.change(&inventory, &req)
			_, err := ValidateTarget(inventory, req)
			if test.want == "" && err == nil {
				return
			}
			if err == nil || ErrorCode(err) != test.want {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}
