// Package sharing manages SatronixOS-owned SMB accounts, groups and shares.
package sharing

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const maxEntries = 100

var accountName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
var shareName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{0,47}$`)

func ValidAccount(name string) bool {
	return accountName.MatchString(name) && name != "admin" && name != "root" && name != "nobody" && !strings.HasPrefix(name, "satronix")
}
func ValidShare(name string) bool {
	return shareName.MatchString(name) && name == strings.TrimSpace(name) && !strings.EqualFold(name, "global") && !strings.EqualFold(name, "homes") && !strings.EqualFold(name, "printers")
}
func ValidPassword(value string) bool {
	if !utf8.ValidString(value) || len(value) > 128 || utf8.RuneCountInString(value) < 15 {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

type User struct {
	Name    string   `json:"name"`
	Groups  []string `json:"groups"`
	Enabled bool     `json:"enabled"`
	Deleted bool     `json:"deleted,omitempty"`
}
type Group struct {
	Name string `json:"name"`
}
type Grant struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Access string `json:"access"`
}
type Share struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	VolumeID    string  `json:"volumeId"`
	Grants      []Grant `json:"grants"`
	Recycle     bool    `json:"recycle"`
	Archived    bool    `json:"archived"`
	Deleting    bool    `json:"deleting,omitempty"`
	DeleteError string  `json:"deleteError,omitempty"`
}

func (s Share) Path() string {
	return "/srv/satronix/volumes/" + strings.ReplaceAll(s.VolumeID, "-", "") + "/shares/" + strings.ReplaceAll(s.ID, "-", "")
}

type State struct {
	Enabled bool    `json:"enabled"`
	Users   []User  `json:"users"`
	Groups  []Group `json:"groups"`
	Shares  []Share `json:"shares"`
}

func EmptyState() State { return State{Users: []User{}, Groups: []Group{}, Shares: []Share{}} }

type Volume struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}
type Snapshot struct {
	State
	Active               bool     `json:"active"`
	Volumes              []Volume `json:"volumes"`
	ConfigurationChanged bool     `json:"configurationChanged"`
	ConfigurationIssue   string   `json:"configurationIssue,omitempty"`
}

// Action contains only recognized management operations. Passwords never enter State.
type Action struct {
	Action       string   `json:"action"`
	Name         string   `json:"name,omitempty"`
	Password     string   `json:"password,omitempty"`
	Groups       []string `json:"groups,omitempty"`
	Enabled      bool     `json:"enabled,omitempty"`
	ID           string   `json:"id,omitempty"`
	VolumeID     string   `json:"volumeId,omitempty"`
	Recycle      bool     `json:"recycle,omitempty"`
	Grants       []Grant  `json:"grants,omitempty"`
	Confirmation string   `json:"confirmation,omitempty"`
}

func userIndex(state State, name string) int {
	return slices.IndexFunc(state.Users, func(u User) bool { return u.Name == name })
}
func groupIndex(state State, name string) int {
	return slices.IndexFunc(state.Groups, func(g Group) bool { return g.Name == name })
}
func shareIndex(state State, id string) int {
	return slices.IndexFunc(state.Shares, func(s Share) bool { return s.ID == id })
}
func checkGroups(state State, groups []string) error {
	if len(groups) > 32 {
		return storage.Failed("invalid_request")
	}
	seen := make(map[string]bool)
	for _, name := range groups {
		if !ValidAccount(name) || groupIndex(state, name) < 0 || seen[name] {
			return storage.Failed("invalid_group")
		}
		seen[name] = true
	}
	return nil
}
func checkGrants(state State, grants []Grant) error {
	if len(grants) > 32 {
		return storage.Failed("invalid_request")
	}
	seen := make(map[string]bool)
	for _, grant := range grants {
		key := grant.Kind + ":" + grant.Name
		if !ValidAccount(grant.Name) || seen[key] || (grant.Access != "read" && grant.Access != "write") {
			return storage.Failed("invalid_grant")
		}
		seen[key] = true
		switch grant.Kind {
		case "user":
			index := userIndex(state, grant.Name)
			if index < 0 || state.Users[index].Deleted {
				return storage.Failed("invalid_grant")
			}
		case "group":
			if groupIndex(state, grant.Name) < 0 {
				return storage.Failed("invalid_grant")
			}
		default:
			return storage.Failed("invalid_grant")
		}
	}
	return nil
}
func validateState(state State) error {
	if len(state.Users) > maxEntries || len(state.Groups) > maxEntries || len(state.Shares) > maxEntries {
		return storage.Failed("entry_limit")
	}
	users, groups, shares, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, group := range state.Groups {
		if !ValidAccount(group.Name) || groups[group.Name] {
			return storage.Failed("invalid_group")
		}
		groups[group.Name] = true
	}
	for _, user := range state.Users {
		if !ValidAccount(user.Name) || users[user.Name] || user.Deleted && user.Enabled {
			return storage.Failed("invalid_user")
		}
		users[user.Name] = true
		if err := checkGroups(state, user.Groups); err != nil {
			return err
		}
	}
	for _, share := range state.Shares {
		name := strings.ToLower(share.Name)
		if share.Deleting && !share.Archived {
			return storage.Failed("invalid_share")
		}
		if !ValidShare(share.Name) || shares[name] || !storage.ValidJobID(share.ID) || !storage.ValidJobID(share.VolumeID) || ids[share.ID] {
			return storage.Failed("invalid_share")
		}
		shares[name] = true
		ids[share.ID] = true
		if err := checkGrants(state, share.Grants); err != nil {
			return err
		}
	}
	return nil
}

// Grants are expanded into explicit Samba usernames. Disabled or deleted accounts
// have no share access. Write permission wins when several grants overlap.
func permissions(state State, share Share) (readers, writers []string) {
	for _, user := range state.Users {
		if !user.Enabled || user.Deleted {
			continue
		}
		read, write := false, false
		for _, grant := range share.Grants {
			if (grant.Kind == "user" && grant.Name == user.Name) || (grant.Kind == "group" && slices.Contains(user.Groups, grant.Name)) {
				read = true
				write = write || grant.Access == "write"
			}
		}
		if read {
			readers = append(readers, user.Name)
		}
		if write {
			writers = append(writers, user.Name)
		}
	}
	slices.Sort(readers)
	slices.Sort(writers)
	return
}

const BaseConfig = `[global]
   server role = standalone server
   workgroup = WORKGROUP
   security = user
   passdb backend = tdbsam:/var/lib/satronix-smb/private/passdb.tdb
   private dir = /var/lib/satronix-smb/private
   state directory = /var/lib/satronix-smb/state
   cache directory = /var/lib/satronix-smb/cache
   lock directory = /var/lib/satronix-smb/lock
   pid directory = /var/lib/satronix-smb/lock
   logging = syslog
   log file = /var/lib/satronix-smb/logs/log.%m
   ncalrpc dir = /run/satronix-smb/ncalrpc
   server min protocol = SMB3_00
   server signing = mandatory
   server smb encrypt = required
   ntlm auth = ntlmv2-only
   smb ports = 445
   disable netbios = yes
   map to guest = Never
   restrict anonymous = 2
   load printers = no
   printing = bsd
   printcap name = /dev/null
   disable spoolss = yes
   include = /etc/satronix/samba/shares.conf
`

func Render(state State) string {
	var output strings.Builder
	output.WriteString("# Managed by SatronixOS.\n")
	for _, share := range state.Shares {
		if share.Archived {
			continue
		}
		readers, writers := permissions(state, share)
		fmt.Fprintf(&output, "\n[%s]\n   path = %s\n   browseable = yes\n   guest ok = no\n   read only = yes\n   follow symlinks = no\n   wide links = no\n   force group = satronix-files\n   create mask = 0660\n   force create mode = 0660\n   directory mask = 0770\n   force directory mode = 0770\n", share.Name, share.Path())
		if len(readers) == 0 {
			output.WriteString("   available = no\n")
		} else {
			fmt.Fprintf(&output, "   valid users = %s\n", strings.Join(readers, " "))
		}
		if len(writers) > 0 {
			fmt.Fprintf(&output, "   write list = %s\n", strings.Join(writers, " "))
		}
		if share.Recycle {
			output.WriteString("   vfs objects = recycle\n   recycle:repository = .recycle/%U\n   recycle:keeptree = yes\n   recycle:versions = yes\n   recycle:directory_mode = 0700\n   recycle:subdir_mode = 0700\n   recycle:exclude_dir = .recycle\n")
		}
	}
	return output.String()
}
