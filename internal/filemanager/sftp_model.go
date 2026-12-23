package filemanager

type SFTPStatus struct {
	Enabled     bool   `json:"enabled"`
	Active      bool   `json:"active"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func ValidSFTPPort(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	switch port {
	case 22, 80, 443, 445, 5353, 8080:
		return false
	default:
		return true
	}
}
