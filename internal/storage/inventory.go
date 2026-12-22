// Package storage discovers block devices without writing to disks or requiring root.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Role string

const (
	System  Role = "system"
	Data    Role = "data"
	Unknown Role = "unknown"
)

type Inventory struct {
	Drives           []Drive  `json:"drives"`
	Volumes          []Volume `json:"volumes"`
	Arrays           []Array  `json:"arrays"`
	SystemIdentified bool     `json:"systemIdentified"`
}

type Drive struct {
	Device         string      `json:"device"`
	MajorMinor     string      `json:"majorMinor"`
	DiskSequence   string      `json:"diskSequence"`
	Model          string      `json:"model"`
	Serial         string      `json:"serial"`
	WWN            string      `json:"wwn"`
	Transport      string      `json:"transport"`
	SizeBytes      *uint64     `json:"sizeBytes"`
	Role           Role        `json:"role"`
	ReadOnly       bool        `json:"readOnly"`
	Removable      bool        `json:"removable"`
	InUse          bool        `json:"inUse"`
	PartitionTable string      `json:"partitionTable"`
	Filesystem     string      `json:"filesystem"`
	FilesystemUUID string      `json:"filesystemUuid,omitempty"`
	Partitions     []Partition `json:"partitions"`
	MountPoints    []string    `json:"mountPoints"`
}

type Partition struct {
	Device         string   `json:"device"`
	MajorMinor     string   `json:"majorMinor,omitempty"`
	ReadOnly       bool     `json:"readOnly,omitempty"`
	FilesystemUUID string   `json:"filesystemUuid,omitempty"`
	SizeBytes      *uint64  `json:"sizeBytes"`
	Filesystem     string   `json:"filesystem"`
	MountPoints    []string `json:"mountPoints"`
}

type Volume struct {
	Device         string   `json:"device"`
	Label          string   `json:"label"`
	Filesystem     string   `json:"filesystem"`
	MountPoints    []string `json:"mountPoints"`
	Role           Role     `json:"role"`
	SizeBytes      *uint64  `json:"sizeBytes"`
	UsedBytes      *uint64  `json:"usedBytes"`
	AvailableBytes *uint64  `json:"availableBytes"`
}

type Array struct {
	Device          string       `json:"device"`
	Level           string       `json:"level"`
	SizeBytes       *uint64      `json:"sizeBytes"`
	Members         []string     `json:"members"`
	FilesystemUUID  string       `json:"filesystemUuid,omitempty"`
	Role            Role         `json:"role"`
	MajorMinor      string       `json:"majorMinor"`
	State           string       `json:"state"`
	SyncAction      string       `json:"syncAction"`
	Degraded        *int         `json:"degraded,omitempty"`
	ExpectedMembers *int         `json:"expectedMembers,omitempty"`
	Progress        *float64     `json:"progress,omitempty"`
	ComponentBytes  *uint64      `json:"componentBytes,omitempty"`
	MemberStates    []RaidMember `json:"memberStates"`
}

type RaidMember struct {
	Device string `json:"device"`
	State  string `json:"state"`
	Slot   *int   `json:"slot,omitempty"`
}

func readRaidDetails(root fs.FS, array *Array, name string) {
	base := path.Join("sys/class/block", name, "md")
	read := func(file string) string {
		data, _ := fs.ReadFile(root, path.Join(base, file))
		return strings.TrimSpace(string(data))
	}
	number := func(file string) *int {
		n, err := strconv.Atoi(read(file))
		if err != nil || n < 0 {
			return nil
		}
		return &n
	}
	array.State, array.SyncAction = read("array_state"), read("sync_action")
	array.Degraded, array.ExpectedMembers = number("degraded"), number("raid_disks")
	if size, err := strconv.ParseUint(read("component_size"), 10, 64); err == nil && size <= ^uint64(0)/1024 {
		bytes := size * 1024
		array.ComponentBytes = &bytes
	}
	var done, total uint64
	fields := strings.Fields(read("sync_completed"))
	if len(fields) == 3 && fields[1] == "/" {
		done, _ = strconv.ParseUint(fields[0], 10, 64)
		total, _ = strconv.ParseUint(fields[2], 10, 64)
		if total > 0 && done <= total {
			percent := float64(done) / float64(total) * 100
			array.Progress = &percent
		}
	}
	array.MemberStates = []RaidMember{}
	entries, _ := fs.ReadDir(root, base)
	for _, entry := range entries {
		member, ok := strings.CutPrefix(entry.Name(), "dev-")
		if !ok || member == "" {
			continue
		}
		array.MemberStates = append(array.MemberStates, RaidMember{
			Device: devicePath(member), State: read(path.Join(entry.Name(), "state")), Slot: number(path.Join(entry.Name(), "slot")),
		})
	}
}

// Explicit columns keep JSON stable across util-linux releases. Properties are
// read from udev rather than probing unmounted devices for filesystem signatures.
var lsblkArgs = []string{"--bytes", "--json", "--tree", "--properties-by", "udev,none", "--output", "NAME,KNAME,TYPE,MAJ:MIN,SIZE,MODEL,SERIAL,WWN,TRAN,RM,RO,FSTYPE,LABEL,UUID,MOUNTPOINTS,PKNAME,FSSIZE,FSUSED,FSAVAIL,PARTTYPE,PTTYPE"}

type runner func(context.Context, string, ...string) ([]byte, error)

func Read(ctx context.Context) (Inventory, error) {
	if runtime.GOOS != "linux" {
		return Inventory{}, errors.New("block device inventory is available on Linux")
	}
	return read(ctx, os.DirFS("/"), func(ctx context.Context, command string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, command, args...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		return cmd.Output()
	})
}

func read(ctx context.Context, root fs.FS, run runner) (Inventory, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := run(ctx, "/usr/bin/lsblk", lsblkArgs...)
	if err != nil {
		return Inventory{}, err
	}
	var output struct {
		Devices []blockDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &output); err != nil {
		return Inventory{}, err
	}
	if output.Devices == nil {
		return Inventory{}, errors.New("missing block device inventory")
	}
	graph := newGraph(output.Devices)
	return graph.inventory(root), nil
}

type blockDevice struct {
	Name        string        `json:"name"`
	KName       string        `json:"kname"`
	Type        string        `json:"type"`
	MajorMinor  string        `json:"maj:min"`
	Size        *uint64       `json:"size"`
	Model       string        `json:"model"`
	Serial      string        `json:"serial"`
	WWN         string        `json:"wwn"`
	Transport   string        `json:"tran"`
	Removable   bool          `json:"rm"`
	ReadOnly    bool          `json:"ro"`
	Filesystem  string        `json:"fstype"`
	Label       string        `json:"label"`
	UUID        string        `json:"uuid"`
	MountPoints []string      `json:"mountpoints"`
	Parent      string        `json:"pkname"`
	FSSize      *uint64       `json:"fssize"`
	FSUsed      *uint64       `json:"fsused"`
	FSAvailable *uint64       `json:"fsavail"`
	PartType    string        `json:"parttype"`
	PartTable   string        `json:"pttype"`
	Children    []blockDevice `json:"children"`
}

type deviceGraph struct {
	nodes    map[string]blockDevice
	parents  map[string]map[string]bool
	children map[string]map[string]bool
}

func newGraph(devices []blockDevice) deviceGraph {
	graph := deviceGraph{nodes: make(map[string]blockDevice), parents: make(map[string]map[string]bool), children: make(map[string]map[string]bool)}
	var add func(blockDevice, string)
	add = func(node blockDevice, parent string) {
		if node.KName == "" {
			return
		}
		if earlier, found := graph.nodes[node.KName]; found {
			// RAID and device-mapper nodes can occur under several parents.
			node.MountPoints = append(node.MountPoints, earlier.MountPoints...)
			if node.Filesystem == "" {
				node.Filesystem = earlier.Filesystem
			}
			if node.Label == "" {
				node.Label = earlier.Label
			}
			if node.UUID == "" {
				node.UUID = earlier.UUID
			}
			if node.FSSize == nil {
				node.FSSize = earlier.FSSize
			}
			if node.FSUsed == nil {
				node.FSUsed = earlier.FSUsed
			}
			if node.FSAvailable == nil {
				node.FSAvailable = earlier.FSAvailable
			}
		}
		node.MountPoints = namedMounts(node.MountPoints)
		graph.nodes[node.KName] = node
		graph.link(parent, node.KName)
		graph.link(node.Parent, node.KName)
		for _, child := range node.Children {
			add(child, node.KName)
		}
	}
	for _, device := range devices {
		add(device, "")
	}
	return graph
}

func (g deviceGraph) link(parent, child string) {
	if parent == "" || parent == child {
		return
	}
	if g.parents[child] == nil {
		g.parents[child] = make(map[string]bool)
	}
	if g.children[parent] == nil {
		g.children[parent] = make(map[string]bool)
	}
	g.parents[child][parent] = true
	g.children[parent][child] = true
}

func namedMounts(mounts []string) []string {
	result := make([]string, 0, len(mounts))
	seen := make(map[string]bool)
	for _, mount := range mounts {
		if mount != "" && !seen[mount] {
			result = append(result, mount)
			seen[mount] = true
		}
	}
	sort.Strings(result)
	return result
}

func realDisk(node blockDevice) bool {
	return node.Type == "disk" && !strings.HasPrefix(node.KName, "zram") && !strings.HasPrefix(node.KName, "ram")
}

// physicalAncestors follows every parent in a stacked block-device graph.
// A missing parent or non-disk terminal makes the answer incomplete.
func (g deviceGraph) physicalAncestors(name string) (map[string]bool, bool) {
	result := make(map[string]bool)
	visited := make(map[string]bool)
	active := make(map[string]bool)
	complete := true
	var visit func(string)
	visit = func(name string) {
		if active[name] {
			complete = false
			return
		}
		if visited[name] {
			return
		}
		visited[name] = true
		active[name] = true
		defer delete(active, name)
		node, ok := g.nodes[name]
		if !ok {
			complete = false
			return
		}
		if realDisk(node) {
			result[name] = true
			return
		}
		if len(g.parents[name]) == 0 {
			complete = false
			return
		}
		for parent := range g.parents[name] {
			visit(parent)
		}
	}
	visit(name)
	return result, complete && len(result) > 0
}

func (g deviceGraph) descendants(name string) []blockDevice {
	visited := make(map[string]bool)
	result := make([]blockDevice, 0)
	var visit func(string)
	visit = func(name string) {
		if visited[name] {
			return
		}
		visited[name] = true
		if node, ok := g.nodes[name]; ok {
			result = append(result, node)
		}
		for child := range g.children[name] {
			visit(child)
		}
	}
	visit(name)
	sort.Slice(result, func(i, j int) bool { return result[i].KName < result[j].KName })
	return result
}

func devicePath(name string) string { return "/dev/" + name }

func (g deviceGraph) inventory(root fs.FS) Inventory {
	system, uncertain, identified := g.systemDisks(root)
	result := Inventory{Drives: []Drive{}, Volumes: []Volume{}, Arrays: []Array{}, SystemIdentified: identified}
	roles := make(map[string]Role)
	btrfsMounts := make(map[string][]string)
	for name, node := range g.nodes {
		if node.Filesystem == "btrfs" && len(node.MountPoints) > 0 {
			members, _ := btrfsMembers(root, name)
			for _, member := range members {
				btrfsMounts[member] = append(btrfsMounts[member], node.MountPoints...)
			}
		}
	}
	for name, node := range g.nodes {
		if !realDisk(node) {
			continue
		}
		role := Unknown
		if system[name] {
			role = System
		} else if identified && !uncertain[name] {
			role = Data
		}
		roles[name] = role
		sequence, _ := fs.ReadFile(root, path.Join("sys/class/block", name, "diskseq"))
		drive := Drive{Device: devicePath(name), MajorMinor: node.MajorMinor, DiskSequence: strings.TrimSpace(string(sequence)), Model: node.Model, Serial: node.Serial, WWN: node.WWN, Transport: node.Transport, SizeBytes: node.Size, Role: role, ReadOnly: node.ReadOnly, Removable: node.Removable, PartitionTable: node.PartTable, Filesystem: node.Filesystem, FilesystemUUID: node.UUID, Partitions: []Partition{}, MountPoints: []string{}}
		for _, child := range g.descendants(name) {
			child.MountPoints = namedMounts(append(append([]string{}, child.MountPoints...), btrfsMounts[child.KName]...))
			drive.MountPoints = append(drive.MountPoints, child.MountPoints...)
			if child.Type == "part" {
				drive.Partitions = append(drive.Partitions, Partition{Device: devicePath(child.KName), MajorMinor: child.MajorMinor, ReadOnly: child.ReadOnly, FilesystemUUID: child.UUID, SizeBytes: child.Size, Filesystem: child.Filesystem, MountPoints: child.MountPoints})
			}
			if len(child.MountPoints) > 0 || (child.KName != name && child.Type != "part") {
				drive.InUse = true
			}
		}
		drive.MountPoints = namedMounts(drive.MountPoints)
		result.Drives = append(result.Drives, drive)
	}

	// Deduplicate repeated nodes and Btrfs filesystems represented on multiple drives.
	volumes := make(map[string]Volume)
	for name, node := range g.nodes {
		mounts := make([]string, 0, len(node.MountPoints))
		for _, mount := range node.MountPoints {
			if strings.HasPrefix(mount, "/") {
				mounts = append(mounts, mount)
			}
		}
		if len(mounts) != 0 {
			ancestors, complete := g.physicalAncestors(name)
			if node.Filesystem == "btrfs" {
				members, known := btrfsMembers(root, name)
				complete = complete && known
				for _, member := range members {
					disks, resolved := g.physicalAncestors(member)
					complete = complete && resolved
					for disk := range disks {
						ancestors[disk] = true
					}
				}
			}
			if len(ancestors) > 0 {
				role := Data
				if !complete {
					role = Unknown
				}
				for disk := range ancestors {
					if roles[disk] == System {
						role = System
						break
					}
					if roles[disk] != Data {
						role = Unknown
					}
				}
				key := name
				if node.Filesystem == "btrfs" && node.UUID != "" {
					key = "btrfs:" + node.UUID
				}
				volume := Volume{Device: devicePath(name), Label: node.Label, Filesystem: node.Filesystem, MountPoints: mounts, Role: role, SizeBytes: node.FSSize, UsedBytes: node.FSUsed, AvailableBytes: node.FSAvailable}
				if previous, ok := volumes[key]; ok {
					volume.MountPoints = namedMounts(append(volume.MountPoints, previous.MountPoints...))
					if previous.Device < volume.Device {
						volume.Device = previous.Device
					}
					if previous.Role == System {
						volume.Role = System
					} else if previous.Role == Unknown && volume.Role != System {
						volume.Role = Unknown
					}
					if volume.SizeBytes == nil {
						volume.SizeBytes = previous.SizeBytes
					}
					if volume.UsedBytes == nil {
						volume.UsedBytes = previous.UsedBytes
					}
					if volume.AvailableBytes == nil {
						volume.AvailableBytes = previous.AvailableBytes
					}
				}
				volumes[key] = volume
			}
		}
		if strings.HasPrefix(node.Type, "raid") || node.Type == "md" {
			members := make([]string, 0, len(g.parents[name]))
			for parent := range g.parents[name] {
				members = append(members, devicePath(parent))
			}
			sort.Strings(members)
			role := Data
			ancestors, complete := g.physicalAncestors(name)
			if !complete || !identified {
				role = Unknown
			}
			for disk := range ancestors {
				if roles[disk] == System {
					role = System
					break
				}
				if roles[disk] != Data {
					role = Unknown
				}
			}
			array := Array{Device: devicePath(name), MajorMinor: node.MajorMinor, Level: node.Type, SizeBytes: node.Size, Members: members, FilesystemUUID: node.UUID, Role: role}
			readRaidDetails(root, &array, name)
			result.Arrays = append(result.Arrays, array)
		}
	}
	for _, volume := range volumes {
		result.Volumes = append(result.Volumes, volume)
	}
	sort.Slice(result.Drives, func(i, j int) bool { return result.Drives[i].Device < result.Drives[j].Device })
	sort.Slice(result.Volumes, func(i, j int) bool { return result.Volumes[i].Device < result.Volumes[j].Device })
	sort.Slice(result.Arrays, func(i, j int) bool { return result.Arrays[i].Device < result.Arrays[j].Device })
	return result
}

func systemPath(mount string) bool {
	if mount == "/" || mount == "/opt" {
		return true
	}
	for _, target := range []string{"/boot", "/usr", "/etc", "/var", "/opt/satronix-os"} {
		if mount == target || strings.HasPrefix(mount, target+"/") {
			return true
		}
	}
	return false
}

type mountRecord struct{ device, point, filesystem, source string }

func parseMountInfo(data string) []mountRecord {
	result := []mountRecord{}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	for _, line := range strings.Split(data, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		fields, extra := strings.Fields(before), strings.Fields(after)
		if !ok || len(fields) < 6 || len(extra) < 2 {
			continue
		}
		result = append(result, mountRecord{device: fields[2], point: unescape.Replace(fields[4]), filesystem: extra[0], source: unescape.Replace(extra[1])})
	}
	return result
}

func virtualFilesystem(filesystem string) bool {
	switch filesystem {
	case "proc", "sysfs", "tmpfs", "ramfs", "rootfs", "overlay", "devtmpfs", "devpts", "cgroup", "cgroup2", "mqueue", "securityfs", "tracefs", "debugfs", "bpf", "pstore", "autofs":
		return true
	}
	return false
}

func (g deviceGraph) mountedNodes(mount mountRecord) []string {
	result := []string{}
	for name, node := range g.nodes {
		matched := mount.device != "" && node.MajorMinor == mount.device
		if !matched && strings.HasPrefix(mount.source, "/dev/") {
			matched = path.Base(mount.source) == name || path.Base(mount.source) == node.Name
		}
		if !matched {
			for _, point := range node.MountPoints {
				if point == mount.point {
					matched = true
					break
				}
			}
		}
		if matched {
			result = append(result, name)
		}
	}
	return result
}

// The Btrfs sysfs member list identifies every device even if mountinfo and
// lsblk only display the mount for one member of a multi-device filesystem.
func btrfsMembers(root fs.FS, name string) ([]string, bool) {
	groups, err := fs.ReadDir(root, "sys/fs/btrfs")
	if err != nil {
		return nil, false
	}
	for _, group := range groups {
		members, err := fs.ReadDir(root, path.Join("sys/fs/btrfs", group.Name(), "devices"))
		if err != nil {
			continue
		}
		names := make([]string, 0, len(members))
		found := false
		for _, member := range members {
			names = append(names, member.Name())
			if member.Name() == name {
				found = true
			}
		}
		if found {
			return names, true
		}
	}
	return nil, false
}

func (g deviceGraph) systemDisks(root fs.FS) (map[string]bool, map[string]bool, bool) {
	system := make(map[string]bool)
	uncertain := make(map[string]bool)
	data, err := fs.ReadFile(root, "proc/self/mountinfo")
	identified := err == nil
	rootFound := false
	mark := func(name string) bool {
		ancestors, complete := g.physicalAncestors(name)
		for disk := range ancestors {
			system[disk] = true
		}
		return complete
	}
	for _, mount := range parseMountInfo(string(data)) {
		if !systemPath(mount.point) {
			continue
		}
		if mount.point == "/" {
			rootFound = true
			if virtualFilesystem(mount.filesystem) {
				identified = false
				continue
			}
		} else if virtualFilesystem(mount.filesystem) {
			continue
		}
		nodes := g.mountedNodes(mount)
		if len(nodes) == 0 {
			identified = false
			continue
		}
		for _, name := range nodes {
			if !mark(name) {
				identified = false
			}
			if g.nodes[name].Filesystem != "" && g.nodes[name].Filesystem != mount.filesystem {
				identified = false
			}
			if mount.filesystem == "btrfs" {
				members, complete := btrfsMembers(root, name)
				if !complete {
					identified = false
				}
				for _, member := range members {
					if !mark(member) {
						identified = false
					}
				}
			}
		}
	}
	// Even when mountinfo is unavailable, protect devices reported as mounted at
	// system paths; the remaining disks stay unknown until identification succeeds.
	for name, node := range g.nodes {
		for _, mount := range node.MountPoints {
			if systemPath(mount) {
				if !mark(name) {
					identified = false
				}
			}
		}
		// An unmounted firmware/boot partition is ambiguous; never identify its disk
		// as an ordinary data drive merely because it is not currently mounted.
		switch strings.ToLower(node.PartType) {
		case "c12a7328-f81f-11d2-ba4b-00a0c93ec93b", "21686148-6449-6e6f-744e-656564454649", "0xef":
			ancestors, _ := g.physicalAncestors(name)
			for disk := range ancestors {
				uncertain[disk] = true
			}
		}
	}
	return system, uncertain, identified && rootFound && len(system) > 0
}
