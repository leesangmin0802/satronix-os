//go:build linux

package volumeagent

import "testing"

func TestMountOutputMatches(t *testing.T) {
	id := "b26757fe-4190-4fab-9167-ba79a66ebc6a"
	row := id + " btrfs\n"
	for _, test := range []struct {
		output string
		want   bool
	}{
		{row, true}, {row + row, true}, {id + "   btrfs\n", true},
		{"", false}, {row + "different-uuid btrfs\n", false}, {id + " ext4\n", false}, {"btrfs\n", false},
	} {
		if got := mountOutputMatches(test.output, id); got != test.want {
			t.Fatalf("unexpected match %v for %q", got, test.output)
		}
	}
}
