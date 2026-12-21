package status

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func TestReadInstalledPackages(t *testing.T) {
	root := fstest.MapFS{"var/lib/dpkg/status": {Data: []byte(`Package: docker.io
Status: hold ok installed
Version: 28.0.0
Description: Docker engine
 Package: fake

Package: libc6
Status: install ok installed
Version: 2.41

Package: plexmediaserver
Status: deinstall ok config-files
Version: 1.0

Package: openjdk-21-jre-headless
Status: install ok installed
Version: 21.0.1

Package: php8.4-cli
Status: install ok installed
Version: 8.4.1`)}}
	got, err := ReadInstalledPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []InstalledPackage{
		{Application: "docker", Name: "docker.io", Version: "28.0.0"},
		{Application: "java", Name: "openjdk-21-jre-headless", Version: "21.0.1"},
		{Application: "php", Name: "php8.4-cli", Version: "8.4.1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inventory = %+v, want %+v", got, want)
	}
}

func TestReadInstalledPackagesEmptyAndUnavailable(t *testing.T) {
	got, err := ReadInstalledPackages(fstest.MapFS{"var/lib/dpkg/status": {}})
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty inventory = %+v, error %v", got, err)
	}
	if _, err := ReadInstalledPackages(fstest.MapFS{}); err == nil {
		t.Fatal("missing package database must be reported as unavailable")
	}
}
