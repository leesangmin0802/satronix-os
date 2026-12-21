package storage

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func fixture(t *testing.T, contents, mounts string, extra fstest.MapFS) Inventory {
	t.Helper()
	root := fstest.MapFS{"proc/self/mountinfo": {Data: []byte(mounts)}}
	for name, file := range extra {
		root[name] = file
	}
	inventory, err := read(context.Background(), root, func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command != "/usr/bin/lsblk" || !reflect.DeepEqual(args, lsblkArgs) {
			t.Fatalf("unexpected command: %s %v", command, args)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("inventory command needs a timeout")
		}
		return []byte(contents), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return inventory
}

func findDrive(t *testing.T, inventory Inventory, name string) Drive {
	t.Helper()
	for _, drive := range inventory.Drives {
		if drive.Device == "/dev/"+name {
			return drive
		}
	}
	t.Fatalf("missing drive %s", name)
	return Drive{}
}

func TestSystemDataAndMountedVolumes(t *testing.T) {
	inventory := fixture(t, `{"blockdevices":[
	{"kname":"vda","type":"disk","maj:min":"254:0","size":34359738368,"serial":"system-fixture","tran":"virtio","pttype":"gpt","children":[
	  {"kname":"vda1","type":"part","maj:min":"254:1","size":34225503744,"fstype":"ext4","mountpoints":["/"],"fssize":33603391488,"fsused":1229963264,"fsavail":30956847104},
	  {"kname":"vda15","type":"part","maj:min":"254:15","size":133169152,"fstype":"vfat","mountpoints":["/boot/efi"],"parttype":"c12a7328-f81f-11d2-ba4b-00a0c93ec93b","fssize":132872192,"fsused":9785344}]},
	{"kname":"vdb","type":"disk","maj:min":"254:16","size":21474836480,"tran":"virtio"},
	{"kname":"vdc","type":"disk","maj:min":"254:32","size":80000000000,"children":[{"kname":"vdc1","type":"part","maj:min":"254:33","fstype":"ext4","mountpoints":["/mnt/archive"],"fssize":79000000000,"fsused":5000000000}]},
	{"kname":"loop0","type":"loop","maj:min":"7:0","size":1000000}
	]}`, `1 0 254:1 / / rw - ext4 /dev/vda1 rw
2 1 254:15 / /boot/efi rw - vfat /dev/vda15 rw
3 1 254:33 / /mnt/archive rw - ext4 /dev/vdc1 rw`, nil)
	if !inventory.SystemIdentified || len(inventory.Drives) != 3 {
		t.Fatalf("unexpected inventory: %+v", inventory)
	}
	system := findDrive(t, inventory, "vda")
	if system.Role != System || len(system.Partitions) != 2 || !system.InUse || system.SizeBytes == nil || *system.SizeBytes != 34359738368 {
		t.Fatalf("system drive: %+v", system)
	}
	data := findDrive(t, inventory, "vdb")
	if data.Role != Data || data.InUse || len(data.Partitions) != 0 || data.SizeBytes == nil || *data.SizeBytes != 21474836480 {
		t.Fatalf("data drive: %+v", data)
	}
	mounted := findDrive(t, inventory, "vdc")
	if mounted.Role != Data || !mounted.InUse {
		t.Fatalf("mounted data drive: %+v", mounted)
	}
	if len(inventory.Volumes) != 3 || inventory.Volumes[0].Role != System || inventory.Volumes[2].Role != Data || *inventory.Volumes[2].UsedBytes != 5000000000 {
		t.Fatalf("volumes: %+v", inventory.Volumes)
	}
}

func TestSystemRAIDAndLVMProtectAllParents(t *testing.T) {
	inventory := fixture(t, `{"blockdevices":[
	{"kname":"sda","type":"disk","maj:min":"8:0","children":[{"kname":"sda1","type":"part","maj:min":"8:1","children":[{"kname":"md0","type":"raid1","maj:min":"9:0","children":[{"name":"vg-root","kname":"dm-0","type":"lvm","maj:min":"253:0","fstype":"ext4","mountpoints":["/"]}]}]}]},
	{"kname":"sdb","type":"disk","maj:min":"8:16","children":[{"kname":"sdb1","type":"part","maj:min":"8:17","children":[{"kname":"md0","type":"raid1","maj:min":"9:0","children":[{"name":"vg-root","kname":"dm-0","type":"lvm","maj:min":"253:0","fstype":"ext4","mountpoints":["/"]}]}]}]},
	{"kname":"sdc","type":"disk","maj:min":"8:32"}
	]}`, `1 0 253:0 / / rw - ext4 /dev/mapper/vg-root rw`, nil)
	if !inventory.SystemIdentified || findDrive(t, inventory, "sda").Role != System || findDrive(t, inventory, "sdb").Role != System || findDrive(t, inventory, "sdc").Role != Data {
		t.Fatalf("stacked disk identification: %+v", inventory.Drives)
	}
	if len(inventory.Volumes) != 1 || len(inventory.Arrays) != 1 || !reflect.DeepEqual(inventory.Arrays[0].Members, []string{"/dev/sda1", "/dev/sdb1"}) {
		t.Fatalf("duplicated RAID graph: %+v", inventory)
	}
}

func TestSeparateBootAndAmbiguousBootPartition(t *testing.T) {
	inventory := fixture(t, `{"blockdevices":[
	{"kname":"vda","type":"disk","maj:min":"254:0","children":[{"kname":"vda1","type":"part","maj:min":"254:1","fstype":"ext4","mountpoints":["/"]}]},
	{"kname":"vdb","type":"disk","maj:min":"254:16","children":[{"kname":"vdb1","type":"part","maj:min":"254:17","fstype":"vfat","mountpoints":["/boot/efi"]}]},
	{"kname":"vdc","type":"disk","maj:min":"254:32","children":[{"kname":"vdc1","type":"part","maj:min":"254:33","parttype":"c12a7328-f81f-11d2-ba4b-00a0c93ec93b"}]}
	]}`, `1 0 254:1 / / rw - ext4 /dev/vda1 rw
2 1 254:17 / /boot/efi rw - vfat /dev/vdb1 rw`, nil)
	if !inventory.SystemIdentified || findDrive(t, inventory, "vda").Role != System || findDrive(t, inventory, "vdb").Role != System || findDrive(t, inventory, "vdc").Role != Unknown {
		t.Fatalf("boot disk roles: %+v", inventory.Drives)
	}
}

func TestBtrfsSystemMembersAndFailClosed(t *testing.T) {
	devices := `{"blockdevices":[
	{"kname":"sda","type":"disk","maj:min":"8:0","children":[{"kname":"sda1","type":"part","maj:min":"8:1","fstype":"btrfs","uuid":"test-btrfs","mountpoints":["/"]}]},
	{"kname":"sdb","type":"disk","maj:min":"8:16","children":[{"kname":"sdb1","type":"part","maj:min":"8:17","fstype":"btrfs","uuid":"test-btrfs"}]},
	{"kname":"sdc","type":"disk","maj:min":"8:32"}
	]}`
	mounts := `1 0 0:29 / / rw - btrfs /dev/sda1 rw`
	inventory := fixture(t, devices, mounts, fstest.MapFS{
		"sys/fs/btrfs/test-btrfs/devices/sda1": {}, "sys/fs/btrfs/test-btrfs/devices/sdb1": {},
	})
	if !inventory.SystemIdentified || findDrive(t, inventory, "sda").Role != System || findDrive(t, inventory, "sdb").Role != System || !findDrive(t, inventory, "sdb").InUse || findDrive(t, inventory, "sdc").Role != Data {
		t.Fatalf("Btrfs members: %+v", inventory.Drives)
	}
	missing := fixture(t, devices, mounts, nil)
	if missing.SystemIdentified || findDrive(t, missing, "sda").Role != System || findDrive(t, missing, "sdb").Role != Unknown || findDrive(t, missing, "sdc").Role != Unknown {
		t.Fatalf("unknown Btrfs membership must prevent data classification: %+v", missing.Drives)
	}
	unresolved := fixture(t, devices, `1 0 0:29 / / rw - overlay overlay rw`, nil)
	if unresolved.SystemIdentified || findDrive(t, unresolved, "sdc").Role != Unknown {
		t.Fatalf("unresolved root: %+v", unresolved.Drives)
	}
}

func TestInvalidInventory(t *testing.T) {
	_, err := read(context.Background(), fstest.MapFS{}, func(context.Context, string, ...string) ([]byte, error) { return []byte(`{}`), nil })
	if err == nil || !strings.Contains(err.Error(), "missing block device inventory") {
		t.Fatalf("invalid response: %v", err)
	}
}
