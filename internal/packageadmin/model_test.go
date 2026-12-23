package packageadmin

import "testing"

func TestActionValidation(t *testing.T) {
	for _, a := range []Action{{Action: "remove", Name: "docker.io", Confirmation: "wrong"}, {Action: "install", Name: "--option"}, {Action: "install", Name: "nginx", Version: "1;rm"}, {Action: "change", Name: "nginx", Version: "1;rm", Confirmation: "nginx"}, {Action: "change", Name: "nginx", Version: "1.0", Confirmation: "other"}} {
		if a.Validate() == nil {
			t.Fatalf("accepted %+v", a)
		}
	}
	for _, a := range []Action{{Action: "install", Name: "nginx"}, {Action: "install", Name: "nginx", Version: "1.26.3-1"}, {Action: "update", Name: "nginx"}, {Action: "remove", Name: "nginx", Confirmation: "nginx"}, {Action: "change", Name: "nginx", Version: "1:2.1-1~deb13", Confirmation: "nginx"}, {Action: "refresh"}} {
		if err := a.Validate(); err != nil {
			t.Fatal(a, err)
		}
	}
}
