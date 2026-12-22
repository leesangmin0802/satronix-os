package smartadmin

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type descriptor struct {
	Value     *int   `json:"value"`
	Text      string `json:"string"`
	Passed    *bool  `json:"passed"`
	Remaining *int   `json:"remaining_percent"`
}
type ataAttribute struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Raw  struct {
		Value *uint64 `json:"value"`
	} `json:"raw"`
}
type ataEntry struct {
	Type   descriptor `json:"type"`
	Status descriptor `json:"status"`
	Hours  *uint64    `json:"lifetime_hours"`
}
type nvmeEntry struct {
	Type   descriptor `json:"self_test_code"`
	Status descriptor `json:"self_test_result"`
	Hours  *uint64    `json:"power_on_hours"`
}
type smartOutput struct {
	Smartctl struct {
		ExitStatus int `json:"exit_status"`
		Messages   []struct {
			Text string `json:"string"`
		} `json:"messages"`
	} `json:"smartctl"`
	Device struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	Support *struct {
		Available *bool `json:"available"`
		Enabled   *bool `json:"enabled"`
	} `json:"smart_support"`
	Status *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	PowerMode   json.RawMessage `json:"power_mode"`
	Temperature struct {
		Current *int `json:"current"`
	} `json:"temperature"`
	PowerOnTime struct {
		Hours *uint64 `json:"hours"`
	} `json:"power_on_time"`
	PowerCycles   *uint64 `json:"power_cycle_count"`
	ATAAttributes struct {
		Table []ataAttribute `json:"table"`
	} `json:"ata_smart_attributes"`
	ATAData *struct {
		Capabilities struct {
			TestsSupported *bool `json:"self_tests_supported"`
		} `json:"capabilities"`
		SelfTest struct {
			Status  descriptor `json:"status"`
			Polling struct {
				Short    *uint64 `json:"short"`
				Extended *uint64 `json:"extended"`
			} `json:"polling_minutes"`
		} `json:"self_test"`
	} `json:"ata_smart_data"`
	ATALog struct {
		Standard struct {
			Table []ataEntry `json:"table"`
		} `json:"standard"`
		Extended struct {
			Table []ataEntry `json:"table"`
		} `json:"extended"`
	} `json:"ata_smart_self_test_log"`
	NVMe *struct {
		CriticalWarning *uint64 `json:"critical_warning"`
		Temperature     *int    `json:"temperature"`
		AvailableSpare  *uint64 `json:"available_spare"`
		SpareThreshold  *uint64 `json:"available_spare_threshold"`
		Used            *uint64 `json:"percentage_used"`
		PowerHours      *uint64 `json:"power_on_hours"`
		PowerCycles     *uint64 `json:"power_cycles"`
		MediaErrors     *uint64 `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
	NVMeLog *struct {
		Operation descriptor  `json:"current_self_test_operation"`
		Progress  *int        `json:"current_self_test_completion_percent"`
		Table     []nvmeEntry `json:"table"`
	} `json:"nvme_self_test_log"`
	SCSIDefects  *uint64 `json:"scsi_grown_defect_list"`
	SCSIErrorLog map[string]struct {
		Uncorrected *uint64 `json:"total_uncorrected_errors"`
	} `json:"scsi_error_counter_log"`
}

func valueOr[T any](initial, fallback *T) *T {
	if initial != nil {
		return initial
	}
	return fallback
}
func positive(value *uint64) bool { return value != nil && *value > 0 }
func falseValue(value *bool) bool { return value != nil && !*value }
func validProgress(value *int) *int {
	if value == nil || *value < 0 || *value > 100 {
		return nil
	}
	return value
}

func parseReport(disk storage.DiskIdentity, data []byte, exit int) Report {
	report := NewReport(disk, Unknown)
	var raw smartOutput
	if json.Unmarshal(data, &raw) != nil {
		report.State = Unavailable
		report.Reasons = append(report.Reasons, "smart_read_failed")
		return report
	}
	report.Protocol = normalizeProtocol(raw.Device.Protocol)
	message := strings.ToLower(string(raw.PowerMode))
	for _, entry := range raw.Smartctl.Messages {
		message += " " + strings.ToLower(entry.Text)
	}
	if (exit == 99 || raw.Smartctl.ExitStatus == 99) && (strings.Contains(message, "standby") || strings.Contains(message, "sleep")) {
		report.State = Standby
		return report
	}
	if strings.Contains(message, "unable to detect device type") || strings.Contains(message, "unknown device type") || strings.Contains(message, "does not support smart") || raw.Support != nil && falseValue(raw.Support.Available) {
		report.State = Unsupported
		return report
	}
	if raw.Support != nil && falseValue(raw.Support.Enabled) {
		report.State = Disabled
		return report
	}
	report.Temperature = raw.Temperature.Current
	report.PowerOnHours = raw.PowerOnTime.Hours
	report.PowerCycles = raw.PowerCycles
	for _, attribute := range raw.ATAAttributes.Table {
		name := strings.ToLower(attribute.Name)
		switch {
		case attribute.ID == 5 && strings.Contains(name, "realloc"):
			report.Reallocated = attribute.Raw.Value
		case attribute.ID == 197 && strings.Contains(name, "pending"):
			report.Pending = attribute.Raw.Value
		case attribute.ID == 198 && strings.Contains(name, "uncorrect"):
			report.Uncorrectable = attribute.Raw.Value
		}
	}
	if raw.ATAData != nil {
		test := raw.ATAData.SelfTest
		report.Test.Supported = raw.ATAData.Capabilities.TestsSupported != nil && *raw.ATAData.Capabilities.TestsSupported || test.Polling.Short != nil || test.Polling.Extended != nil
		report.Test.ShortMinutes = test.Polling.Short
		report.Test.LongMinutes = test.Polling.Extended
		report.Test.Running = test.Status.Value != nil && *test.Status.Value>>4 == 15
		if report.Test.Running && validProgress(test.Status.Remaining) != nil {
			percent := 100 - *test.Status.Remaining
			report.Test.Progress = &percent
		}
	}
	entries := raw.ATALog.Extended.Table
	if len(entries) == 0 {
		entries = raw.ATALog.Standard.Table
	}
	for _, entry := range entries[:min(20, len(entries))] {
		report.Test.History = append(report.Test.History, TestEntry{Type: entry.Type.Text, Result: entry.Status.Text, Passed: entry.Status.Passed, PowerOnHours: entry.Hours})
	}
	if raw.NVMe != nil {
		nvme := raw.NVMe
		report.Temperature = valueOr(report.Temperature, nvme.Temperature)
		report.PowerOnHours = valueOr(report.PowerOnHours, nvme.PowerHours)
		report.PowerCycles = valueOr(report.PowerCycles, nvme.PowerCycles)
		report.AvailableSpare = nvme.AvailableSpare
		report.WearPercent = nvme.Used
		report.MediaErrors = nvme.MediaErrors
		if nvme.CriticalWarning != nil && *nvme.CriticalWarning != 0 {
			report.Reasons = append(report.Reasons, "smart_critical_warning")
			report.State = Failing
		}
		if nvme.Used != nil && *nvme.Used >= 100 {
			report.Reasons = append(report.Reasons, "smart_wear_limit")
		}
		if nvme.AvailableSpare != nil && nvme.SpareThreshold != nil && *nvme.AvailableSpare < *nvme.SpareThreshold {
			report.Reasons = append(report.Reasons, "smart_spare_low")
		}
	}
	if raw.NVMeLog != nil && raw.NVMeLog.Operation.Value != nil {
		report.Test.Supported = true
		report.Test.Running = *raw.NVMeLog.Operation.Value != 0
		if report.Test.Running {
			report.Test.Progress = validProgress(raw.NVMeLog.Progress)
		}
		for _, entry := range raw.NVMeLog.Table[:min(20, len(raw.NVMeLog.Table))] {
			var passed *bool
			if entry.Status.Value != nil {
				v := *entry.Status.Value == 0
				passed = &v
			}
			report.Test.History = append(report.Test.History, TestEntry{Type: entry.Type.Text, Result: entry.Status.Text, Passed: passed, PowerOnHours: entry.Hours})
		}
	}
	if raw.SCSIDefects != nil {
		report.Reallocated = raw.SCSIDefects
	}
	if report.Protocol == "SCSI" {
		parseSCSITests(data, &report)
	}
	for _, counters := range raw.SCSIErrorLog {
		if counters.Uncorrected == nil {
			continue
		}
		if report.Uncorrectable == nil {
			report.Uncorrectable = new(uint64)
		}
		if *counters.Uncorrected > ^uint64(0)-*report.Uncorrectable {
			*report.Uncorrectable = ^uint64(0)
		} else {
			*report.Uncorrectable += *counters.Uncorrected
		}
	}
	if positive(report.Reallocated) {
		report.Reasons = append(report.Reasons, "smart_reallocated")
	}
	if positive(report.Pending) {
		report.Reasons = append(report.Reasons, "smart_pending")
	}
	if positive(report.Uncorrectable) {
		report.Reasons = append(report.Reasons, "smart_uncorrectable")
	}
	if positive(report.MediaErrors) {
		report.Reasons = append(report.Reasons, "smart_media_errors")
	}
	if exit&8 != 0 || exit&16 != 0 || raw.Status != nil && falseValue(raw.Status.Passed) {
		report.State = Failing
		report.Reasons = append(report.Reasons, "smart_failed_health")
	}
	if exit&32 != 0 {
		report.Reasons = append(report.Reasons, "smart_previous_threshold")
	}
	// ATA and SCSI error/self-test history can signal a prior failure, not
	// necessarily a current failed health assessment. NVMe error logs can
	// include unsupported commands, so use its media and critical counters.
	if report.Protocol != "NVME" && exit&64 != 0 {
		report.Reasons = append(report.Reasons, "smart_error_log")
	}
	if exit&128 != 0 {
		report.Reasons = append(report.Reasons, "smart_selftest_error")
	}
	if report.State != Failing {
		switch {
		case len(report.Reasons) > 0:
			report.State = Warning
		case exit&3 != 0:
			report.State = Unavailable
			report.Reasons = append(report.Reasons, "smart_read_failed")
		case raw.Status != nil && raw.Status.Passed != nil && *raw.Status.Passed:
			report.State = Healthy
		case raw.NVMe != nil && raw.NVMe.CriticalWarning != nil && *raw.NVMe.CriticalWarning == 0:
			report.State = Healthy
		default:
			report.State = Unknown
		}
		if exit&4 != 0 && report.State == Healthy {
			report.State = Unknown
			report.Reasons = append(report.Reasons, "smart_partial_data")
		}
	}
	return report
}

func parseSCSITests(data []byte, report *Report) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return
	}
	var seconds uint64
	if json.Unmarshal(fields["scsi_extended_self_test_seconds"], &seconds) == nil && seconds > 0 {
		minutes := (seconds + 59) / 60
		report.Test.LongMinutes = &minutes
		report.Test.Supported = true
	}
	for i := 0; i < 20; i++ {
		var entry struct {
			Code        descriptor `json:"code"`
			Result      descriptor `json:"result"`
			PowerOnTime struct {
				Hours *uint64 `json:"hours"`
			} `json:"power_on_time"`
		}
		if json.Unmarshal(fields["scsi_self_test_"+strconv.Itoa(i)], &entry) != nil || entry.Result.Value == nil {
			continue
		}
		report.Test.Supported = true
		if *entry.Result.Value == 15 {
			report.Test.Running = true
			continue
		}
		passed := *entry.Result.Value == 0
		report.Test.History = append(report.Test.History, TestEntry{Type: entry.Code.Text, Result: entry.Result.Text, Passed: &passed, PowerOnHours: entry.PowerOnTime.Hours})
	}
}
