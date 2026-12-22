package smartadmin

import (
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func TestParseATAStatusAndProgress(t *testing.T) {
	raw := []byte(`{
		"device":{"protocol":"ATA"},"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},"temperature":{"current":31},"power_on_time":{"hours":127},"power_cycle_count":5,
		"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","raw":{"value":2}},{"id":197,"name":"Current_Pending_Sector","raw":{"value":1}},{"id":198,"name":"Offline_Uncorrectable","raw":{"value":0}}]},
		"ata_smart_data":{"capabilities":{"self_tests_supported":true},"self_test":{"status":{"value":243,"remaining_percent":30},"polling_minutes":{"short":2,"extended":90}}},
		"ata_smart_self_test_log":{"standard":{"table":[{"type":{"string":"Short offline"},"status":{"passed":true,"string":"Completed without error"},"lifetime_hours":120}]}}
	}`)
	report := parseReport(storage.DiskIdentity{}, raw, 0)
	if report.State != Warning || report.Protocol != "ATA" || *report.Temperature != 31 || *report.PowerOnHours != 127 || *report.Pending != 1 || !report.Test.Supported || !report.Test.Running || *report.Test.Progress != 70 || len(report.Test.History) != 1 {
		t.Fatalf("incorrect report: %+v", report)
	}
	if err := TestAllowed(report, "short"); storage.ErrorCode(err) != "smart_test_running" {
		t.Fatal(err)
	}
	if err := TestAllowed(report, "abort"); err != nil {
		t.Fatal(err)
	}
}
func TestParseNVMeAndUnsupported(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		exit      int
		state     string
	}{
		{"virtual NVMe", `{"device":{"protocol":"NVMe"},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":0,"temperature":50,"available_spare":0,"available_spare_threshold":0,"percentage_used":0,"media_errors":0}}`, 0, Healthy},
		{"NVMe failing", `{"device":{"protocol":"NVMe"},"smart_status":{"passed":false},"nvme_smart_health_information_log":{"critical_warning":1,"media_errors":3}}`, 8, Failing},
		{"NVMe wear", `{"device":{"protocol":"NVMe"},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":0,"percentage_used":101}}`, 0, Warning},
		{"VirtIO", `{"smartctl":{"messages":[{"string":"/dev/vda: Unable to detect device type"}],"exit_status":1}}`, 1, Unsupported},
		{"standby", `{"smartctl":{"messages":[{"string":"Device is in STANDBY mode"}],"exit_status":99}}`, 99, Standby},
		{"disabled", `{"smart_support":{"available":true,"enabled":false}}`, 0, Disabled},
		{"open error", `{"smartctl":{"messages":[{"string":"Permission denied"}]}}`, 2, Unavailable},
		{"unknown", `{}`, 0, Unknown},
		{"bad JSON", `{`, 0, Unavailable},
		{"ATA vendor attribute", `{"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"name":"Vendor_Usage","raw":{"value":100}}]}}`, 0, Healthy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := parseReport(storage.DiskIdentity{}, []byte(tc.raw), tc.exit)
			if r.State != tc.state {
				t.Fatalf("got %s want %s: %+v", r.State, tc.state, r)
			}
			if tc.state == Unsupported && r.Temperature != nil {
				t.Fatal("unsupported has fabricated reading")
			}
		})
	}
}

func TestNVMeAndSCSITestLogs(t *testing.T) {
	nvme := parseReport(storage.DiskIdentity{}, []byte(`{"device":{"protocol":"NVMe"},"smart_status":{"passed":true},"nvme_self_test_log":{"current_self_test_operation":{"value":1},"current_self_test_completion_percent":45,"table":[{"self_test_code":{"value":1,"string":"Short"},"self_test_result":{"value":0,"string":"Completed"},"power_on_hours":10}]}}`), 0)
	if !nvme.Test.Supported || !nvme.Test.Running || *nvme.Test.Progress != 45 || !*nvme.Test.History[0].Passed {
		t.Fatalf("NVMe: %+v", nvme)
	}
	scsi := parseReport(storage.DiskIdentity{}, []byte(`{"device":{"protocol":"SCSI"},"smart_status":{"passed":true},"scsi_extended_self_test_seconds":3600,"scsi_self_test_0":{"code":{"value":1,"string":"Background short"},"result":{"value":0,"string":"Completed"},"power_on_time":{"hours":5}}}`), 0)
	if !scsi.Test.Supported || *scsi.Test.LongMinutes != 60 || len(scsi.Test.History) != 1 || !*scsi.Test.History[0].Passed {
		t.Fatalf("SCSI: %+v", scsi)
	}
}
