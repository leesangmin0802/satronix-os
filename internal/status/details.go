package status

import (
	"io/fs"
	"net"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const productVersion = "0.1.0-dev"

type SystemDetails struct {
	ProductVersion string       `json:"productVersion"`
	Hardware       HardwareInfo `json:"hardware"`
	Time           TimeInfo     `json:"time"`
	Network        NetworkInfo  `json:"network"`
}

type HardwareInfo struct {
	CPUModel        string   `json:"cpuModel"`
	CPUClockMHz     *float64 `json:"cpuClockMHz"`
	PhysicalCores   *int     `json:"physicalCores"`
	LogicalThreads  int      `json:"logicalThreads"`
	CPUTemperatureC *float64 `json:"cpuTemperatureC"`
	PCIeSlots       []string `json:"pcieSlots"`
}

type TimeInfo struct {
	SystemTime string   `json:"systemTime"`
	Timezone   string   `json:"timezone"`
	NTPServers []string `json:"ntpServers"`
}

type NetworkInfo struct {
	DNSServers     []string       `json:"dnsServers"`
	DefaultGateway string         `json:"defaultGateway"`
	Interfaces     []LANInterface `json:"interfaces"`
}

type LANInterface struct {
	Name       string      `json:"name"`
	Up         bool        `json:"up"`
	MACAddress string      `json:"macAddress"`
	Addresses  []IPAddress `json:"addresses"`
	State      string      `json:"state"`
	SpeedMbps  *uint64     `json:"speedMbps"`
}

type IPAddress struct {
	Address    string `json:"address"`
	SubnetMask string `json:"subnetMask"`
}

func (s *Sampler) details() SystemDetails {
	now := s.now()
	timezone := strings.TrimSpace(s.read("etc/timezone"))
	if timezone == "" {
		timezone, _ = now.Zone()
	}
	return SystemDetails{
		ProductVersion: productVersion,
		Hardware: HardwareInfo{
			CPUModel:        cpuModel(s.read("proc/cpuinfo")),
			CPUClockMHz:     s.cpuClock(),
			PhysicalCores:   s.physicalCores(),
			LogicalThreads:  runtime.NumCPU(),
			CPUTemperatureC: s.cpuTemperature(),
			PCIeSlots:       s.pcieSlots(),
		},
		Time: TimeInfo{
			SystemTime: now.Format(time.RFC3339),
			Timezone:   timezone,
			NTPServers: s.ntpServers(),
		},
		Network: NetworkInfo{
			DNSServers:     s.dnsServers(),
			DefaultGateway: defaultGateway(s.read("proc/net/route")),
			Interfaces:     s.lanInterfaces(),
		},
	}
}

func cpuModel(data string) string {
	for _, line := range strings.Split(data, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && (strings.TrimSpace(key) == "model name" || strings.TrimSpace(key) == "Hardware") {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (s *Sampler) cpuClock() *float64 {
	if clock, err := strconv.ParseFloat(strings.TrimSpace(s.read("sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq")), 64); err == nil && clock > 0 {
		mhz := clock / 1000
		return &mhz
	}
	for _, line := range strings.Split(s.read("proc/cpuinfo"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(key) == "cpu MHz" {
			if mhz, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && mhz > 0 {
				return &mhz
			}
		}
	}
	return nil
}

func (s *Sampler) physicalCores() *int {
	files, _ := fs.Glob(s.root, "sys/devices/system/cpu/cpu[0-9]*/topology/core_id")
	cores := make(map[string]bool)
	for _, file := range files {
		core := strings.TrimSpace(s.read(file))
		if core == "" || core == "-1" {
			continue
		}
		pkg := strings.TrimSpace(s.read(path.Join(path.Dir(file), "physical_package_id")))
		cores[pkg+":"+core] = true
	}
	if len(cores) == 0 {
		return nil
	}
	count := len(cores)
	return &count
}

func (s *Sampler) cpuTemperature() *float64 {
	zones, _ := fs.Glob(s.root, "sys/class/thermal/thermal_zone*")
	for _, zone := range zones {
		kind := strings.ToLower(strings.TrimSpace(s.read(path.Join(zone, "type"))))
		if !strings.Contains(kind, "cpu") && !strings.Contains(kind, "x86_pkg_temp") {
			continue
		}
		if millidegrees, err := strconv.ParseFloat(strings.TrimSpace(s.read(path.Join(zone, "temp"))), 64); err == nil {
			degrees := millidegrees / 1000
			return &degrees
		}
	}
	return nil
}

func (s *Sampler) pcieSlots() []string {
	entries, err := fs.ReadDir(s.root, "sys/bus/pci/slots")
	if err != nil {
		return nil
	}
	slots := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			slots = append(slots, entry.Name())
		}
	}
	return slots
}

func (s *Sampler) ntpServers() []string {
	files := []string{"etc/systemd/timesyncd.conf"}
	dropins, _ := fs.Glob(s.root, "etc/systemd/timesyncd.conf.d/*.conf")
	files = append(files, dropins...)
	servers := []string{}
	for _, file := range files {
		for _, line := range strings.Split(s.read(file), "\n") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && strings.TrimSpace(key) == "NTP" {
				if strings.TrimSpace(value) == "" {
					servers = nil
				} else {
					servers = append(servers, strings.Fields(value)...)
				}
			}
		}
	}
	return servers
}

func (s *Sampler) dnsServers() []string {
	data := s.read("run/systemd/resolve/resolv.conf")
	if data == "" {
		data = s.read("etc/resolv.conf")
	}
	servers := []string{}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" && net.ParseIP(fields[1]) != nil {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

func defaultGateway(data string) string {
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[1] != "00000000" {
			continue
		}
		gateway, err := strconv.ParseUint(fields[2], 16, 32)
		flags, flagErr := strconv.ParseUint(fields[3], 16, 32)
		if err == nil && flagErr == nil && flags&2 != 0 {
			return net.IPv4(byte(gateway), byte(gateway>>8), byte(gateway>>16), byte(gateway>>24)).String()
		}
	}
	return ""
}

func (s *Sampler) lanInterfaces() []LANInterface {
	result := []LANInterface{}
	interfaces, err := net.Interfaces()
	if err != nil {
		return result
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		info := LANInterface{
			Name: iface.Name, Up: iface.Flags&net.FlagUp != 0,
			MACAddress: iface.HardwareAddr.String(), Addresses: []IPAddress{},
			State: strings.TrimSpace(s.read(path.Join("sys/class/net", iface.Name, "operstate"))),
		}
		if speed, err := strconv.ParseUint(strings.TrimSpace(s.read(path.Join("sys/class/net", iface.Name, "speed"))), 10, 64); err == nil && speed > 0 {
			info.SpeedMbps = &speed
		}
		addresses, _ := iface.Addrs()
		for _, addr := range addresses {
			ip, subnet, err := net.ParseCIDR(addr.String())
			if err != nil || !ip.IsGlobalUnicast() {
				continue
			}
			info.Addresses = append(info.Addresses, IPAddress{Address: ip.String(), SubnetMask: net.IP(subnet.Mask).String()})
		}
		result = append(result, info)
	}
	return result
}
