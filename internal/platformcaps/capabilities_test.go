package platformcaps

import (
	"slices"
	"testing"
)

func TestCapabilityIdentifiersAreStableAndNamespaced(t *testing.T) {
	want := []ID{
		"auth.gateway_identity",
		"auth.gateway_explicit_login",
		"auth.gateway_password_change",
		"auth.gateway_pin_reset",
		"api.standalone_tcp",
		"web.pwa_install",
		"desktop.notifications",
	}
	if got := IDs(); !slices.Equal(got, want) {
		t.Fatalf("capability IDs = %v, want %v", got, want)
	}
}

func TestSupportMatrixSeparatesSupportConfigurationAndHealth(t *testing.T) {
	tests := []struct {
		name       string
		profile    Profile
		conditions Conditions
		want       map[ID]Capability
	}{
		{
			name:    "desktop",
			profile: ProfileDefaultDesktop,
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Reason: ReasonPlatformUnsupported},
				AuthGatewayExplicitLogin:  {Reason: ReasonPlatformUnsupported},
				AuthGatewayPasswordChange: {Reason: ReasonPlatformUnsupported},
				AuthGatewayPINReset:       {Reason: ReasonPlatformUnsupported},
				APIStandaloneTCP:          {Reason: ReasonPlatformUnsupported},
				WebPWAInstall:             {Reason: ReasonRuntimeUnsupported},
				DesktopNotifications:      {Supported: true, Enabled: true, Available: true},
			},
		},
		{
			name:    "default web",
			profile: ProfileDefaultWeb,
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Reason: ReasonPlatformUnsupported},
				AuthGatewayExplicitLogin:  {Reason: ReasonPlatformUnsupported},
				AuthGatewayPasswordChange: {Reason: ReasonPlatformUnsupported},
				AuthGatewayPINReset:       {Reason: ReasonPlatformUnsupported},
				APIStandaloneTCP:          {Reason: ReasonPlatformUnsupported},
				WebPWAInstall:             {Supported: true, Enabled: true, Available: true},
				DesktopNotifications:      {Reason: ReasonPlatformUnsupported},
			},
		},
		{
			name:    "fnOS gateway",
			profile: ProfileFnOSGateway,
			conditions: Conditions{StandaloneTCP: RuntimeCondition{
				Reason: ReasonConfigMissing,
			}},
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Supported: true, Enabled: true, Available: true},
				AuthGatewayExplicitLogin:  {Supported: true, Enabled: true, Available: true},
				AuthGatewayPasswordChange: {Supported: true, Enabled: true, Available: true},
				AuthGatewayPINReset:       {Supported: true, Enabled: true, Available: true},
				APIStandaloneTCP:          {Supported: true, Reason: ReasonConfigMissing},
				WebPWAInstall:             {Reason: ReasonBuildDisabled},
				DesktopNotifications:      {Reason: ReasonPlatformUnsupported},
			},
		},
		{
			name:    "fnOS listener bind failure",
			profile: ProfileFnOSGateway,
			conditions: Conditions{StandaloneTCP: RuntimeCondition{
				Enabled: true,
				Reason:  ReasonBindFailed,
			}},
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Supported: true, Enabled: true, Available: true},
				AuthGatewayExplicitLogin:  {Supported: true, Enabled: true, Available: true},
				AuthGatewayPasswordChange: {Supported: true, Enabled: true, Available: true},
				AuthGatewayPINReset:       {Supported: true, Enabled: true, Available: true},
				APIStandaloneTCP:          {Supported: true, Enabled: true, Reason: ReasonBindFailed},
				WebPWAInstall:             {Reason: ReasonBuildDisabled},
				DesktopNotifications:      {Reason: ReasonPlatformUnsupported},
			},
		},
		{
			name:    "fnOS listener healthy",
			profile: ProfileFnOSGateway,
			conditions: Conditions{StandaloneTCP: RuntimeCondition{
				Enabled:   true,
				Available: true,
			}},
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Supported: true, Enabled: true, Available: true},
				AuthGatewayExplicitLogin:  {Supported: true, Enabled: true, Available: true},
				AuthGatewayPasswordChange: {Supported: true, Enabled: true, Available: true},
				AuthGatewayPINReset:       {Supported: true, Enabled: true, Available: true},
				APIStandaloneTCP:          {Supported: true, Enabled: true, Available: true},
				WebPWAInstall:             {Reason: ReasonBuildDisabled},
				DesktopNotifications:      {Reason: ReasonPlatformUnsupported},
			},
		},
		{
			name:    "fnOS standalone web",
			profile: ProfileFnOSStandaloneWeb,
			want: map[ID]Capability{
				AuthGatewayIdentity:       {Reason: ReasonPlatformUnsupported},
				AuthGatewayExplicitLogin:  {Reason: ReasonPlatformUnsupported},
				AuthGatewayPasswordChange: {Reason: ReasonPlatformUnsupported},
				AuthGatewayPINReset:       {Reason: ReasonPlatformUnsupported},
				APIStandaloneTCP:          {Reason: ReasonPlatformUnsupported},
				WebPWAInstall:             {Reason: ReasonBuildDisabled},
				DesktopNotifications:      {Reason: ReasonPlatformUnsupported},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			registry := New(test.profile, test.conditions)
			if got := len(registry.List()); got != len(test.want) {
				t.Fatalf("capability count = %d, want %d", got, len(test.want))
			}
			for id, want := range test.want {
				got, ok := registry.Get(id)
				if !ok {
					t.Fatalf("capability %s is missing", id)
				}
				want.ID = id
				if got != want {
					t.Fatalf("capability %s = %+v, want %+v", id, got, want)
				}
				if got.Available && (!got.Supported || !got.Enabled) {
					t.Fatalf("capability %s is available while unsupported or disabled: %+v", id, got)
				}
				if !got.Available && got.Reason == "" {
					t.Fatalf("unavailable capability %s has no machine reason: %+v", id, got)
				}
			}
		})
	}
}

func TestRegistrySnapshotAndRuntimeHealthAreIndependent(t *testing.T) {
	registry := New(ProfileFnOSGateway, Conditions{StandaloneTCP: RuntimeCondition{
		Enabled:   true,
		Available: true,
	}})
	list := registry.List()
	for i := range list {
		if list[i].ID == APIStandaloneTCP {
			list[i].Available = false
		}
	}
	before, _ := registry.Get(APIStandaloneTCP)
	if !before.Enabled || !before.Available {
		t.Fatalf("snapshot mutation changed registry state: %+v", before)
	}

	registry.MarkUnavailable(APIStandaloneTCP, ReasonRuntimeStopped)
	after, _ := registry.Get(APIStandaloneTCP)
	if !after.Supported || !after.Enabled || after.Available || after.Reason != ReasonRuntimeStopped {
		t.Fatalf("capability after listener failure = %+v", after)
	}

	if _, ok := registry.Get(ID("unknown.capability")); ok {
		t.Fatal("unknown capability was reported as part of the contract")
	}
}

func TestRegistryUpdatesStandaloneTCPConfigurationAndHealth(t *testing.T) {
	t.Parallel()
	registry := New(ProfileFnOSGateway, Conditions{
		StandaloneTCP: RuntimeCondition{Reason: ReasonConfigMissing},
	})
	registry.SetStandaloneTCP(RuntimeCondition{Enabled: true, Available: true})
	available, _ := registry.Get(APIStandaloneTCP)
	if !available.Supported || !available.Enabled || !available.Available || available.Reason != "" {
		t.Fatalf("configured capability = %+v", available)
	}

	registry.SetStandaloneTCP(RuntimeCondition{Enabled: true, Reason: ReasonBindFailed})
	unavailable, _ := registry.Get(APIStandaloneTCP)
	if !unavailable.Supported || !unavailable.Enabled || unavailable.Available ||
		unavailable.Reason != ReasonBindFailed {
		t.Fatalf("unavailable capability = %+v", unavailable)
	}

	registry.SetStandaloneTCP(RuntimeCondition{Reason: ReasonConfigMissing})
	disabled, _ := registry.Get(APIStandaloneTCP)
	if !disabled.Supported || disabled.Enabled || disabled.Available ||
		disabled.Reason != ReasonConfigMissing {
		t.Fatalf("disabled capability = %+v", disabled)
	}
}
