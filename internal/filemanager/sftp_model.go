package filemanager

type SFTPStatus struct {
	Enabled     bool   `json:"enabled"`
	Active      bool   `json:"active"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint,omitempty"`
}
