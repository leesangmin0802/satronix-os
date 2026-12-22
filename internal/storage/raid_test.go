package storage

import (
	"testing"
	"testing/fstest"
)

func TestRaidValidation(t *testing.T) {
	disks := []DiskIdentity{
		{Device: "/dev/vdd", MajorMinor: "254:48", DiskSequence: "4", SizeBytes: 2 << 30},
		{Device: "/dev/vde", MajorMinor: "254:64", DiskSequence: "5", SizeBytes: 2 << 30},
		{Device: "/dev/vdf", MajorMinor: "254:80", DiskSequence: "6", SizeBytes: 2 << 30},
		{Device: "/dev/vdg", MajorMinor: "254:96", DiskSequence: "7", SizeBytes: 2 << 30},
	}
	for _, tc := range []struct {
		level string
		count int
		code  string
	}{
		{"raid1", 2, ""}, {"raid1", 3, "raid_disk_count"}, {"raid5", 2, "raid_disk_count"},
		{"raid5", 3, ""}, {"raid6", 3, "raid_disk_count"}, {"raid6", 4, ""}, {"raid0", 2, "invalid_request"},
	} {
		req := RaidRequest{Name: "Data RAID", Level: tc.level, Disks: disks[:tc.count], Confirmation: "Data RAID"}
		err := req.Validate()
		if tc.code == "" && err == nil {
			continue
		}
		if err == nil || ErrorCode(err) != tc.code {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	req := RaidRequest{Name: "Data", Level: "raid1", Disks: []DiskIdentity{disks[0], disks[0]}, Confirmation: "Data"}
	if err := req.Validate(); ErrorCode(err) != "raid_duplicate_disk" {
		t.Fatal(err)
	}
	req.Disks[1] = disks[1]
	req.Confirmation = "wrong"
	if err := req.Validate(); ErrorCode(err) != "confirmation_required" {
		t.Fatal(err)
	}
	if result := RaidUUID("fa78b663-e28d-4d32-8384-7811155da60d"); result != "fa78b663:e28d4d32:83847811:155da60d" {
		t.Fatal(result)
	}
}

func TestRaidProgressAndMembers(t *testing.T) {
	root := fstest.MapFS{
		"sys/class/block/md127/md/array_state":    {Data: []byte("active\n")},
		"sys/class/block/md127/md/sync_action":    {Data: []byte("recover\n")},
		"sys/class/block/md127/md/degraded":       {Data: []byte("1\n")},
		"sys/class/block/md127/md/raid_disks":     {Data: []byte("3\n")},
		"sys/class/block/md127/md/sync_completed": {Data: []byte("50 / 100\n")},
		"sys/class/block/md127/md/component_size": {Data: []byte("100\n")},
		"sys/class/block/md127/md/dev-vdd/state":  {Data: []byte("in_sync\n")},
		"sys/class/block/md127/md/dev-vdd/slot":   {Data: []byte("0\n")},
		"sys/class/block/md127/md/dev-vde/state":  {Data: []byte("spare\n")},
		"sys/class/block/md127/md/dev-vde/slot":   {Data: []byte("none\n")},
	}
	var array Array
	readRaidDetails(root, &array, "md127")
	if array.Progress == nil || *array.Progress != 50 || *array.Degraded != 1 || *array.ExpectedMembers != 3 || *array.ComponentBytes != 102400 || len(array.MemberStates) != 2 || *array.MemberStates[0].Slot != 0 || array.MemberStates[1].Slot != nil {
		t.Fatalf("unexpected array details: %+v", array)
	}
}
