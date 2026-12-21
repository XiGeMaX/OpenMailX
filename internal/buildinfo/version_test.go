package buildinfo

import "testing"

func TestIsBeta(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{version: "0.3.4", want: false},
		{version: "v0.3.4", want: false},
		{version: "0.3.4-rc.1", want: false},
		{version: "0.3.4-alpha.beta", want: false},
		{version: "0.3.4-beta", want: true},
		{version: "v0.3.4-beta.1", want: true},
		{version: "0.3.4-Beta1", want: true},
		{version: "0.3.4-beta-1+build.7", want: true},
		{version: "0.3.4+beta", want: false},
		{version: "", want: false},
	}
	for _, test := range tests {
		if got := IsBeta(test.version); got != test.want {
			t.Errorf("IsBeta(%q) = %v, want %v", test.version, got, test.want)
		}
	}
}
